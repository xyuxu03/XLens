package export

import (
	"context"
	"io"

	"github.com/xuri/excelize/v2"
	"github.com/xyuxu/xlens/internal/core/asset"
)

// writeXLSX builds a single-sheet workbook with excelize's StreamWriter:
// rows stream into the sheet as pages arrive (never the whole result set in
// memory), cells are formula-neutralized and length-capped, and the row
// budget is the tighter XLSX ceiling (spreadsheet serialization keeps the
// sheet in memory, so it gets its own cap on top of the request limit).
//
// excelize serializes to the writer only on File.Write; the whole build can
// therefore fail BEFORE any byte hits the response — the handler writes the
// HTTP headers only after the walk succeeded. If File.Write itself fails
// mid-response the error is returned as ErrStreamAborted and the caller
// logs loudly instead of pretending the download completed.
func writeXLSX(ctx context.Context, src Source, q asset.AssetQuery, opts Options, out io.Writer) (Stats, error) {
	cols := columns{fields: opts.Fields, attrs: opts.AttrFields}

	effective := opts
	if effective.Limit <= 0 || effective.Limit > MaxXLSXRows {
		if effective.Limit > MaxXLSXRows {
			effective.Limit = MaxXLSXRows
		} else {
			effective.Limit = DefaultLimit
		}
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		return Stats{Aborted: "xlsx setup failed"}, Abortf(err, "stream writer")
	}

	// Header row (1-based coordinates; row 1 = header).
	headerCells := make([]any, 0, len(cols.header()))
	for _, name := range cols.header() {
		style, err := f.NewStyle(&excelize.Style{
			Font: &excelize.Font{Bold: true},
		})
		if err != nil {
			return Stats{Aborted: "xlsx setup failed"}, Abortf(err, "header style")
		}
		headerCells = append(headerCells, excelize.Cell{StyleID: style, Value: name})
	}
	if err := sw.SetRow("A1", headerCells); err != nil {
		return Stats{Aborted: "xlsx setup failed"}, Abortf(err, "header row")
	}

	// Data rows follow the header: excelize's StreamWriter requires
	// strictly increasing row coordinates, so the counter starts at the
	// header's row (1) and pre-increments.
	rowN := 1
	stats, err := walk(ctx, src, q, effective, cols, func(page [][]string, _ []*asset.Asset) error {
		for _, row := range page {
			rowN++
			cells := make([]any, 0, len(row))
			for _, cell := range row {
				cells = append(cells, capCell(cell))
			}
			cellRef, err := excelize.CoordinatesToCellName(1, rowN)
			if err != nil {
				return err
			}
			if err := sw.SetRow(cellRef, cells); err != nil {
				return err
			}
		}
		// Streaming budget: push the buffered rows into the serializer at
		// every page boundary so memory stays a page, not a workbook.
		return sw.Flush()
	})
	if err != nil {
		return stats, err
	}
	if err := sw.Flush(); err != nil {
		return stats, Abortf(err, "xlsx flush")
	}
	if err := f.Write(out); err != nil {
		return stats, Abortf(err, "xlsx serialize")
	}
	return stats, nil
}

// Write dispatches one export request to the format writer. The caller has
// already resolved the query and built the options via the Parse*/Validate
// helpers. Writers stream page-by-page; for XLSX the bytes serialize in a
// single final pass (bounded by the row/cell caps), so the HTTP layer can
// buffer it and keep error reporting before headers.
func Write(ctx context.Context, src Source, q asset.AssetQuery, opts Options, out io.Writer) (Stats, error) {
	opts = withMaxBytes(opts, opts.maxBytes)
	switch opts.Format {
	case FormatCSV:
		return writeCSV(ctx, src, q, opts, out)
	case FormatJSON:
		return writeJSON(ctx, src, q, opts, out)
	case FormatXLSX:
		return writeXLSX(ctx, src, q, opts, out)
	default:
		return Stats{}, Abortf(nil, "unknown format %q", opts.Format)
	}
}
