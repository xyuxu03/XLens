package urlhistory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultSourceEndpoints are the public, keyless archive APIs used by
	// DefaultSources. Common Crawl needs a concrete collection index URL
	// (rotates with each crawl), so it is never a silent default.
	defaultWaybackEndpoint = "https://web.archive.org/cdx/search/cdx"
	defaultOTXEndpoint     = "https://otx.alienvault.cloud/api/v1"

	defaultCCMaxPages = 10
	otxPageSize       = 200 // server-side page cap of the OTX url_list API
)

// DefaultSources returns the always-available sources: Wayback CDX and
// AlienVault OTX. Both are keyless HTTP APIs. To add Common Crawl, append
// NewCommonCrawlSource("<coll>-index URL") to the list — the collection id
// is a caller decision (fetch https://index.commoncrawl.org/collinfo.json
// to pick one).
func DefaultSources() []Source {
	return []Source{
		NewWaybackSource(""),
		NewOTXSource(""),
	}
}

// WaybackSource queries the Wayback Machine CDX server.
//
// Endpoint is the CDX server base URL; empty uses
// https://web.archive.org/cdx/search/cdx. Pagination uses CDX resume keys
// (showResumeKey=true): a resume key returned after fully delivering a
// page continues after it losslessly. When the emit callback stops
// mid-page, Fetch returns the incoming cursor as a REPLAY marker ("" replays
// the first request) so a resumed run re-fetches and re-delivers the page
// instead of skipping its undelivered rows; callers dedupe by
// Record.Normalized.
type WaybackSource struct {
	Endpoint string
}

func NewWaybackSource(endpoint string) *WaybackSource { return &WaybackSource{Endpoint: endpoint} }

func (s *WaybackSource) Name() string { return "wayback" }

func (s *WaybackSource) Fetch(ctx context.Context, env Env, q SourceQuery, emit func(Record) error) (string, error) {
	ep := s.Endpoint
	if ep == "" {
		ep = defaultWaybackEndpoint
	}
	vals := url.Values{}
	vals.Set("url", q.Domain)
	if q.IncludeSubdomains {
		vals.Set("matchType", "domain")
	} else {
		vals.Set("matchType", "host")
	}
	vals.Set("output", "json")
	vals.Set("fl", "original,timestamp,status,mimetype")
	vals.Set("collapse", "urlkey")
	if q.Limit > 0 {
		vals.Set("limit", strconv.Itoa(q.Limit))
	}
	vals.Set("showResumeKey", "true")
	if q.Cursor != "" {
		vals.Set("resumeKey", q.Cursor)
	}

	data, err := env.Get(ctx, ep+"?"+vals.Encode())
	if err != nil {
		return "", fmt.Errorf("wayback: %w", err)
	}
	rows, resumeKey, err := parseWaybackRows(data)
	if err != nil {
		return "", fmt.Errorf("wayback: %w", err)
	}
	for _, row := range rows {
		rec := Record{
			Source:    s.Name(),
			Original:  row.original,
			Timestamp: row.timestamp,
			Status:    row.status,
			MimeType:  row.mimetype,
		}
		if err := emit(rec); err != nil {
			// Budget stop mid-page: replay THIS request on resume. The
			// resume key points after the whole page and would skip the
			// fetched-but-undelivered rows; replaying the same request
			// and deduping by Normalized loses nothing. q.Cursor == ""
			// replays the first request.
			return q.Cursor, err
		}
	}
	// Every row of this request was delivered: the resume key (when the
	// server truncated at our limit) continues after them losslessly.
	// No key means the archive is exhausted for this query.
	return resumeKey, nil
}

// waybackRow is one CDX record mapped through the header row.
type waybackRow struct {
	original  string
	timestamp string
	status    string
	mimetype  string
}

// parseWaybackRows decodes the CDX JSON grid: row 0 is the header (when
// present), each following row is a record, and a single-element trailing
// row is the resume key.
func parseWaybackRows(data []byte) ([]waybackRow, string, error) {
	var grid [][]string
	if err := json.Unmarshal(data, &grid); err != nil {
		return nil, "", fmt.Errorf("parse cdx response: %w", err)
	}
	if len(grid) == 0 {
		return nil, "", nil
	}
	header := make([]string, len(grid[0]))
	for i, h := range grid[0] {
		header[i] = strings.ToLower(strings.TrimSpace(h))
	}
	isHeader := slices.Contains(header, "original")
	col := map[string]int{"original": 0, "timestamp": 1, "status": 2, "mimetype": 3}
	start := 0
	if isHeader {
		for i, h := range header {
			col[h] = i
		}
		start = 1
	}
	var out []waybackRow
	resumeKey := ""
	for _, r := range grid[start:] {
		if len(r) == 1 && len(header) > 1 {
			// showResumeKey=true appends the key as a lone cell.
			if k := strings.TrimSpace(r[0]); k != "" {
				resumeKey = k
			}
			continue
		}
		get := func(name string) string {
			i, ok := col[name]
			if !ok || i >= len(r) {
				return ""
			}
			return r[i]
		}
		out = append(out, waybackRow{
			original:  get("original"),
			timestamp: get("timestamp"),
			status:    get("status"),
			mimetype:  get("mimetype"),
		})
	}
	return out, resumeKey, nil
}

// CommonCrawlSource queries one Common Crawl index collection.
//
// Endpoint must be the full index URL including the collection id, e.g.
// "https://index.commoncrawl.org/CC-MAIN-2025-05-index" (see
// https://index.commoncrawl.org/collinfo.json for current collections).
// The index streams JSON lines ("url", "timestamp", "status", "mime") and
// paginates via the page parameter; the cursor is the next page number.
// When the emit callback stops mid-page, Fetch returns the CURRENT page
// number as a replay cursor so a resumed run re-fetches and re-delivers
// that page; callers dedupe by Record.Normalized.
type CommonCrawlSource struct {
	Endpoint string
}

func NewCommonCrawlSource(endpoint string) *CommonCrawlSource {
	return &CommonCrawlSource{Endpoint: endpoint}
}

func (s *CommonCrawlSource) Name() string { return "commoncrawl" }

func (s *CommonCrawlSource) Fetch(ctx context.Context, env Env, q SourceQuery, emit func(Record) error) (string, error) {
	ep := strings.TrimRight(s.Endpoint, "/")
	if ep == "" {
		return "", errors.New("commoncrawl: Endpoint with collection id is required (e.g. https://index.commoncrawl.org/CC-MAIN-2025-05-index)")
	}
	maxPages := q.MaxPages
	if maxPages <= 0 {
		maxPages = defaultCCMaxPages
	}
	page := 0
	if q.Cursor != "" {
		p, err := strconv.Atoi(strings.TrimSpace(q.Cursor))
		if err != nil || p < 0 {
			return "", fmt.Errorf("commoncrawl: invalid cursor %q", q.Cursor)
		}
		page = p
	}

	next := ""
	for i := 0; i < maxPages; i++ {
		if err := ctx.Err(); err != nil {
			return next, err
		}
		vals := url.Values{}
		if q.IncludeSubdomains {
			vals.Set("url", "*."+q.Domain)
		} else {
			vals.Set("url", q.Domain)
		}
		vals.Set("output", "json")
		vals.Set("page", strconv.Itoa(page))
		data, err := env.Get(ctx, ep+"?"+vals.Encode())
		if err != nil {
			return next, fmt.Errorf("commoncrawl: %w", err)
		}
		rows, err := parseCCLines(data)
		if err != nil {
			return next, fmt.Errorf("commoncrawl: %w", err)
		}
		if len(rows) == 0 {
			return "", nil // empty page: index exhausted
		}
		pageNext := strconv.Itoa(page + 1)
		for _, row := range rows {
			rec := Record{
				Source:    s.Name(),
				Original:  row.url,
				Timestamp: row.timestamp,
				Status:    row.status,
				MimeType:  row.mime,
			}
			if err := emit(rec); err != nil {
				// Budget stop mid-page: replay the CURRENT page on
				// resume (page+1 would skip its undelivered rows).
				return strconv.Itoa(page), err
			}
		}
		next = pageNext
		page++
		delay(ctx, q.PageDelay)
	}
	// maxPages reached while the last page still had data: more exists.
	return next, nil
}

// ccRow is one Common Crawl index line.
type ccRow struct {
	url       string
	timestamp string
	status    string
	mime      string
}

// parseCCLines splits the JSON-lines body; a malformed line fails the
// source (the aggregator records it) instead of silently dropping records.
func parseCCLines(data []byte) ([]ccRow, error) {
	var out []ccRow
	rest := data
	for len(rest) > 0 {
		var line []byte
		if i := bytes.IndexByte(rest, '\n'); i >= 0 {
			line, rest = rest[:i], rest[i+1:]
		} else {
			line, rest = rest, nil
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var raw struct {
			URL       string `json:"url"`
			Timestamp string `json:"timestamp"`
			Status    string `json:"status"`
			Mime      string `json:"mime"`
		}
		if err := json.Unmarshal(line, &raw); err != nil {
			snippet := string(line)
			if len(snippet) > 80 {
				snippet = snippet[:80] + "..."
			}
			return nil, fmt.Errorf("parse index line %q: %w", snippet, err)
		}
		if raw.URL == "" {
			return nil, errors.New("parse index line: missing url field")
		}
		out = append(out, ccRow{url: raw.URL, timestamp: raw.Timestamp, status: raw.Status, mime: raw.Mime})
	}
	return out, nil
}

// OTXSource queries the AlienVault OTX url_list API.
//
// Endpoint is the API base (default https://otx.alienvault.cloud/api/v1);
// IncludeSubdomains selects the /indicators/domain/ form (host + all
// subdomains) while the default uses /indicators/hostname/ (exact host).
// Pagination walks the offset parameter while the response says has_next;
// the cursor is the next offset. When the emit callback stops mid-page,
// Fetch returns the CURRENT offset as a replay cursor so a resumed run
// re-fetches and re-delivers that page; callers dedupe by
// Record.Normalized.
type OTXSource struct {
	Endpoint string
}

func NewOTXSource(endpoint string) *OTXSource { return &OTXSource{Endpoint: endpoint} }

func (s *OTXSource) Name() string { return "alienvault-otx" }

func (s *OTXSource) Fetch(ctx context.Context, env Env, q SourceQuery, emit func(Record) error) (string, error) {
	ep := strings.TrimRight(s.Endpoint, "/")
	if ep == "" {
		ep = defaultOTXEndpoint
	}
	section := "hostname"
	if q.IncludeSubdomains {
		section = "domain"
	}
	offset := 0
	if q.Cursor != "" {
		o, err := strconv.Atoi(strings.TrimSpace(q.Cursor))
		if err != nil || o < 0 {
			return "", fmt.Errorf("alienvault-otx: invalid cursor %q", q.Cursor)
		}
		offset = o
	}
	pageSize := otxPageSize
	if q.Limit > 0 && q.Limit < pageSize {
		pageSize = q.Limit
	}

	next := ""
	for pages := 0; ; pages++ {
		if err := ctx.Err(); err != nil {
			return next, err
		}
		vals := url.Values{}
		vals.Set("limit", strconv.Itoa(pageSize))
		vals.Set("offset", strconv.Itoa(offset))
		u := fmt.Sprintf("%s/indicators/%s/%s/url_list?%s",
			ep, section, url.PathEscape(q.Domain), vals.Encode())
		data, err := env.Get(ctx, u)
		if err != nil {
			return next, fmt.Errorf("alienvault-otx: %w", err)
		}
		var page struct {
			HasNext bool     `json:"has_next"`
			URLList []otxURL `json:"url_list"`
		}
		if err := json.Unmarshal(data, &page); err != nil {
			return next, fmt.Errorf("alienvault-otx: %w", err)
		}
		pageNext := offset + len(page.URLList)
		for _, e := range page.URLList {
			if e.URL == "" {
				continue
			}
			rec := Record{
				Source:    s.Name(),
				Original:  e.URL,
				Timestamp: e.Date,
			}
			if e.HTTPStatusCode != 0 {
				rec.Status = strconv.Itoa(e.HTTPStatusCode)
			}
			rec.MimeType = e.Mime
			if err := emit(rec); err != nil {
				// Budget stop mid-page: replay the CURRENT offset page
				// on resume (pageNext would skip its undelivered
				// entries).
				return strconv.Itoa(offset), err
			}
		}
		if !page.HasNext {
			return "", nil
		}
		next = strconv.Itoa(pageNext)
		offset = pageNext
		if q.MaxPages > 0 && pages+1 >= q.MaxPages {
			return next, nil
		}
		delay(ctx, q.PageDelay)
	}
}

// otxURL is one entry of the OTX url_list response.
type otxURL struct {
	URL            string `json:"url"`
	Date           string `json:"date"`
	HTTPStatusCode int    `json:"http_status_code"`
	Mime           string `json:"mime"`
}

// delay sleeps for d while staying responsive to ctx cancellation.
func delay(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
