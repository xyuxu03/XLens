package pagewatch

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/cronexpr"
	"github.com/xyuxu/xlens/internal/storage"
)

// Kind is the watch target kind.
type Kind = storage.PageWatchKind

const (
	KindPage = storage.PageWatchKindPage
	KindJS   = storage.PageWatchKindJS
)

// ChangeKind classifies an observation against the previous watch state.
type ChangeKind = storage.ChangeKind

const (
	ChangeStatus    = storage.ChangeKindStatus
	ChangeBody      = storage.ChangeKindBody
	ChangeBoth      = storage.ChangeKindBoth
	ChangeUnchanged = storage.ChangeKindUnchanged
)

const (
	// MinInterval is the smallest allowed polling interval.
	MinInterval = time.Minute
	// MaxInterval is the largest allowed polling interval.
	MaxInterval = 30 * 24 * time.Hour
	// DefaultMaxBodyBytes bounds a single fetched body.
	DefaultMaxBodyBytes = 8 << 20
	// maxURLBytes bounds a normalized watch URL.
	maxURLBytes = 4096
)

var (
	ErrWatchNotFound       = storage.ErrPageWatchNotFound
	ErrWatchExists         = storage.ErrPageWatchExists
	ErrObservationNotFound = storage.ErrPageObservationNotFound
	ErrContentNotFound     = storage.ErrContentNotFound
	ErrContentNotText      = storage.ErrContentNotText
	ErrBodyTooLarge        = errors.New("page body exceeds limit")
	ErrInvalidBodyEncoding = errors.New("page body is not valid UTF-8")
	// ErrInvalidWatch marks request-shape validation failures so the REST
	// layer can map them to 4xx instead of the generic 500.
	ErrInvalidWatch = errors.New("invalid watch")
)

// Watch is the domain view of a page/JS watch (metadata only — raw bodies
// live behind the admin-only content endpoints).
type Watch struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	URL       string `json:"url"`
	Kind      Kind   `json:"kind"`
	Enabled   bool   `json:"enabled"`
	// IntervalSeconds is the polling interval in whole seconds — the public
	// API unit. Zero means the cron schedule governs. (Internally the service
	// works with time.Duration; toWatch does the conversion so the wire
	// never leaks a Go Duration's nanosecond encoding.)
	IntervalSeconds int64      `json:"interval_seconds"`
	Cron            string     `json:"cron,omitempty"`
	LastStatus      int        `json:"last_status,omitempty"`
	LastHash        string     `json:"last_hash,omitempty"`
	LastFetchedAt   *time.Time `json:"last_fetched_at,omitempty"`
	LastChangedAt   *time.Time `json:"last_changed_at,omitempty"`
	// Automation state (0004), surfaced read-only: NextRunAt is nil while
	// the watch is disabled; ActiveScanID is the running claim/scan.
	NextRunAt           *time.Time `json:"next_run_at,omitempty"`
	ActiveScanID        string     `json:"active_scan_id,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	LastAttemptAt       *time.Time `json:"last_attempt_at,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// Observation is one append-only history entry.
type Observation struct {
	ID         int64      `json:"id"`
	WatchID    string     `json:"watch_id"`
	ScanID     string     `json:"scan_id,omitempty"`
	StatusCode int        `json:"status_code"`
	BodyHash   string     `json:"body_hash"`
	Length     int64      `json:"length"`
	Similarity float64    `json:"similarity"`
	ChangeKind ChangeKind `json:"change_kind"`
	FetchedAt  time.Time  `json:"fetched_at"`
}

// ObservationContent joins an observation with its content-addressed body.
type ObservationContent struct {
	Observation Observation `json:"observation"`
	Body        string      `json:"body"`
	ContentType string      `json:"content_type"`
}

// CreateWatchRequest is the validated create input.
type CreateWatchRequest struct {
	ProjectID string
	URL       string
	Kind      Kind
	Enabled   bool
	Interval  time.Duration
	Cron      string
}

// UpdateWatchRequest uses pointers for partial updates.
type UpdateWatchRequest struct {
	URL      *string
	Kind     *Kind
	Enabled  *bool
	Interval *time.Duration
	Cron     *string
}

// FetchResult is an already-fetched response. The service never performs HTTP.
type FetchResult struct {
	StatusCode  int
	Body        []byte
	ContentType string
	FetchedAt   time.Time
	ScanID      string
}

// RecordFetchResult reports what was persisted.
type RecordFetchResult struct {
	// WatchID is the watch the fetch was recorded against — always set on
	// success, also for unchanged heartbeat fetches that produce no
	// observation row.
	WatchID string `json:"watch_id,omitempty"`
	// Observation is the appended history entry; nil when the fetch was
	// unchanged and unchanged heartbeats are not recorded.
	Observation *Observation
	Changed     bool
	ChangeKind  ChangeKind
	Similarity  float64
	Recorded    bool
	StatusCode  int
	BodyHash    string
	Length      int64
	// Conflict marks a fetch that was skipped because another writer
	// advanced the watch between this fetch's decision read and its write
	// (the winner's newer history stands). Always Recorded=false, never an
	// error — a concurrent fetch loses the race and steps aside instead of
	// duplicating observations/page_changed events or overwriting the
	// latest history.
	Conflict bool
}

// DiffResult is the bounded comparison between two observations.
type DiffResult struct {
	FromHash   string
	ToHash     string
	FromLength int64
	ToLength   int64
	Similarity float64
	Changed    bool
	Diff       string
	Truncated  bool
}

type Option func(*Service)

// WithRecordUnchanged records an observation even when status and body are
// unchanged. Default false (heartbeat only).
func WithRecordUnchanged(record bool) Option {
	return func(s *Service) { s.recordUnchanged = record }
}

// WithMaxBodyBytes overrides the per-fetch body cap.
func WithMaxBodyBytes(n int64) Option {
	return func(s *Service) {
		if n > 0 {
			s.maxBodyBytes = n
		}
	}
}

// WithClock overrides the clock (tests).
func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.clock = now
		}
	}
}

// Service implements the pure page-watch domain over a PostgreSQL repository.
type Service struct {
	repo            *storage.PageWatchRepo
	recordUnchanged bool
	maxBodyBytes    int64
	clock           func() time.Time
}

func New(repo *storage.PageWatchRepo, opts ...Option) *Service {
	s := &Service{repo: repo, maxBodyBytes: DefaultMaxBodyBytes, clock: func() time.Time { return time.Now().UTC() }}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Service) now() time.Time { return s.clock().UTC() }

func validateKind(kind Kind) error {
	if kind != KindPage && kind != KindJS {
		return fmt.Errorf("invalid watch kind %q (page|js)", kind)
	}
	return nil
}

func validateSchedule(interval time.Duration, cron string) error {
	cron = strings.TrimSpace(cron)
	if interval > 0 && cron != "" {
		return fmt.Errorf("interval and cron are mutually exclusive")
	}
	if interval == 0 && cron == "" {
		return fmt.Errorf("interval or cron is required")
	}
	if interval > 0 {
		if interval < MinInterval || interval > MaxInterval {
			return fmt.Errorf("interval must be between %s and %s", MinInterval, MaxInterval)
		}
		if interval%time.Second != 0 {
			return fmt.Errorf("interval must be a whole number of seconds")
		}
	}
	if cron != "" {
		if len(cron) > 128 {
			return fmt.Errorf("cron is too long")
		}
		fields := strings.Fields(cron)
		if len(fields) != 5 && len(fields) != 6 {
			return fmt.Errorf("cron must have 5 or 6 fields")
		}
		for _, field := range fields {
			for _, r := range field {
				valid := (r >= '0' && r <= '9') || r == '*' || r == '?' || r == ',' ||
					r == '-' || r == '/' || r == 'L' || r == 'W' || r == '#'
				if !valid {
					return fmt.Errorf("invalid cron field %q", field)
				}
			}
		}
	}
	return nil
}

// NormalizeURL canonicalizes a page watch URL: http/https only, lower-case
// scheme/host, default ports removed, fragment stripped, path cleaned, and
// query sorted. Credentials are rejected so the URL is safe to display.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("url is required")
	}
	if len(raw) > maxURLBytes {
		return "", fmt.Errorf("url exceeds %d bytes", maxURLBytes)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("url scheme must be http or https")
	}
	if u.Host == "" {
		return "", fmt.Errorf("url host is required")
	}
	if u.User != nil {
		return "", fmt.Errorf("url must not contain credentials")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("url host is required")
	}
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
		if port != "" {
			u.Host = net.JoinHostPort(host, port)
		}
	} else if port != "" {
		u.Host = net.JoinHostPort(host, port)
	} else {
		u.Host = host
	}
	u.Path = path.Clean(u.Path)
	if u.Path == "." || u.Path == "" {
		u.Path = "/"
	}
	u.RawPath = ""
	u.Fragment = ""
	u.RawQuery = u.Query().Encode()
	return u.String(), nil
}

// NextScheduledRun computes the next due time of a watch schedule (interval
// or cron) strictly after `from`. Interval watchers run every interval; cron
// watchers through the shared cronexpr engine (the same one the scan
// schedule service uses). Both arms of the schedule go through one explicit
// calculation — there is no implicit "now" fallback.
func NextScheduledRun(interval time.Duration, cron string, from time.Time) (*time.Time, error) {
	if cronExpr := strings.TrimSpace(cron); cronExpr != "" {
		expr, err := cronexpr.Parse(cronExpr)
		if err != nil {
			return nil, fmt.Errorf("cron: %w", err)
		}
		n := expr.Next(from)
		if n.IsZero() {
			return nil, fmt.Errorf("cron: no fire time within 5 years")
		}
		return &n, nil
	}
	if interval > 0 {
		n := from.Add(interval)
		return &n, nil
	}
	return nil, fmt.Errorf("interval or cron is required")
}

func (s *Service) CreateWatch(ctx context.Context, req CreateWatchRequest) (*Watch, error) {
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project_id is required", ErrInvalidWatch)
	}
	normalized, err := NormalizeURL(req.URL)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWatch, err)
	}
	kind := req.Kind
	if kind == "" {
		kind = KindPage
	}
	if err := validateKind(kind); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWatch, err)
	}
	cron := strings.TrimSpace(req.Cron)
	if err := validateSchedule(req.Interval, cron); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWatch, err)
	}
	// validateSchedule checks the cron shape only; a semantically dead
	// expression (hour 99, no fire time within 5 years) must fail creation
	// while the schedule arithmetic is still cheap to run.
	if _, err := NextScheduledRun(req.Interval, cron, time.Time{}); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWatch, err)
	}
	now := s.now()
	w := &storage.PageWatch{
		ID: "pw_" + uuid.NewString(), ProjectID: projectID, URL: normalized,
		Kind: kind, Enabled: req.Enabled, Interval: req.Interval, Cron: cron,
		CreatedAt: now, UpdatedAt: now,
	}
	// Enabled watches start due immediately: the first run establishes the
	// change-detection baseline; the runner then advances next_run_at by
	// the interval/cron schedule.
	if w.Enabled {
		w.NextRunAt = &now
	}
	if err := s.repo.CreatePageWatch(ctx, w); err != nil {
		return nil, mapWatchErr(err)
	}
	return toWatch(w), nil
}

func (s *Service) GetWatch(ctx context.Context, projectID, id string) (*Watch, error) {
	w, err := s.repo.GetPageWatch(ctx, projectID, id)
	if err != nil {
		return nil, mapWatchErr(err)
	}
	return toWatch(w), nil
}

func (s *Service) ListWatches(ctx context.Context, projectID string, limit, offset int) ([]*Watch, error) {
	watches, err := s.repo.ListPageWatches(ctx, projectID, limit, offset)
	if err != nil {
		return nil, err
	}
	out := make([]*Watch, 0, len(watches))
	for _, w := range watches {
		out = append(out, toWatch(w))
	}
	return out, nil
}

func (s *Service) CountWatches(ctx context.Context, projectID string) (int, error) {
	return s.repo.CountPageWatches(ctx, projectID)
}

func (s *Service) UpdateWatch(ctx context.Context, projectID, id string, req UpdateWatchRequest) (*Watch, error) {
	w, err := s.repo.GetPageWatch(ctx, projectID, id)
	if err != nil {
		return nil, mapWatchErr(err)
	}
	if req.URL != nil {
		normalized, err := NormalizeURL(*req.URL)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidWatch, err)
		}
		w.URL = normalized
	}
	if req.Kind != nil {
		if err := validateKind(*req.Kind); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidWatch, err)
		}
		w.Kind = *req.Kind
	}
	if req.Enabled != nil {
		w.Enabled = *req.Enabled
	}
	if req.Interval != nil {
		w.Interval = *req.Interval
	}
	if req.Cron != nil {
		w.Cron = strings.TrimSpace(*req.Cron)
	}
	if err := validateSchedule(w.Interval, w.Cron); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWatch, err)
	}
	// Re-arm the schedule on every edit: an enabled watch runs again at the
	// next slot of its (possibly new) interval/cron; a disabled watch has
	// no next run (the flag toggles re-arm through this same path).
	if w.Enabled {
		next, nerr := NextScheduledRun(w.Interval, w.Cron, s.now())
		if nerr != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidWatch, nerr)
		}
		w.NextRunAt = next
	} else {
		w.NextRunAt = nil
	}
	w.UpdatedAt = s.now()
	if err := s.repo.UpdatePageWatch(ctx, w); err != nil {
		return nil, mapWatchErr(err)
	}
	return toWatch(w), nil
}

func (s *Service) DeleteWatch(ctx context.Context, projectID, id string) error {
	return mapWatchErr(s.repo.DeletePageWatch(ctx, projectID, id))
}

// RecordFetch persists an already-fetched response. The repository transaction
// writes the shared content blob, optional observation and watch heartbeat
// together; this method performs no network I/O.
func (s *Service) RecordFetch(ctx context.Context, projectID, watchID string, res FetchResult) (*RecordFetchResult, error) {
	projectID = strings.TrimSpace(projectID)
	watchID = strings.TrimSpace(watchID)
	if projectID == "" || watchID == "" {
		return nil, fmt.Errorf("project_id and watch_id are required")
	}
	if res.StatusCode < 0 || res.StatusCode > 599 {
		return nil, fmt.Errorf("invalid status_code %d", res.StatusCode)
	}
	if int64(len(res.Body)) > s.maxBodyBytes {
		return nil, fmt.Errorf("%w: %d > %d", ErrBodyTooLarge, len(res.Body), s.maxBodyBytes)
	}
	// The content_blob store is byte-addressed; the pagewatch domain is the
	// UTF-8 text boundary: incoming watch bodies must be valid UTF-8, and
	// stored bodies are converted to string only here, after validation.
	if !utf8.Valid(res.Body) {
		return nil, ErrInvalidBodyEncoding
	}
	fetchedAt := res.FetchedAt.UTC()
	if res.FetchedAt.IsZero() {
		fetchedAt = s.now()
	}
	watch, err := s.repo.GetPageWatch(ctx, projectID, watchID)
	if err != nil {
		return nil, mapWatchErr(err)
	}
	prevHash, prevBodyRaw, _, hasPrev, err := s.repo.GetLatestPageContent(ctx, projectID, watchID)
	if err != nil {
		return nil, err
	}
	prevBody, err := blobText(prevBodyRaw, true)
	if err != nil {
		return nil, err
	}
	hash := HashBody(res.Body)
	bodyChanged := !hasPrev || prevHash != hash
	statusChanged := hasPrev && watch.LastStatus != res.StatusCode
	first := !hasPrev

	changeKind := ChangeUnchanged
	switch {
	case first:
		changeKind = ChangeBoth
	case statusChanged && bodyChanged:
		changeKind = ChangeBoth
	case statusChanged:
		changeKind = ChangeStatus
	case bodyChanged:
		changeKind = ChangeBody
	}
	similarity := 0.0
	if !first {
		similarity = Similarity(prevBody, string(res.Body))
	}
	recordObservation := changeKind != ChangeUnchanged || s.recordUnchanged
	changed := changeKind != ChangeUnchanged
	// One page_changed event per changed fetch, and only once a baseline
	// exists: the establishing fetch of a fresh watch is a baseline, not a
	// change.
	notify := changed && hasPrev && strings.TrimSpace(res.ScanID) != ""
	// The event is written in the same transaction as the
	// observation + watch state, so a retry after any failure re-derives
	// the comparison from the old body — it cannot double-notify. The
	// PrevHash/PrevUpdatedAt snapshot serializes concurrent writers: the
	// repository refuses the write when the watch row moved since these
	// reads, so exactly one of two racing fetches lands.
	obs, err := s.repo.RecordPageFetch(ctx, storage.PageFetchInput{
		ProjectID: projectID, WatchID: watchID, ScanID: strings.TrimSpace(res.ScanID),
		URL:        watch.URL,
		StatusCode: res.StatusCode, BodyHash: hash, Body: res.Body, ContentType: res.ContentType,
		Length: int64(len(res.Body)), Similarity: similarity, ChangeKind: changeKind,
		FetchedAt: fetchedAt, Changed: changed, RecordObservation: recordObservation,
		NotifyChange:  notify,
		PrevHash:      prevHash,
		PrevUpdatedAt: watch.UpdatedAt,
	})
	if err != nil {
		if errors.Is(err, storage.ErrPageFetchConflict) {
			// Another fetch recorded a newer state between the decision
			// reads and this write. Its newer history stands; writing ours
			// would duplicate the observation/page_changed event or roll
			// history backwards. Skip the fetch — a soft, observable skip
			// (Recorded=false), never a job failure and never a retry.
			return &RecordFetchResult{
				WatchID: watchID, StatusCode: res.StatusCode, BodyHash: hash,
				Length: int64(len(res.Body)), Recorded: false, Conflict: true,
			}, nil
		}
		return nil, mapWatchErr(err)
	}
	return &RecordFetchResult{
		WatchID: watchID, Observation: toObservation(obs), Changed: changed,
		ChangeKind: changeKind, Similarity: similarity, Recorded: obs != nil,
		StatusCode: res.StatusCode, BodyHash: hash, Length: int64(len(res.Body)),
	}, nil
}

func (s *Service) ListObservations(ctx context.Context, projectID, watchID string, limit, offset int) ([]*Observation, error) {
	rows, err := s.repo.ListPageObservations(ctx, projectID, watchID, limit, offset)
	if err != nil {
		return nil, err
	}
	out := make([]*Observation, 0, len(rows))
	for _, o := range rows {
		out = append(out, toObservation(o))
	}
	return out, nil
}

func (s *Service) CountObservations(ctx context.Context, projectID, watchID string) (int, error) {
	return s.repo.CountPageObservations(ctx, projectID, watchID)
}

func (s *Service) GetObservation(ctx context.Context, projectID string, id int64) (*Observation, error) {
	o, err := s.repo.GetPageObservation(ctx, projectID, id)
	if err != nil {
		return nil, mapObservationErr(err)
	}
	return toObservation(o), nil
}

func (s *Service) GetObservationContent(ctx context.Context, projectID string, id int64) (*ObservationContent, error) {
	oc, err := s.repo.GetPageObservationContent(ctx, projectID, id)
	if err != nil {
		return nil, mapObservationErr(err)
	}
	body, err := blobText(oc.Body, true)
	if err != nil {
		return nil, err
	}
	return &ObservationContent{Observation: *toObservation(&oc.Observation), Body: body, ContentType: oc.ContentType}, nil
}

// blobText converts stored blob bytes to the pagewatch text domain,
// rejecting non-UTF-8 blobs instead of lossily coercing them. Empty input
// with ok=false (no content yet) is not an error.
func blobText(body []byte, ok bool) (string, error) {
	if !ok {
		return "", nil
	}
	if !utf8.Valid(body) {
		return "", fmt.Errorf("%w", storage.ErrContentNotText)
	}
	return string(body), nil
}

func (s *Service) GetLatestContent(ctx context.Context, projectID, watchID string) (hash, body, contentType string, ok bool, err error) {
	hash, raw, contentType, ok, err := s.repo.GetLatestPageContent(ctx, projectID, watchID)
	if err != nil {
		return "", "", "", false, mapWatchErr(err)
	}
	bodyText, terr := blobText(raw, ok)
	if terr != nil {
		return "", "", "", false, terr
	}
	return hash, bodyText, contentType, ok, nil
}

// Diff returns a bounded comparison between two observations. Large inputs set
// Truncated=true rather than running an unbounded diff.
func (s *Service) Diff(ctx context.Context, projectID, watchID string, fromID, toID int64, maxLines int) (*DiffResult, error) {
	from, err := s.repo.GetPageObservationContent(ctx, projectID, fromID)
	if err != nil {
		return nil, mapObservationErr(err)
	}
	to, err := s.repo.GetPageObservationContent(ctx, projectID, toID)
	if err != nil {
		return nil, mapObservationErr(err)
	}
	if from.Observation.WatchID != watchID || to.Observation.WatchID != watchID {
		return nil, ErrObservationNotFound
	}
	fromText, toText := string(from.Body), string(to.Body)
	diff, truncated := BoundedDiff(fromText, toText, maxLines)
	return &DiffResult{
		FromHash: from.Observation.BodyHash, ToHash: to.Observation.BodyHash,
		FromLength: from.Observation.Length, ToLength: to.Observation.Length,
		Similarity: Similarity(fromText, toText),
		Changed:    from.Observation.BodyHash != to.Observation.BodyHash,
		Diff:       diff, Truncated: truncated,
	}, nil
}

func (s *Service) PruneObservationsBefore(ctx context.Context, before time.Time) (int64, error) {
	return s.repo.PrunePageObservationsBefore(ctx, before)
}

func (s *Service) PruneObservationsKeep(ctx context.Context, projectID, watchID string, keep int) (int64, error) {
	return s.repo.PrunePageObservationsKeep(ctx, projectID, watchID, keep)
}

func (s *Service) PruneContentBlobsBefore(ctx context.Context, before time.Time) (int64, error) {
	return s.repo.PruneContentBlobsBefore(ctx, before)
}

func mapWatchErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, storage.ErrPageWatchNotFound):
		return ErrWatchNotFound
	case errors.Is(err, storage.ErrPageWatchExists):
		return ErrWatchExists
	case errors.Is(err, storage.ErrContentNotFound):
		return ErrContentNotFound
	default:
		return err
	}
}

func mapObservationErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, storage.ErrPageObservationNotFound):
		return ErrObservationNotFound
	case errors.Is(err, storage.ErrContentNotFound):
		return ErrContentNotFound
	case errors.Is(err, storage.ErrPageWatchNotFound):
		return ErrWatchNotFound
	default:
		return err
	}
}

func toWatch(w *storage.PageWatch) *Watch {
	if w == nil {
		return nil
	}
	return &Watch{
		ID: w.ID, ProjectID: w.ProjectID, URL: w.URL, Kind: w.Kind, Enabled: w.Enabled,
		IntervalSeconds: int64(w.Interval / time.Second), Cron: w.Cron,
		LastStatus: w.LastStatus, LastHash: w.LastHash,
		LastFetchedAt: w.LastFetchedAt, LastChangedAt: w.LastChangedAt,
		NextRunAt: w.NextRunAt, ActiveScanID: w.ActiveScanID,
		LastError: w.LastError, LastAttemptAt: w.LastAttemptAt,
		ConsecutiveFailures: w.ConsecutiveFailures,
		CreatedAt:           w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
}

func toObservation(o *storage.PageObservation) *Observation {
	if o == nil {
		return nil
	}
	return &Observation{
		ID: o.ID, WatchID: o.WatchID, ScanID: o.ScanID, StatusCode: o.StatusCode,
		BodyHash: o.BodyHash, Length: o.Length, Similarity: o.Similarity,
		ChangeKind: o.ChangeKind, FetchedAt: o.FetchedAt,
	}
}
