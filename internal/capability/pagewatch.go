package capability

import (
	"context"
	"errors"
	"time"
)

// ErrPageWatchNone marks a page_fetch whose URL has no watch in the scan's
// project. The page_watch pipeline is runner-internal and its targets are
// watch URLs, but the pipeline is also a legal manual template — when a
// manual scan hits a URL nobody watches, the executor still writes the plain
// URL observation and surfaces a warning instead of failing the job.
var ErrPageWatchNone = errors.New("no page watch for url in project")

// PageWatchFetch is one already-fetched page-watch candidate handed to the
// recorder. Only the resulting body/status metadata persists: bodies go to
// the shared content blob keyed by hash, never to attrs or events.
type PageWatchFetch struct {
	// ScanID owns the fetch (scan metadata, history rows and the
	// page_changed event all reference the scan).
	ScanID string
	// URL is the requested (watch) URL — the value a watch is looked up by.
	URL string
	// AssetURL is the final URL after guarded redirects; when no redirect
	// occurred it equals URL. The URL asset observation is written here.
	AssetURL string
	// StatusCode/ContentType/Body describe the fetched response; Body is RAW
	// (text pages only — the pagefetch adapter rejects binary bodies).
	StatusCode  int
	ContentType string
	Body        []byte
	FetchedAt   time.Time
}

// PageWatchRecord is what the watch layer did with one fetched body.
type PageWatchRecord struct {
	WatchID    string
	Changed    bool
	ChangeKind string
	Similarity float64
	BodyHash   string
	Length     int64
	StatusCode int
	Recorded   bool
}

// PageWatchResult is one reduced page_fetch observation: the fetched URL
// asset value plus the watch provenance the reducer persists as attrs. It
// never carries the raw body — the blob store is hash-addressed from
// BodyHash.
type PageWatchResult struct {
	URL         string
	WatchedURL  string
	WatchID     string
	StatusCode  int
	ContentType string
	BodyHash    string
	Length      int64
	Similarity  float64
	ChangeKind  string
	Changed     bool
	Recorded    bool
}

// PageWatchRecorder persists one fetched page into the watch history and
// returns the change classification. The implementation resolves the watch
// by project+URL; a missing watch surfaces as ErrPageWatchNone. Other errors
// are real failures — the caller must surface them, never record a fake
// unchanged result.
type PageWatchRecorder interface {
	RecordPageWatchFetch(ctx context.Context, f PageWatchFetch) (PageWatchRecord, error)
}

// PageWatchFetchQuery bounds one page_fetch job.
type PageWatchFetchQuery struct {
	// MaxBodyBytes caps the fetched body; 0 uses the adapter default (8 MiB,
	// the same bound the pagewatch service enforces on record).
	MaxBodyBytes int64
}
