package urlhistory

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// captureQuery stores the last request's query parameters.
type captureQuery struct {
	query atomic.Value // url.Values
}

func (c *captureQuery) get() url.Values {
	v, _ := c.query.Load().(url.Values)
	return v
}

// newTestEnv returns an Env wired to the test server's client.
func newTestEnv(ts *httptest.Server, maxBody int64) Env {
	if maxBody <= 0 {
		maxBody = 8 << 20
	}
	return Env{Client: ts.Client(), MaxBodyBytes: maxBody}
}

func TestWaybackSourceParsesRowsAndResumeKey(t *testing.T) {
	var hits atomic.Int64
	var capq captureQuery
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		capq.query.Store(r.URL.Query())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
          ["original","timestamp","status","mimetype"],
          ["http://example.com/","20230115000000","200","text/html"],
          ["http://example.com/old?x=1","20051201","404","text/html"],
          ["resume-key-42"]
        ]`))
	}))
	t.Cleanup(ts.Close)

	var emitted []Record
	src := NewWaybackSource(ts.URL)
	cursor, err := src.Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com", Limit: 10},
		func(r Record) error { emitted = append(emitted, r); return nil })
	require.NoError(t, err)
	require.Equal(t, "resume-key-42", cursor, "resume key must surface as the cursor")
	require.Len(t, emitted, 2)
	require.Equal(t, "http://example.com/", emitted[0].Original)
	require.Equal(t, "20230115000000", emitted[0].Timestamp)
	require.Equal(t, "200", emitted[0].Status)
	require.Equal(t, "text/html", emitted[0].MimeType)
	require.Equal(t, "wayback", emitted[0].Source)
	require.Equal(t, "404", emitted[1].Status)

	q := capq.get()
	require.Equal(t, "host", q.Get("matchType"))
	require.Equal(t, "example.com", q.Get("url"))
	require.Equal(t, "10", q.Get("limit"))
	require.Equal(t, "true", q.Get("showResumeKey"))
	require.Equal(t, "urlkey", q.Get("collapse"))
	require.Equal(t, int64(1), hits.Load())
}

func TestWaybackSourceCursorAndSubdomains(t *testing.T) {
	var capq captureQuery
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capq.query.Store(r.URL.Query())
		_, _ = w.Write([]byte(`[["original","timestamp","status","mimetype"],["http://example.com/","20230115","200","text/html"]]`))
	}))
	t.Cleanup(ts.Close)

	src := NewWaybackSource(ts.URL)
	cursor, err := src.Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com", IncludeSubdomains: true, Cursor: "rk-prev"},
		func(Record) error { return nil })
	require.NoError(t, err)
	require.Empty(t, cursor, "no resume key in response means the archive is exhausted")

	q := capq.get()
	require.Equal(t, "domain", q.Get("matchType"))
	require.Equal(t, "rk-prev", q.Get("resumeKey"))
}

func TestWaybackSourceBadResponses(t *testing.T) {
	// HTTP error status fails the source, mentioning the status.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(ts.Close)
	_, err := NewWaybackSource(ts.URL).Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com"}, func(Record) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), "status 500")

	// Oversized body fails the source with ErrResponseTooLarge.
	var big strings.Builder
	big.WriteString(`[["original","timestamp","status","mimetype"]`)
	for i := 0; i < 100; i++ {
		big.WriteString(`,["http://example.com/x","20230115","200","text/html"]`)
	}
	big.WriteString(`]`)
	ts2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(big.String()))
	}))
	t.Cleanup(ts2.Close)
	_, err = NewWaybackSource(ts2.URL).Fetch(context.Background(), newTestEnv(ts2, 64),
		SourceQuery{Domain: "example.com"}, func(Record) error { return nil })
	require.True(t, errors.Is(err, ErrResponseTooLarge), "got %v", err)

	// Malformed JSON fails the source.
	ts3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("this is not json"))
	}))
	t.Cleanup(ts3.Close)
	_, err = NewWaybackSource(ts3.URL).Fetch(context.Background(), newTestEnv(ts3, 0),
		SourceQuery{Domain: "example.com"}, func(Record) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), "parse cdx")
}

func TestWaybackSourceStopsOnEmitError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
          ["original","timestamp","status","mimetype"],
          ["http://example.com/1","20230115","200","text/html"],
          ["http://example.com/2","20230116","200","text/html"],
          ["rk-next"]
        ]`))
	}))
	t.Cleanup(ts.Close)

	// Budget stop mid-page: the cursor must REPLAY the current request
	// (here "" = restart), never the resume key — rk-next would skip the
	// second row, which was fetched but never delivered.
	calls := 0
	cursor, err := NewWaybackSource(ts.URL).Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com"},
		func(Record) error {
			calls++
			if calls == 2 {
				return ErrStop
			}
			return nil
		})
	require.True(t, errors.Is(err, ErrStop), "emit error must propagate unchanged, got %v", err)
	require.Empty(t, cursor, "first-page budget stop replays from the beginning")
	require.Equal(t, 2, calls)

	// A resumed run (cursor set) that stops again replays the same page.
	cursor, err = NewWaybackSource(ts.URL).Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com", Cursor: "rk-prev"},
		func(Record) error { return ErrStop })
	require.True(t, errors.Is(err, ErrStop))
	require.Equal(t, "rk-prev", cursor, "replay cursor = the incoming cursor")
}

func TestCommonCrawlSourceParsingAndPaging(t *testing.T) {
	var capq captureQuery
	var hits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		capq.query.Store(r.URL.Query())
		page := r.URL.Query().Get("page")
		switch page {
		case "", "0":
			_, _ = w.Write([]byte(
				`{"urlkey":"com,example)/","timestamp":"20240102000000","url":"http://example.com/a","status":"200","mime":"text/html"}` + "\n" +
					`{"urlkey":"com,example)/b","timestamp":"20240103","url":"http://example.com/b.js","status":"200","mime":"application/javascript"}` + "\n" +
					"\n"))
		case "1":
			_, _ = w.Write([]byte(`{"urlkey":"c","timestamp":"20240104","url":"http://example.com/c","status":"200","mime":"text/html"}` + "\n"))
		default:
			_, _ = w.Write([]byte(" \n"))
		}
	}))
	t.Cleanup(ts.Close)

	var emitted []Record
	src := NewCommonCrawlSource(ts.URL)
	cursor, err := src.Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com", IncludeSubdomains: true},
		func(r Record) error { emitted = append(emitted, r); return nil })
	require.NoError(t, err)
	require.Empty(t, cursor, "an empty page means exhausted")
	require.Len(t, emitted, 3)
	require.Equal(t, "http://example.com/a", emitted[0].Original)
	require.Equal(t, "20240102000000", emitted[0].Timestamp)
	require.Equal(t, "application/javascript", emitted[1].MimeType)
	require.Equal(t, "commoncrawl", emitted[0].Source)
	require.Equal(t, int64(3), hits.Load(), "pages 0,1,2 fetched; page 2 empty")
	require.Equal(t, "2", capq.get().Get("page"))

	// Cursor resumes at a page number; MaxPages caps the walk and yields
	// a continuation cursor.
	emitted = nil
	cursor, err = src.Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com", Cursor: "3", MaxPages: 1},
		func(r Record) error { emitted = append(emitted, r); return nil })
	require.NoError(t, err)
	require.Empty(t, emitted, "page 3 is empty in this fixture")
	require.Empty(t, cursor)
	require.Equal(t, "3", capq.get().Get("page"))

	cursor, err = src.Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com", Cursor: "1", MaxPages: 1},
		func(r Record) error { emitted = append(emitted, r); return nil })
	require.NoError(t, err)
	require.Equal(t, "2", cursor, "full last page + MaxPages => continuation cursor")
}

func TestCommonCrawlSourceRequiresEndpoint(t *testing.T) {
	_, err := NewCommonCrawlSource("").Fetch(context.Background(), Env{Client: http.DefaultClient},
		SourceQuery{Domain: "example.com"}, func(Record) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), "collection")
}

func TestCommonCrawlSourceBadLine(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{\"url\":\"http://example.com/a\"}\nnot json at all\n"))
	}))
	t.Cleanup(ts.Close)
	_, err := NewCommonCrawlSource(ts.URL).Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com"}, func(Record) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), "parse index line")
}

func TestCommonCrawlSourceStopsOnEmitError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(
			`{"url":"http://example.com/a","timestamp":"20240101"}` + "\n" +
				`{"url":"http://example.com/b","timestamp":"20240102"}` + "\n"))
	}))
	t.Cleanup(ts.Close)

	// Budget stop mid-page: replay cursor = the CURRENT page number
	// ("0"), never page+1 which would skip the undelivered record b.
	calls := 0
	cursor, err := NewCommonCrawlSource(ts.URL).Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com"},
		func(Record) error {
			calls++
			if calls == 2 {
				return ErrStop
			}
			return nil
		})
	require.True(t, errors.Is(err, ErrStop))
	require.Equal(t, "0", cursor)
}

func TestOTXSourcePagination(t *testing.T) {
	var capq captureQuery
	var paths atomic.Value
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capq.query.Store(r.URL.Query())
		paths.Store(r.URL.Path)
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		switch offset {
		case 0:
			_, _ = w.Write([]byte(`{"has_next":true,"url_list":[
              {"url":"http://example.com/a","date":"2024-01-01T00:00:00","http_status_code":200},
              {"url":"http://example.com/b","date":"2024-01-02"}
            ]}`))
		case 2:
			_, _ = w.Write([]byte(`{"has_next":false,"url_list":[
              {"url":"http://example.com/c","date":"2024-01-03","http_status_code":301}
            ]}`))
		default:
			t.Errorf("unexpected offset %d", offset)
		}
	}))
	t.Cleanup(ts.Close)

	var emitted []Record
	cursor, err := NewOTXSource(ts.URL).Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com", IncludeSubdomains: true},
		func(r Record) error { emitted = append(emitted, r); return nil })
	require.NoError(t, err)
	require.Empty(t, cursor, "has_next=false means exhausted")
	require.Len(t, emitted, 3)
	require.Equal(t, "http://example.com/a", emitted[0].Original)
	require.Equal(t, "2024-01-01T00:00:00", emitted[0].Timestamp)
	require.Equal(t, "200", emitted[0].Status)
	require.Equal(t, "301", emitted[2].Status)
	require.Equal(t, "alienvault-otx", emitted[0].Source)
	require.Equal(t, "/indicators/domain/example.com/url_list", paths.Load())
	require.Equal(t, "2", capq.get().Get("offset"), "offset continues after the first page")
}

func TestOTXSourceExactHostAndCursor(t *testing.T) {
	var paths atomic.Value
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths.Store(r.URL.Path)
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		if offset == 5 {
			_, _ = w.Write([]byte(`{"has_next":true,"url_list":[{"url":"http://example.com/x"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"has_next":true,"url_list":[{"url":"http://example.com/y"},{"url":"http://example.com/z"}]}`))
	}))
	t.Cleanup(ts.Close)

	// Exact host (no subdomains) uses the hostname section; cursor-in
	// seeds the offset; MaxPages=1 stops after one page with a cursor
	// (offset 5 + one entry = cursor 6).
	cursor, err := NewOTXSource(ts.URL).Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com", Cursor: "5", MaxPages: 1},
		func(Record) error { return nil })
	require.NoError(t, err)
	require.Equal(t, "/indicators/hostname/example.com/url_list", paths.Load())
	require.Equal(t, "6", cursor, "cursor = offset + page size")
}

func TestOTXSourceStopsOnEmitError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"has_next":true,"url_list":[{"url":"http://example.com/a"},{"url":"http://example.com/b"}]}`))
	}))
	t.Cleanup(ts.Close)
	// Budget stop mid-page: replay cursor = the CURRENT offset ("0"),
	// never offset+len(list) which would skip the undelivered entry b.
	cursor, err := NewOTXSource(ts.URL).Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com"},
		func(Record) error { return ErrStop })
	require.True(t, errors.Is(err, ErrStop))
	require.Equal(t, "0", cursor)
}

func TestOTXSourceBadResponse(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(ts.Close)
	_, err := NewOTXSource(ts.URL).Fetch(context.Background(), newTestEnv(ts, 0),
		SourceQuery{Domain: "example.com"}, func(Record) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), "429")
}
