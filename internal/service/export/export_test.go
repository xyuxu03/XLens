package export

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// fakeSource is the in-memory page provider: it honors offset/limit exactly
// like the store's ListAssets contract, so the writers' pagination is tested
// against realistic page shapes.
type fakeSource struct {
	items []*asset.Asset
}

func (f *fakeSource) ListAssets(ctx context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	if q.Offset < 0 || q.Offset >= len(f.items) {
		return nil, nil
	}
	end := q.Offset + q.Limit
	if end > len(f.items) || q.Limit <= 0 {
		end = len(f.items)
	}
	return f.items[q.Offset:end], nil
}

// failingSource returns one good page then a store error, to pin the
// commit-after-failure semantics.
type failingSource struct{ pages int }

func (f *failingSource) ListAssets(ctx context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	f.pages++
	if f.pages == 1 {
		// A FULL page forces the walk to fetch page 2 (the store failure),
		// covering the true mid-stream case: some rows already on the wire.
		out := make([]*asset.Asset, 0, q.Limit)
		if q.Limit > pageSize {
			q.Limit = pageSize
		}
		if q.Limit <= 0 {
			q.Limit = 1
		}
		for i := 0; i < q.Limit; i++ {
			out = append(out, &asset.Asset{
				ID: "a" + strconv.Itoa(i), ProjectID: "p", Type: asset.TypeDomain,
				Value: "a.example.com", FirstSeen: testTime(0), LastSeen: testTime(0),
			})
		}
		return out, nil
	}
	return nil, errors.New("store exploded")
}

// testTime builds a deterministic timestamp (hour offset from the epoch
// anchor keeps every fixture sortable and readable).
func testTime(hour int) time.Time {
	return time.Date(2026, 1, 1, hour, 0, 0, 0, time.UTC)
}

func mk(n int) []*asset.Asset {
	out := make([]*asset.Asset, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, &asset.Asset{
			ID: "a" + strconv.Itoa(i), ProjectID: "p", Type: asset.TypeDomain,
			Value:     "host" + strconv.Itoa(i) + ".example.com",
			FirstSeen: testTime(0), LastSeen: testTime(1),
		})
	}
	return out
}

func defaultOpts(format Format, limit int) Options {
	fields, err := ParseFields("")
	if err != nil {
		panic(err)
	}
	return Options{Format: format, Fields: fields, Limit: limit}
}

func runWrite(t *testing.T, format Format, limit int, src Source, reveal bool) (Stats, []byte) {
	t.Helper()
	opts := defaultOpts(format, limit)
	opts.RevealSecrets = reveal
	var buf bytes.Buffer
	stats, err := Write(context.Background(), src, asset.AssetQuery{ProjectID: "p"}, opts, &buf)
	require.NoError(t, err)
	return stats, buf.Bytes()
}

// rowValue reads the given column of a parsed CSV body.
func rowValue(t *testing.T, body []byte, row int, column string) string {
	t.Helper()
	r := csv.NewReader(bytes.NewReader(body[3:])) // skip BOM
	rows, err := r.ReadAll()
	require.NoError(t, err)
	return rows[row][colIndex(t, rows[0], column)]
}

func colIndex(t *testing.T, header []string, name string) int {
	t.Helper()
	for i, h := range header {
		if h == name {
			return i
		}
	}
	t.Fatalf("column %q missing from header %v", name, header)
	return -1
}

func csvRows(t *testing.T, body []byte) [][]string {
	t.Helper()
	r := csv.NewReader(bytes.NewReader(body[3:]))
	rows, err := r.ReadAll()
	require.NoError(t, err)
	return rows
}

// ---------------------------------------------------------------------------
// validation helpers
// ---------------------------------------------------------------------------

func TestParseFormat(t *testing.T) {
	for raw, want := range map[string]Format{"": FormatCSV, "csv": FormatCSV, "JSON": FormatJSON, "xlsx": FormatXLSX} {
		got, err := ParseFormat(raw)
		require.NoError(t, err, raw)
		require.Equal(t, want, got, raw)
	}
	_, err := ParseFormat("xls")
	require.Error(t, err)
	require.Contains(t, err.Error(), "csv|json|xlsx")
}

func TestParseFieldsWhitelist(t *testing.T) {
	fields, err := ParseFields("")
	require.NoError(t, err)
	require.Equal(t, DefaultFields(), fields, "default = all base fields")
	fields, err = ParseFields("value,id")
	require.NoError(t, err)
	require.Equal(t, []string{"value", "id"}, fields, "requested order must win")
	for _, bad := range []string{"request", "body", "context", "policy"} {
		_, err = ParseFields(bad)
		require.Error(t, err, "field %q must be rejected", bad)
	}
}

func TestParseAttrFieldsWhitelist(t *testing.T) {
	// Raw scan material never makes it onto the export allow-list.
	for _, denied := range []string{"headers", "context", "request", "response", "body", "params", "policy_snapshot"} {
		require.False(t, AttrExportAllowed(denied), "%q must not be exportable", denied)
		_, err := ParseAttrFields(denied)
		require.Error(t, err, "attr %q must be rejected", denied)
	}
	fields, err := ParseAttrFields("title,severity")
	require.NoError(t, err)
	require.Equal(t, []string{"title", "severity"}, fields)
	fields, err = ParseAttrFields("")
	require.NoError(t, err)
	require.Empty(t, fields)
}

func TestValidateLimit(t *testing.T) {
	n, err := ValidateLimit("")
	require.NoError(t, err)
	require.Equal(t, DefaultLimit, n)
	n, err = ValidateLimit("42")
	require.NoError(t, err)
	require.Equal(t, 42, n)
	for _, bad := range []string{"0", "-3", "abc", strconv.Itoa(MaxLimit + 1)} {
		_, err = ValidateLimit(bad)
		require.Error(t, err, "limit %q must be rejected", bad)
	}
}

func TestNeutralizeCell(t *testing.T) {
	require.Equal(t, "'=1+1", NeutralizeCell("=1+1"))
	require.Equal(t, "'+cmd", NeutralizeCell("+cmd"))
	require.Equal(t, "'-2", NeutralizeCell("-2"))
	require.Equal(t, "'@x", NeutralizeCell("@x"))
	require.Equal(t, "' =1+1", NeutralizeCell(" =1+1"), "leading spaces do not hide the formula")
	require.Equal(t, "'\t=1", NeutralizeCell("\t=1"), "control chars do not hide the formula")
	require.Equal(t, "hello world =equals inside", NeutralizeCell("hello world =equals inside"))
	require.Equal(t, "plain value", NeutralizeCell("plain value"))
	require.Equal(t, "", NeutralizeCell(""))
}

// ---------------------------------------------------------------------------
// CSV writer
// ---------------------------------------------------------------------------

func TestCSVInjectionAndBOM(t *testing.T) {
	src := &fakeSource{items: []*asset.Asset{
		{ID: "a1", ProjectID: "p", Type: asset.TypeDomain, Value: "=HYPERLINK(1)", FirstSeen: testTime(0), LastSeen: testTime(0)},
		{ID: "a2", ProjectID: "p", Type: asset.TypeDomain, Value: "+42", FirstSeen: testTime(0), LastSeen: testTime(0)},
		{ID: "a3", ProjectID: "p", Type: asset.TypeDomain, Value: "@SUM(A1:A2)", FirstSeen: testTime(0), LastSeen: testTime(0)},
		{ID: "a4", ProjectID: "p", Type: asset.TypeDomain, Value: "plain.example.com", FirstSeen: testTime(0), LastSeen: testTime(0)},
	}}
	_, body := runWrite(t, FormatCSV, 100, src, false)
	require.Equal(t, csvBOM, string(body[:3]), "CSV must start with the UTF-8 BOM")
	rows := csvRows(t, body)
	require.Len(t, rows, 5) // 1 header + 4 data
	require.Equal(t, DefaultFields(), rows[0])
	require.Equal(t, "'=HYPERLINK(1)", rows[1][colIndex(t, rows[0], "value")])
	require.Equal(t, "'+42", rows[2][colIndex(t, rows[0], "value")])
	require.Equal(t, "'@SUM(A1:A2)", rows[3][colIndex(t, rows[0], "value")])
	require.Equal(t, "plain.example.com", rows[4][colIndex(t, rows[0], "value")])
}

// TestCSVMultiPageAndLimit verifies the paginated pull: 2501 items stream
// over three pages without ever holding the full set, and the limit budget
// truncates honestly.
func TestCSVMultiPageAndLimit(t *testing.T) {
	src := &fakeSource{items: mk(2501)}
	stats, body := runWrite(t, FormatCSV, 50000, src, false)
	require.Equal(t, 2501, stats.Rows)
	require.False(t, stats.Truncated)
	require.Len(t, csvRows(t, body), 2502)

	stats, _ = runWrite(t, FormatCSV, 100, src, false)
	require.Equal(t, 100, stats.Rows)
	require.True(t, stats.Truncated, "budget spent without seeing the end")
}

// ---------------------------------------------------------------------------
// JSON writer
// ---------------------------------------------------------------------------

func TestJSONEmptyArray(t *testing.T) {
	_, body := runWrite(t, FormatJSON, 100, &fakeSource{}, false)
	require.Equal(t, "[]", string(body), "empty export must be exactly []")
}

func TestJSONStructureAndMasking(t *testing.T) {
	src := &fakeSource{items: []*asset.Asset{
		{
			ID: "a1", ProjectID: "p", Type: asset.TypeSecret, Value: "SECRET-RAW-SENTINEL",
			Attrs:     map[string]any{"kind": "aws-access-key-id", "from": "https://x.example.com/app.js"},
			FirstSeen: testTime(0), LastSeen: testTime(0),
		},
		{
			ID: "a2", ProjectID: "p", Type: asset.TypeWebApp, Value: "https://app.example.com",
			Attrs:     map[string]any{"title": "Backoffice", "headers": map[string]any{"Set-Cookie": "SESSION-SENTINEL"}},
			FirstSeen: testTime(0), LastSeen: testTime(0),
		},
	}}
	fields, err := ParseFields("id,type,value")
	require.NoError(t, err)
	attrFields, err := ParseAttrFields("kind,title")
	require.NoError(t, err)

	// Masked by default (viewer and admin alike).
	var buf bytes.Buffer
	stats, err := Write(context.Background(), src, asset.AssetQuery{ProjectID: "p"},
		Options{Format: FormatJSON, Fields: fields, AttrFields: attrFields, Limit: 100}, &buf)
	require.NoError(t, err)
	require.Equal(t, 2, stats.Rows)
	require.NotContains(t, buf.String(), "SECRET-RAW-SENTINEL", "masked export")
	require.Contains(t, buf.String(), "‹masked›", "masked form present")
	require.NotContains(t, buf.String(), "SESSION-SENTINEL", "raw headers attr never exported")
	require.NotContains(t, buf.String(), "headers", "the dangerous attr key is not selectable at all")

	var items []map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &items))
	require.Len(t, items, 2)
	require.Equal(t, "a1", items[0]["id"])
	attrs, ok := items[0]["attrs"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "aws-access-key-id", attrs["kind"])

	// RevealSecrets=true keeps the raw value (the transport gate flipping
	// this on lives in the API layer).
	buf.Reset()
	_, err = Write(context.Background(), src, asset.AssetQuery{ProjectID: "p"},
		Options{Format: FormatJSON, Fields: fields, AttrFields: attrFields, Limit: 100, RevealSecrets: true}, &buf)
	require.NoError(t, err)
	require.Contains(t, buf.String(), "SECRET-RAW-SENTINEL", "explicit reveal expects plaintext")
}

func TestJSONMultiPageLimit(t *testing.T) {
	src := &fakeSource{items: mk(2501)}
	stats, body := runWrite(t, FormatJSON, 50000, src, false)
	require.Equal(t, 2501, stats.Rows)
	var items []map[string]any
	require.NoError(t, json.Unmarshal(body, &items))
	require.Len(t, items, 2501)

	stats, body = runWrite(t, FormatJSON, 100, src, false)
	require.Equal(t, 100, stats.Rows)
	require.True(t, stats.Truncated)
	require.NoError(t, json.Unmarshal(body, &items))
	require.Len(t, items, 100)
}

// ---------------------------------------------------------------------------
// XLSX writer
// ---------------------------------------------------------------------------

func TestXLSXReadableAndBounded(t *testing.T) {
	src := &fakeSource{items: mk(3)}
	_, body := runWrite(t, FormatXLSX, 100, src, false)
	f, err := excelize.OpenReader(bytes.NewReader(body))
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	rows, err := f.GetRows(f.GetSheetName(0))
	require.NoError(t, err)
	require.Len(t, rows, 4, "header + 3 assets")
	require.Equal(t, DefaultFields(), rows[0])
	require.Contains(t, rows[1], "host0.example.com")
}

func TestXLSXRowCeiling(t *testing.T) {
	src := &fakeSource{items: mk(25000)}
	stats, _ := runWrite(t, FormatXLSX, 50000, src, false)
	require.Equal(t, MaxXLSXRows, stats.Rows, "XLSX row ceiling enforced")
	require.True(t, stats.Truncated)
}

func TestXLSXMaskedSecretAndInjection(t *testing.T) {
	src := &fakeSource{items: []*asset.Asset{
		{
			ID: "a1", ProjectID: "p", Type: asset.TypeSecret, Value: "SECRET-RAW-SENTINEL",
			FirstSeen: testTime(0), LastSeen: testTime(0),
		},
		{
			ID: "a2", ProjectID: "p", Type: asset.TypeDomain, Value: "=1+1",
			FirstSeen: testTime(0), LastSeen: testTime(0),
		},
	}}
	_, body := runWrite(t, FormatXLSX, 10, src, false)
	// The sentinel must not survive anywhere in the compressed archive.
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	for _, zf := range zr.File {
		rc, err := zf.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		_ = rc.Close()
		require.NoError(t, err)
		require.NotContains(t, string(content), "SECRET-RAW-SENTINEL")
	}
	// The formula-shaped cell gets the same neutralization as CSV.
	f, err := excelize.OpenReader(bytes.NewReader(body))
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	rows, err := f.GetRows(f.GetSheetName(0))
	require.NoError(t, err)
	require.Len(t, rows, 3)
	require.Equal(t, "'=1+1", rows[2][colIndex(t, rows[0], "value")])
}

// ---------------------------------------------------------------------------
// flow control / failure honesty
// ---------------------------------------------------------------------------

func TestContextCancellationAborts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var buf bytes.Buffer
	_, err := Write(ctx, &fakeSource{items: mk(10)}, asset.AssetQuery{}, defaultOpts(FormatJSON, 100), &buf)
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrStreamAborted))
	require.NotContains(t, buf.String(), "]", "no fake-complete closing bracket")
}

func TestMidStreamFailureKeepsBodyHonest(t *testing.T) {
	src := &failingSource{}
	var buf bytes.Buffer
	stats, err := Write(context.Background(), src, asset.AssetQuery{}, defaultOpts(FormatJSON, 2500), &buf)
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrStreamAborted), "store failures are stream aborts: %v", err)
	require.Equal(t, pageSize, stats.Rows, "rows written before the failure are reported")
	require.NotContains(t, buf.String(), "]", "an aborted array stays open — no fake success")
}

func TestCellCapTruncatesHugeValues(t *testing.T) {
	huge := strings.Repeat("x", MaxCellBytes+4000)
	src := &fakeSource{items: []*asset.Asset{
		{ID: "a1", ProjectID: "p", Type: asset.TypeDomain, Value: huge, FirstSeen: testTime(0), LastSeen: testTime(0)},
	}}
	fields, _ := ParseFields("value")
	var buf bytes.Buffer
	_, err := Write(context.Background(), src, asset.AssetQuery{},
		Options{Format: FormatCSV, Fields: fields, Limit: 10}, &buf)
	require.NoError(t, err)
	rows := csvRows(t, buf.Bytes())
	require.Len(t, rows, 2)
	require.Len(t, rows[1][0], MaxCellBytes+len(TruncateMark))
	require.True(t, strings.HasSuffix(rows[1][0], TruncateMark))
}

func TestMaxBytesExactBoundaryAndOverflow(t *testing.T) {
	for _, format := range []Format{FormatCSV, FormatJSON, FormatXLSX} {
		t.Run(string(format), func(t *testing.T) {
			src := &fakeSource{items: []*asset.Asset{
				{ID: "aaaaa", ProjectID: "p", Type: asset.TypeDomain, Value: "bbbbbbbbbbbbbbb", FirstSeen: testTime(0), LastSeen: testTime(0)},
				{ID: "ccccc", ProjectID: "p", Type: asset.TypeDomain, Value: "ddddddddddddddd", FirstSeen: testTime(10), LastSeen: testTime(10)},
			}}
			opts := Options{Format: format, Fields: []string{"id", "value"}, Limit: 2, maxBytes: 40}
			var buf bytes.Buffer
			stats, err := Write(context.Background(), src, asset.AssetQuery{}, opts, &buf)
			require.NoError(t, err)
			require.Equal(t, 2, stats.Rows)
			require.Equal(t, int(40), stats.Bytes)

			var over bytes.Buffer
			opts.maxBytes = 39
			stats, err = Write(context.Background(), src, asset.AssetQuery{}, opts, &over)
			require.ErrorIs(t, err, ErrExportTooLarge)
			require.Zero(t, stats.Rows)
			require.Zero(t, stats.Bytes)
			require.Equal(t, "byte budget exceeded", stats.Aborted)
		})
	}
}

func TestMaxBytesStopsMidStreamAndKeepsBodyHonest(t *testing.T) {
	items := make([]*asset.Asset, 0, 2000)
	for i := 0; i < 2000; i++ {
		items = append(items, &asset.Asset{ID: "a" + strconv.Itoa(i), ProjectID: "p", Type: asset.TypeDomain, Value: "v", FirstSeen: testTime(0), LastSeen: testTime(0)})
	}
	src := &fakeSource{items: items}
	for _, format := range []Format{FormatCSV, FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			opts := Options{Format: format, Fields: []string{"id"}, Limit: 2000, maxBytes: 5000}
			var buf bytes.Buffer
			stats, err := Write(context.Background(), src, asset.AssetQuery{}, opts, &buf)
			require.ErrorIs(t, err, ErrExportTooLarge)
			require.Greater(t, stats.Rows, 0)
			require.Greater(t, stats.Bytes, 0)
			require.LessOrEqual(t, stats.Bytes, 5000)
			require.Equal(t, "byte budget exceeded", stats.Aborted)
			if format == FormatJSON {
				require.False(t, strings.HasSuffix(strings.TrimSpace(buf.String()), "]"))
			} else {
				rows := csvRows(t, buf.Bytes())
				require.Equal(t, stats.Rows, len(rows)-1)
			}
		})
	}
}

func TestTagsAndTimeFormat(t *testing.T) {
	src := &fakeSource{items: []*asset.Asset{
		{
			ID: "a1", ProjectID: "p", Type: asset.TypeWebApp, Value: "https://x.example.com",
			Tags: []string{"vip", "prod"}, Source: "http_probe",
			FirstSeen: testTime(8), LastSeen: testTime(9),
		},
	}}
	_, body := runWrite(t, FormatCSV, 10, src, false)
	rows := csvRows(t, body)
	require.Len(t, rows, 2)
	h := rows[0]
	require.Equal(t, "vip,prod", rows[1][colIndex(t, h, "tags")])
	require.Equal(t, "http_probe", rows[1][colIndex(t, h, "source")])
	require.Equal(t, "2026-01-01T08:00:00Z", rows[1][colIndex(t, h, "first_seen")])
	require.Equal(t, "2026-01-01T09:00:00Z", rows[1][colIndex(t, h, "last_seen")])
	require.Equal(t, "p", rows[1][colIndex(t, h, "project_id")])
}

func TestPreflightSurfacesSourceErrors(t *testing.T) {
	require.Error(t, Preflight(context.Background(), &failingSource{pages: 1}, asset.AssetQuery{}))
	require.NoError(t, Preflight(context.Background(), &fakeSource{items: mk(1)}, asset.AssetQuery{}))
}
