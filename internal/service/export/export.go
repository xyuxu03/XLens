// Package export implements the bounded, streaming, synchronous asset
// export. One request = one response: no async task table, no second queue,
// no temporary files on disk. Everything happens in-process, page by page,
// behind hard caps.
//
// Layering: the API layer (internal/api/export.go) parses the request,
// resolves project/scan ids through the existing services and enforces the
// include_secrets permission. This package owns validation of the
// export-specific knobs (format, field whitelists, limit) and the writers.
// It reaches assets ONLY through the Source interface — the API wires it to
// the existing intel.QueryService, so no path bypasses the service layer to
// storage.
//
// Field policy (deny by default): the exported base fields are
// id/project_id/type/value/source/tags/first_seen/last_seen; attribute
// columns must be explicitly selected from an allow-list. Raw
// request/response/body/context material is never exported — those keys are
// not on any allow-list. Secret assets are masked with the platform-wide
// asset.MaskedAsset policy unless the caller passed an explicit
// Options.RevealSecrets (the API honors that only for system_admin).
package export

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// Format is one supported export encoding.
type Format string

const (
	FormatCSV  Format = "csv"
	FormatJSON Format = "json"
	FormatXLSX Format = "xlsx"
)

// Output caps. Defaults are generous for a console user; the hard ceilings
// keep one export bounded in rows and bytes no matter what a client asks
// for. XLSX additionally carries a dedicated row ceiling: spreadsheet
// serialization holds the sheet in memory, so its budget is deliberately
// tighter than the CSV/JSON streaming paths.
const (
	DefaultLimit = 10000
	MaxLimit     = 50000
	MaxXLSXRows  = 20000
	pageSize     = 1000
	MaxCellBytes = 32000 // below Excel's hard 32767-char cell limit
	// MaxExportBytes is the hard total-payload budget. It counts the
	// uncompressed cell strings emitted by walk, not the encoded wire
	// size, and applies to every format. It is not exposed through the API;
	// internal callers (and tests) may request a tighter budget only.
	MaxExportBytes = DefaultMaxExportBytes
	TruncateMark   = "…[truncated]"
	csvBOM         = "\ufeff" // so Excel opens UTF-8 CSV correctly (matches the ICP export)
	cellTimeFormat = time.RFC3339
)

// DefaultMaxExportBytes bounds the uncompressed payload of one export. It
// complements the row/cell caps: 20k rows x many columns x 32KB cells would
// otherwise be a multi-gigabyte OOM vector in the in-memory XLSX path.
const DefaultMaxExportBytes = 512 << 20

// allowedFields is the base-field allow-list, in the default column order.
// Deny by default: anything not listed is rejected up front.
var allowedFields = []string{
	"id", "project_id", "type", "value", "source",
	"tags", "first_seen", "last_seen",
}

// allowedAttrFields lists the attribute columns that may be exported. It is
// built from the public query filter allow-list (asset.AttrFilterAllowed —
// the same keys /assets filtering uses) plus a few display-composite keys
// that are safe to copy into a spreadsheet. Raw scan material (request /
// response / header bodies / context) is deliberately absent.
var allowedAttrFields = map[string]bool{
	"severity": true, "status_code": true, "port": true, "scheme": true,
	"content_type": true, "redirect_to": true, "auth_required": true,
}

func init() {
	for _, k := range []string{
		"title", "server", "webserver", "ip", "ips", "cname", "record_type",
		"method", "template_id", "cve", "kind", "from", "host", "path",
		"technology", "technologies", "favicon", "mmh3",
		"issuer", "subject", "san", "sha1", "sha256", "os", "name",
		"matched_url",
	} {
		allowedAttrFields[k] = true
	}
}

// AttrExportAllowed reports whether one attribute key may be exported.
func AttrExportAllowed(key string) bool { return allowedAttrFields[key] }

// Options is the validated export request (transport-independent).
type Options struct {
	Format Format
	// Fields are the ordered base columns to export.
	Fields []string
	// AttrFields are the ordered attribute columns to export.
	AttrFields []string
	// Limit is the row budget (1..MaxLimit).
	Limit int
	// RevealSecrets keeps secret asset values raw instead of masking them.
	// The API layer clears this unless the principal is system_admin and
	// explicitly requested plaintext export.
	RevealSecrets bool

	// maxBytes is the internal uncompressed-cell-payload budget. It is
	// omitted by the API (transport only knows Fields/AttrFields/Limit) and
	// is used by in-package callers/tests via withMaxBytes.
	maxBytes int
}

// withMaxBytes returns opts with an internal payload budget. Requests above
// MaxExportBytes are clamped to the hard ceiling; non-positive values mean
// DefaultMaxExportBytes.
func withMaxBytes(opts Options, bytes int) Options {
	switch {
	case bytes <= 0:
		opts.maxBytes = DefaultMaxExportBytes
	case bytes > MaxExportBytes:
		opts.maxBytes = MaxExportBytes
	default:
		opts.maxBytes = bytes
	}
	return opts
}

// Source is the asset page provider. The production wiring is the existing
// intel.QueryService (ListAssets); tests use in-memory fakes. Keeping the
// interface here is what lets the writers stay burst-free: page-by-page
// enumeration, never a full result set in memory.
type Source interface {
	ListAssets(ctx context.Context, q asset.AssetQuery) ([]*asset.Asset, error)
}

// Stats reports what an export actually produced (audit + logs; no content).
type Stats struct {
	Rows      int
	Truncated bool   // the limit budget stopped the walk
	Aborted   string // non-empty when the stream ended early: the reason
	Bytes     int    // uncompressed cell payload actually emitted
}

// ParseFormat validates a requested format string. Empty means the CSV
// default (the same fill-value behavior as the limit/fields parameters).
func ParseFormat(s string) (Format, error) {
	switch Format(strings.ToLower(strings.TrimSpace(s))) {
	case "":
		return FormatCSV, nil
	case FormatCSV:
		return FormatCSV, nil
	case FormatJSON:
		return FormatJSON, nil
	case FormatXLSX:
		return FormatXLSX, nil
	default:
		return "", contract.Invalid(fmt.Sprintf("unknown export format %q (want csv|json|xlsx)", s))
	}
}

// ParseFields parses a comma-separated fields selection. Empty input means
// "the default column set" (all base fields, default order). Unknown values
// are a validation error, not a silent skip.
func ParseFields(raw string) ([]string, error) {
	allowed := map[string]string{}
	for _, f := range allowedFields {
		allowed[f] = f
	}
	return parseSelection(raw, allowed, DefaultFields(), "fields")
}

// DefaultFields returns the default base column set (a copy).
func DefaultFields() []string {
	out := make([]string, len(allowedFields))
	copy(out, allowedFields)
	return out
}

// ParseAttrFields parses a comma-separated attribute-column selection.
// Empty input means "no attribute columns".
func ParseAttrFields(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	names := map[string]string{}
	for k := range allowedAttrFields {
		names[k] = k
	}
	return parseSelection(raw, names, []string{}, "attr_fields")
}

func parseSelection(raw string, allowed map[string]string, def []string, what string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	seen := map[string]bool{}
	var out []string
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := allowed[item]; !ok {
			return nil, contract.Invalid(fmt.Sprintf("unknown %s selection %q", what, item))
		}
		if seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	if len(out) == 0 {
		return def, nil
	}
	return out, nil
}

// ValidateLimit clamps the requested row budget: empty/zero → default,
// negative or over the hard cap → validation error (never a silent slice).
func ValidateLimit(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultLimit, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, contract.Invalid("limit must be a positive integer")
	}
	if n > MaxLimit {
		return 0, contract.Invalid(fmt.Sprintf("limit %d exceeds the hard cap %d", n, MaxLimit))
	}
	return n, nil
}

// ErrStreamAborted wraps a mid-stream failure: the response headers are
// already on the wire, so the caller can log loudly but must NOT fake a
// successful complete document (no closing bracket for the JSON array, no
// trailing "done" marker). Callers can detect it with errors.Is.
var ErrStreamAborted = errors.New("export stream aborted")

// ErrExportTooLarge reports that the uncompressed cell payload exceeded the
// configured Bytes budget. XLSX rejects this before any browser header;
// CSV/JSON stop mid-stream and never emit a closing placeholder.
var ErrExportTooLarge = errors.New("export payload exceeds byte budget")

// Abortf builds a mid-stream abort wrapping the cause. The returned error
// unwraps to both ErrStreamAborted and the cause so callers can distinguish a
// budget overrun from a hard source/write failure.
func Abortf(cause error, format string, args ...any) error {
	if cause == nil {
		return fmt.Errorf("%w: %s", ErrStreamAborted, fmt.Sprintf(format, args...))
	}
	return fmt.Errorf("%w: %s: %w", ErrStreamAborted, fmt.Sprintf(format, args...), cause)
}

// columns is the compiled column layout shared by all writers.
type columns struct {
	fields []string
	attrs  []string
}

func (c columns) header() []string {
	out := make([]string, 0, len(c.fields)+len(c.attrs))
	out = append(out, c.fields...)
	return append(out, c.attrs...)
}

// row renders one asset into ordered cell strings. Attrs render only when
// the key was selected; missing attr keys render empty. Booleans render
// true/false, timestamps RFC3339, tags join with ",".
func (c columns) row(a *asset.Asset) []string {
	out := make([]string, 0, len(c.fields)+len(c.attrs))
	for _, f := range c.fields {
		out = append(out, baseField(f, a))
	}
	for _, name := range c.attrs {
		if v, ok := a.Attrs[name]; ok && v != nil {
			out = append(out, formatValue(v))
			continue
		}
		out = append(out, "")
	}
	return out
}

func baseField(f string, a *asset.Asset) string {
	switch f {
	case "id":
		return a.ID
	case "project_id":
		return a.ProjectID
	case "type":
		return string(a.Type)
	case "value":
		return a.Value
	case "source":
		return a.Source
	case "tags":
		return strings.Join(a.Tags, ",")
	case "first_seen":
		return a.FirstSeen.Format(cellTimeFormat)
	case "last_seen":
		return a.LastSeen.Format(cellTimeFormat)
	default:
		return "" // unreachable: parsed against the allow-list
	}
}

// formatValue renders one attribute value as a bounded cell string.
func formatValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		// Numbers and composite values render through the %v shape; plain
		// string lists join compactly.
		if l, ok := v.([]string); ok {
			return strings.Join(l, ",")
		}
		return fmt.Sprintf("%v", v)
	}
}

// capCell bounds one cell: length-capped first, then the spreadsheet
// formula-injection neutralization (leading =,+,-,@ after control chars
// gets a leading apostrophe, mirroring the ICP CSV export policy).
func capCell(s string) string {
	if len(s) > MaxCellBytes {
		s = s[:MaxCellBytes] + TruncateMark
	}
	return NeutralizeCell(s)
}

// NeutralizeCell prevents spreadsheet evaluation of cell content: when the
// first significant character is a formula initiator (=,+,-,@) the cell is
// prefixed with an apostrophe (rendered harmless). Control characters and
// spaces before it do not hide the intent.
func NeutralizeCell(s string) string {
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\ufeff' || (r < 0x20) || r == 0x7f {
			continue
		}
		switch r {
		case '=', '+', '-', '@':
			return "'" + s
		default:
			return s
		}
	}
	return s
}

// Preflight fetches a one-row probe page so the caller can surface store
// errors (and auth bugs) BEFORE writing any response header; export streams
// that follow can then assume the query at least executes.
func Preflight(ctx context.Context, src Source, q asset.AssetQuery) error {
	probe := q
	probe.Limit = 1
	probe.Offset = 0
	_, err := src.ListAssets(ctx, probe)
	return err
}
