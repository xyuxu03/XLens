package export

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// walk enumerates the matching assets page by page and hands exactly one
// page at a time to sink. It applies the secret-masking policy per page
// (never mutating stored rows), respects ctx cancellation and the row
// budget, and stops when a page comes back short or the budget is spent.
//
// The page size is the store's comfortable maximum (1000); a walk therefore
// holds at most ~1000 assets in memory regardless of the export size.
func walk(ctx context.Context, src Source, q asset.AssetQuery, opts Options, cols columns, sink func(page [][]string, pageAssets []*asset.Asset) error) (Stats, error) {
	var stats Stats
	budget := opts.Limit
	if budget <= 0 {
		budget = DefaultLimit
	}
	remaining := budget
	offset := 0
	for remaining > 0 && offset < budget {
		if err := ctx.Err(); err != nil {
			stats.Aborted = "context canceled"
			return stats, Abortf(err, "walk canceled")
		}
		page := q
		page.Limit = pageSize
		if remaining < pageSize {
			page.Limit = remaining
		}
		page.Offset = offset
		items, err := src.ListAssets(ctx, page)
		if err != nil {
			stats.Aborted = "source failed"
			return stats, Abortf(err, "page fetch failed (offset %d)", offset)
		}
		if len(items) == 0 {
			return stats, nil
		}
		if !opts.RevealSecrets {
			items = asset.MaskedAssets(items)
		}
		rows := make([][]string, 0, len(items))
		for _, a := range items {
			rows = append(rows, cols.row(a))
		}
		// payloadBytes measures the uncompressed cell payload. The whole page is
		// checked before writing it so a budget overrun never leaves a partially
		// written row behind.
		maxBytes := opts.maxBytes
		if maxBytes <= 0 {
			maxBytes = DefaultMaxExportBytes
		}
		pageBytes := payloadBytes(rows)
		if stats.Bytes+pageBytes > maxBytes {
			stats.Aborted = "byte budget exceeded"
			if stats.Rows == 0 {
				return stats, Abortf(ErrExportTooLarge, "first page exceeds byte budget")
			}
			return stats, Abortf(ErrExportTooLarge, "page at offset %d exceeds byte budget", offset)
		}
		if err := sink(rows, items); err != nil {
			stats.Aborted = "write failed"
			return stats, Abortf(err, "write failed")
		}
		stats.Rows += len(rows)
		stats.Bytes += pageBytes
		remaining -= len(rows)
		offset += len(rows)
		if len(rows) < page.Limit {
			// The page came back short: no more rows exist.
			return stats, nil
		}
	}
	stats.Truncated = true // walked the entire budget without exhausting the set
	return stats, nil
}

// payloadBytes measures the uncompressed cell strings of one page. It is the
// budget unit the export uses: independent of CSV quoting, JSON escaping or
// XLSX compression, and therefore stable across formats and cheap to audit.
func payloadBytes(rows [][]string) int {
	total := 0
	for _, row := range rows {
		for _, cell := range row {
			total += len(cell)
		}
	}
	return total
}

// capLength bounds one cell without changing its content otherwise.
func capLength(s string) string {
	if len(s) > MaxCellBytes {
		return s[:MaxCellBytes] + TruncateMark
	}
	return s
}

// writeCSV streams a UTF-8 (BOM-prefixed) CSV document: the header row is
// the column set, then one row per asset. Cells are formula-neutralized and
// length-capped.
func writeCSV(ctx context.Context, src Source, q asset.AssetQuery, opts Options, out io.Writer) (Stats, error) {
	cols := columns{fields: opts.Fields, attrs: opts.AttrFields}
	buf := bufio.NewWriter(out)
	if _, err := buf.WriteString(csvBOM); err != nil {
		return Stats{Aborted: "write failed"}, Abortf(err, "BOM write failed")
	}
	w := csv.NewWriter(buf)
	if err := w.Write(cols.header()); err != nil {
		return Stats{Aborted: "write failed"}, Abortf(err, "header write failed")
	}
	stats, err := walk(ctx, src, q, opts, cols, func(page [][]string, _ []*asset.Asset) error {
		for _, row := range page {
			capped := make([]string, len(row))
			for i, cell := range row {
				capped[i] = capCell(cell)
			}
			if err := w.Write(capped); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		// The body written so far is a prefix of a partial document: flush
		// it and stop. Nothing is appended afterwards — a footer would
		// dress a truncated download up as a complete one.
		_ = w.Error()
		_ = buf.Flush()
		return stats, err
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return stats, Abortf(err, "csv flush failed")
	}
	if err := buf.Flush(); err != nil {
		return stats, Abortf(err, "csv buffer flush failed")
	}
	return stats, nil
}

// writeJSON streams a JSON array: "[", one object per asset with stable
// field names and the selected attrs nested under "attrs", "]". An empty
// export is exactly "[]". Field values are length-capped for boundedness
// but NOT spreadsheet-neutralized — JSON is machine-readable and mutating
// cell content there would corrupt data, not protect anyone.
func writeJSON(ctx context.Context, src Source, q asset.AssetQuery, opts Options, out io.Writer) (Stats, error) {
	cols := columns{fields: opts.Fields, attrs: opts.AttrFields}
	buf := bufio.NewWriter(out)
	enc := json.NewEncoder(buf)
	if _, err := buf.WriteString("["); err != nil {
		return Stats{Aborted: "write failed"}, Abortf(err, "array open failed")
	}
	first := true
	stats, err := walk(ctx, src, q, opts, cols, func(page [][]string, pageAssets []*asset.Asset) error {
		for i, row := range page {
			if !first {
				if _, werr := buf.WriteString(","); werr != nil {
					return werr
				}
			}
			first = false
			obj := make(map[string]json.RawMessage, len(cols.fields)+1)
			for c, name := range cols.fields {
				obj[name] = jsonRawString(capLength(row[c]))
			}
			if len(cols.attrs) > 0 {
				attrs := make(map[string]json.RawMessage, len(cols.attrs))
				for _, name := range cols.attrs {
					attrs[name] = jsonAttrValue(pageAssets[i].Attrs, name)
				}
				obj["attrs"] = jsonAttrsObject(attrs)
			}
			if werr := enc.Encode(obj); werr != nil {
				return werr
			}
		}
		// Keep the encoder and the manual writes ordered: everything goes
		// through buf, so one flush point is enough.
		return nil
	})
	if err != nil {
		_ = buf.Flush()
		return stats, err
	}
	if _, werr := buf.WriteString("]"); werr != nil {
		return stats, Abortf(werr, "array close failed")
	}
	if wcerr := buf.Flush(); wcerr != nil {
		return stats, Abortf(wcerr, "json buffer flush failed")
	}
	return stats, nil
}

// jsonRawString converts one cell string to its JSON literal.
func jsonRawString(s string) json.RawMessage {
	b, err := json.Marshal(s)
	if err != nil {
		return json.RawMessage(`""`)
	}
	return json.RawMessage(b)
}

// jsonAttrsObject serializes the nested attrs object deterministically
// (encoding/json sorts map keys, so field order is stable across runs).
func jsonAttrsObject(attrs map[string]json.RawMessage) json.RawMessage {
	b, err := json.Marshal(attrs)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(b)
}

// jsonAttrValue renders one selected attr of an asset as JSON. Strings ride
// through the length cap like every other cell; numbers and booleans keep
// their natural JSON type; missing keys render as "" (consistent with the
// empty cell the CSV/XLSX writers produce).
func jsonAttrValue(attrs map[string]any, name string) json.RawMessage {
	v, ok := attrs[name]
	if !ok || v == nil {
		return jsonRawString("")
	}
	if s, isStr := v.(string); isStr {
		b, _ := json.Marshal(capLength(s))
		return json.RawMessage(b)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return jsonRawString(capLength(fmt.Sprintf("%v", v)))
	}
	return json.RawMessage(b)
}
