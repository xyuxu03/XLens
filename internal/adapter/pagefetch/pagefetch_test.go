package pagefetch_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/pagefetch"
)

func newFetcher(t *testing.T, cfg pagefetch.Config) *pagefetch.Fetcher {
	t.Helper()
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 2 * time.Second}
	}
	f, err := pagefetch.New(cfg)
	require.NoError(t, err)
	return f
}

func TestFetchSuccessAndHeaderInjection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "yes", r.Header.Get("X-Test"))
		require.NotEmpty(t, r.Header.Get("User-Agent"))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html><body>hello</body></html>")
	}))
	defer srv.Close()

	f := newFetcher(t, pagefetch.Config{})
	res, err := f.Fetch(context.Background(), pagefetch.Request{
		URL: srv.URL + "/page", Headers: http.Header{"X-Test": []string{"yes"}},
	})
	require.NoError(t, err)
	require.Equal(t, srv.URL+"/page", res.URL)
	require.Equal(t, srv.URL+"/page", res.FinalURL)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "text/html; charset=utf-8", res.ContentType)
	require.False(t, res.Truncated)
	require.False(t, res.FetchedAt.IsZero())
	text, err := res.Text()
	require.NoError(t, err)
	require.Contains(t, text, "hello")
	require.NotContains(t, text, "yes", "injected header must not be echoed into the body")
}

func TestFetchRedirectFinalURL(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusFound)
	})
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "arrived")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := newFetcher(t, pagefetch.Config{}).Fetch(context.Background(), pagefetch.Request{URL: srv.URL + "/start"})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, srv.URL+"/final", res.FinalURL)
	require.Equal(t, "arrived", string(res.Body))
}

func TestFetchNon2xxTextIsReturned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "missing")
	}))
	defer srv.Close()

	res, err := newFetcher(t, pagefetch.Config{}).Fetch(context.Background(), pagefetch.Request{URL: srv.URL})
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, res.StatusCode)
	require.Equal(t, "missing", string(res.Body))
	text, err := res.Text()
	require.NoError(t, err)
	require.Equal(t, "missing", text)
}

func TestFetchContentTypes(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        []byte
		wantText    string
	}{
		{"html", "text/html", []byte("<p>x</p>"), "<p>x</p>"},
		{"js", "application/javascript", []byte("var x = 1;"), "var x = 1;"},
		{"json", "application/json", []byte(`{"x":1}`), `{"x":1}`},
		{"text", "text/plain; charset=utf-8", []byte("hello"), "hello"},
		{"empty", "text/plain", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				_, _ = w.Write(tc.body)
			}))
			defer srv.Close()
			res, err := newFetcher(t, pagefetch.Config{}).Fetch(context.Background(), pagefetch.Request{URL: srv.URL})
			require.NoError(t, err)
			text, err := res.Text()
			require.NoError(t, err)
			require.Equal(t, tc.wantText, text)
		})
	}
}

func TestFetchPDFRequiresOptInAndIsNotText(t *testing.T) {
	body := []byte("%PDF-1.7\nfake")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	_, err := newFetcher(t, pagefetch.Config{}).Fetch(context.Background(), pagefetch.Request{URL: srv.URL})
	require.ErrorIs(t, err, pagefetch.ErrUnsupportedContent)

	res, err := newFetcher(t, pagefetch.Config{AcceptPDF: true}).Fetch(context.Background(), pagefetch.Request{URL: srv.URL})
	require.NoError(t, err)
	require.Equal(t, body, res.Body)
	_, err = res.Text()
	require.ErrorIs(t, err, pagefetch.ErrPDFNotText)
}

func TestFetchBinaryAndMediaRejection(t *testing.T) {
	binary := []byte{0x00, 0x01, 0xff}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(binary)
	}))
	defer srv.Close()

	_, err := newFetcher(t, pagefetch.Config{}).Fetch(context.Background(), pagefetch.Request{URL: srv.URL})
	require.ErrorIs(t, err, pagefetch.ErrUnsupportedContent)

	res, err := newFetcher(t, pagefetch.Config{AcceptBinary: true}).Fetch(context.Background(), pagefetch.Request{URL: srv.URL})
	require.NoError(t, err)
	require.Equal(t, binary, res.Body)
	_, err = res.Text()
	require.ErrorIs(t, err, pagefetch.ErrUnsupportedContent)

	imageSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 'P', 'N', 'G'})
	}))
	defer imageSrv.Close()
	_, err = newFetcher(t, pagefetch.Config{AcceptBinary: true}).Fetch(context.Background(), pagefetch.Request{URL: imageSrv.URL})
	require.ErrorIs(t, err, pagefetch.ErrUnsupportedContent)
}

func TestFetchBodyLimitAndEmptyBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "12345")
	}))
	defer srv.Close()
	_, err := newFetcher(t, pagefetch.Config{MaxBodyBytes: 4}).Fetch(context.Background(), pagefetch.Request{URL: srv.URL})
	require.ErrorIs(t, err, pagefetch.ErrBodyTooLarge)

	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
	}))
	defer empty.Close()
	res, err := newFetcher(t, pagefetch.Config{MaxBodyBytes: 4}).Fetch(context.Background(), pagefetch.Request{URL: empty.URL})
	require.NoError(t, err)
	require.Empty(t, res.Body)
	text, err := res.Text()
	require.NoError(t, err)
	require.Empty(t, text)
}

func TestFetchChunkedAndGzip(t *testing.T) {
	chunked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		f := w.(http.Flusher)
		_, _ = io.WriteString(w, "hello ")
		f.Flush()
		_, _ = io.WriteString(w, "chunked")
	}))
	defer chunked.Close()
	res, err := newFetcher(t, pagefetch.Config{}).Fetch(context.Background(), pagefetch.Request{URL: chunked.URL})
	require.NoError(t, err)
	require.Equal(t, "hello chunked", string(res.Body))

	gz := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = io.WriteString(zw, "compressed body")
		require.NoError(t, zw.Close())
	}))
	defer gz.Close()
	res, err = newFetcher(t, pagefetch.Config{}).Fetch(context.Background(), pagefetch.Request{URL: gz.URL})
	require.NoError(t, err)
	require.Equal(t, "compressed body", string(res.Body))
}

func TestDecodeTextCharsets(t *testing.T) {
	text, err := pagefetch.DecodeText([]byte("caf\xe9"), "text/plain; charset=iso-8859-1")
	require.NoError(t, err)
	require.Equal(t, "café", text)

	_, err = pagefetch.DecodeText([]byte{0xff}, "text/plain")
	require.ErrorIs(t, err, pagefetch.ErrInvalidEncoding)

	_, err = pagefetch.DecodeText([]byte{0xff}, "text/plain; charset=not-a-charset")
	require.ErrorIs(t, err, pagefetch.ErrInvalidEncoding)
}

func TestFetchContextCancellation(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := newFetcher(t, pagefetch.Config{}).Fetch(ctx, pagefetch.Request{URL: srv.URL})
	require.Error(t, err)
	select {
	case <-started:
	default:
		t.Fatal("handler did not start")
	}
}

func TestFetchInvalidInput(t *testing.T) {
	_, err := pagefetch.New(pagefetch.Config{})
	require.ErrorIs(t, err, pagefetch.ErrNilClient)

	f := newFetcher(t, pagefetch.Config{})
	_, err = f.Fetch(context.Background(), pagefetch.Request{URL: ""})
	require.ErrorIs(t, err, pagefetch.ErrInvalidURL)
	_, err = f.Fetch(context.Background(), pagefetch.Request{URL: "ftp://example.com/x"})
	require.ErrorIs(t, err, pagefetch.ErrInvalidURL)
	_, err = f.Fetch(context.Background(), pagefetch.Request{URL: "https://example.com", MaxBodyBytes: -1})
	require.ErrorIs(t, err, pagefetch.ErrInvalidMaxBodyBytes)
}

func TestFetchResponseHeaderAndRawBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Reply", "ok")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()
	res, err := newFetcher(t, pagefetch.Config{}).Fetch(context.Background(), pagefetch.Request{URL: srv.URL})
	require.NoError(t, err)
	require.Equal(t, "ok", res.Header.Get("X-Reply"))
	require.True(t, bytes.Equal([]byte(`{"ok":true}`), res.Body))
	require.False(t, strings.Contains(string(res.Body), srv.URL), "response body stays raw")
}
