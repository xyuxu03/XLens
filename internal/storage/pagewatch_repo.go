package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Page-watch sentinel errors. The pagewatch service aliases these to its
// public domain errors.
var (
	ErrPageWatchNotFound       = errors.New("page watch not found")
	ErrPageWatchExists         = errors.New("page watch already exists")
	ErrPageObservationNotFound = errors.New("page observation not found")
	// ErrPageFetchConflict marks a fetch whose change decision was derived
	// from watch state that another writer has since advanced (a competing
	// page_fetch job, a runner claim/attach/complete, a watch edit). The
	// transaction writes nothing: the winner's newer history stands, and the
	// loser skips instead of duplicating observations/page_changed events or
	// rolling history backwards. Callers treat it as a soft skip, never a
	// failure to retry.
	ErrPageFetchConflict = errors.New("page fetch conflict: watch advanced since the change decision")
)

// PageWatchKind is the fetch target kind.
type PageWatchKind string

const (
	PageWatchKindPage PageWatchKind = "page"
	PageWatchKindJS   PageWatchKind = "js"
)

// ChangeKind classifies one observation against the watch's previous state.
type ChangeKind string

const (
	ChangeKindStatus    ChangeKind = "status"
	ChangeKindBody      ChangeKind = "body"
	ChangeKindBoth      ChangeKind = "both"
	ChangeKindUnchanged ChangeKind = "unchanged"
)

// PageWatchEventChanged is emitted on a page-watch scan_event stream after a
// status/body change. Payload never carries the fetched body.
const PageWatchEventChanged = "page_changed"

// PageWatch is a durable page/JS watch definition.
type PageWatch struct {
	ID            string
	ProjectID     string
	URL           string
	Kind          PageWatchKind
	Enabled       bool
	Interval      time.Duration
	Cron          string
	LastStatus    int
	LastHash      string
	LastFetchedAt *time.Time
	LastChangedAt *time.Time
	// Automation state (0004): NextRunAt is nil when disabled. ActiveScanID
	// is empty, a temporary "claim_<uuid>" token, or the created scan id.
	NextRunAt           *time.Time
	ActiveScanID        string
	LastError           string
	LastAttemptAt       *time.Time
	ConsecutiveFailures int
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// PageObservation is one append-only fetch history row.
type PageObservation struct {
	ID         int64
	WatchID    string
	ScanID     string
	StatusCode int
	BodyHash   string
	Length     int64
	Similarity float64
	ChangeKind ChangeKind
	FetchedAt  time.Time
}

// PageObservationContent joins an observation with its content-addressed
// body. Body is the raw stored bytes; the service layer converts to text at
// its validated UTF-8 boundary.
type PageObservationContent struct {
	Observation PageObservation
	Body        []byte
	ContentType string
}

// PageFetchInput is the already-fetched result handed to the repository. The
// repository never performs HTTP; it only persists and updates the watch.
// Body is the RAW bytes — the caller validated UTF-8 for text watches.
//
// PrevHash/PrevUpdatedAt serialize concurrent writers. They carry the watch
// state the caller derived Similarity/ChangeKind/NotifyChange from (PrevHash
// empty = no stored baseline yet; PrevUpdatedAt zero never matches, so both
// fields are required). RecordPageFetch re-reads the row under FOR UPDATE
// and refuses the write when either field no longer matches — the winner's
// newer history stands and the loser's fetch is skipped by the service.
type PageFetchInput struct {
	ProjectID         string
	WatchID           string
	ScanID            string
	URL               string
	StatusCode        int
	BodyHash          string
	Body              []byte
	ContentType       string
	Length            int64
	Similarity        float64
	ChangeKind        ChangeKind
	FetchedAt         time.Time
	Changed           bool
	RecordObservation bool
	// NotifyChange makes the transaction append the page_changed event when
	// this fetch changed status/body. It is derived from Changed + ScanID,
	// so unchanged fetches and non-scan writes never notify.
	NotifyChange bool
	// PrevHash is the last_hash observed when the change decision was made
	// (empty = the watch had no stored body yet).
	PrevHash string
	// PrevUpdatedAt is the watch row's updated_at observed with PrevHash.
	// It subsumes every other writer (heartbeat, claim/attach/complete,
	// watch edit) that would silently invalidate the decision.
	PrevUpdatedAt time.Time
}

// PageWatchRepo persists page watches and their observation history. It embeds
// FindingRepo for the shared content-addressed body store and generic finding
// triage, so page-watch and sensitive findings reuse the same SQL instead of
// duplicating it. Finding support never depends on page-watch.
type PageWatchRepo struct {
	db *sql.DB
	*FindingRepo
}

func NewPageWatchRepo(db *sql.DB) *PageWatchRepo {
	return &PageWatchRepo{db: db, FindingRepo: NewFindingRepo(db)}
}

const pageWatchSelect = `SELECT id, project_id, url, kind, enabled, interval_seconds, cron,
    last_status, last_hash, last_fetched_at, last_changed_at,
    next_run_at, active_scan_id, last_error, last_attempt_at, consecutive_failures,
    created_at, updated_at FROM page_watch`

func scanPageWatch(row *sql.Rows) (*PageWatch, error) {
	var w PageWatch
	var kind string
	var enabled bool
	var interval int64
	var lastFetched, lastChanged, nextRun, lastAttempt sql.NullString
	var createdRaw, updatedRaw []byte
	if err := row.Scan(&w.ID, &w.ProjectID, &w.URL, &kind, &enabled, &interval, &w.Cron,
		&w.LastStatus, &w.LastHash, &lastFetched, &lastChanged,
		&nextRun, &w.ActiveScanID, &w.LastError, &lastAttempt, &w.ConsecutiveFailures,
		&createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	w.Kind = PageWatchKind(kind)
	w.Enabled = enabled
	w.Interval = time.Duration(interval) * time.Second
	w.LastFetchedAt = scanTimePtr(lastFetched)
	w.LastChangedAt = scanTimePtr(lastChanged)
	w.NextRunAt = scanTimePtr(nextRun)
	w.LastAttemptAt = scanTimePtr(lastAttempt)
	w.CreatedAt = parseTime(createdRaw)
	w.UpdatedAt = parseTime(updatedRaw)
	return &w, nil
}

func (r *PageWatchRepo) CreatePageWatch(ctx context.Context, w *PageWatch) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO page_watch (id, project_id, url, kind, enabled, interval_seconds, cron,
    last_status, last_hash, last_fetched_at, last_changed_at,
    next_run_at, active_scan_id, last_error, last_attempt_at, consecutive_failures,
    created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`,
		w.ID, w.ProjectID, w.URL, string(w.Kind), w.Enabled, int64(w.Interval/time.Second), w.Cron,
		w.LastStatus, w.LastHash, nullableTime(w.LastFetchedAt), nullableTime(w.LastChangedAt),
		nullableTime(w.NextRunAt), w.ActiveScanID, w.LastError, nullableTime(w.LastAttemptAt),
		w.ConsecutiveFailures, formatTime(w.CreatedAt), formatTime(w.UpdatedAt))
	if isUniqueViolation(err) {
		return ErrPageWatchExists
	}
	return err
}

func (r *PageWatchRepo) GetPageWatch(ctx context.Context, projectID, id string) (*PageWatch, error) {
	rows, err := r.db.QueryContext(ctx, pageWatchSelect+` WHERE project_id = $1 AND id = $2`, projectID, id)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanPageWatch, ErrPageWatchNotFound)
}

func (r *PageWatchRepo) GetPageWatchByURL(ctx context.Context, projectID, url string) (*PageWatch, error) {
	rows, err := r.db.QueryContext(ctx, pageWatchSelect+` WHERE project_id = $1 AND url = $2`, projectID, url)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanPageWatch, ErrPageWatchNotFound)
}

func (r *PageWatchRepo) ListPageWatches(ctx context.Context, projectID string, limit, offset int) ([]*PageWatch, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.QueryContext(ctx, pageWatchSelect+`
WHERE project_id = $1 ORDER BY updated_at DESC, id ASC LIMIT $2 OFFSET $3`, projectID, limit, offset)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanPageWatch)
}

func (r *PageWatchRepo) CountPageWatches(ctx context.Context, projectID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM page_watch WHERE project_id = $1`, projectID).Scan(&n)
	return n, err
}

// ListDuePageWatches returns enabled watches whose next_run_at is due and
// that are not running a scan. Consumers must still ClaimPageWatchRun before
// acting: this read is not a lock.
func (r *PageWatchRepo) ListDuePageWatches(ctx context.Context, now time.Time, limit int) ([]*PageWatch, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := r.db.QueryContext(ctx, pageWatchSelect+`
WHERE enabled = TRUE AND active_scan_id = '' AND next_run_at IS NOT NULL AND next_run_at <= $1
ORDER BY next_run_at, id ASC LIMIT $2`, formatTime(now), limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanPageWatch)
}

// ClaimPageWatchRun atomically takes a due watch for one runner pass.
// claimRef is the caller-generated temporary active_scan_id token; the later
// AttachPageWatchScan swaps it for the created scan id.
func (r *PageWatchRepo) ClaimPageWatchRun(ctx context.Context, id, claimRef string, now time.Time) (bool, error) {
	if claimRef == "" {
		return false, fmt.Errorf("claim ref is required")
	}
	var claimed bool
	err := withTx(ctx, r.db, func(tx *sql.Tx) error {
		var (
			enabled bool
			next    sql.NullString
			active  string
		)
		switch err := tx.QueryRowContext(ctx, `
SELECT enabled, next_run_at, active_scan_id FROM page_watch WHERE id = $1 FOR UPDATE`,
			id).Scan(&enabled, &next, &active); {
		case isNoRows(err):
			return ErrPageWatchNotFound
		case err != nil:
			return err
		}
		if !enabled || active != "" || !next.Valid || next.String == "" {
			return nil // no longer due, disabled, or already claimed elsewhere
		}
		if parseTime([]byte(next.String)).After(now) {
			return nil
		}
		res, err := tx.ExecContext(ctx, `
UPDATE page_watch SET active_scan_id = $1, last_attempt_at = $2, updated_at = $3 WHERE id = $4`,
			claimRef, formatTime(now), formatTime(now), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			claimed = true
		}
		return nil
	})
	return claimed, err
}

// AttachPageWatchScan swaps a successful claim token for the real scan id.
func (r *PageWatchRepo) AttachPageWatchScan(ctx context.Context, id, claimRef, scanID string, now time.Time) (bool, error) {
	if scanID == "" {
		return false, fmt.Errorf("scan id is required")
	}
	res, err := r.db.ExecContext(ctx, `
UPDATE page_watch SET active_scan_id = $1, updated_at = $2 WHERE id = $3 AND active_scan_id = $4`,
		scanID, formatTime(now), id, claimRef)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ListActivePageWatches returns every run still attached to a claim/scan,
// newest update first (bounded single read; see ListActivePageWatchesAfter
// for the full-coverage pagination the runner settles with).
// The runner uses it both on startup (recovery) and each tick (settlement).
func (r *PageWatchRepo) ListActivePageWatches(ctx context.Context, limit int) ([]*PageWatch, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := r.db.QueryContext(ctx, pageWatchSelect+`
WHERE active_scan_id <> '' ORDER BY updated_at DESC, id ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanPageWatch)
}

// ListActivePageWatchesAfter returns one keyset page of runs still attached
// to a claim/scan, ordered by ascending watch id after afterID ("" starts
// the pass). The runner pages to exhaustion with this cursor: a fixed
// newest-first window would let long-running watches (whose updated_at stops
// moving) rotate out of the page and never settle — their claim would wedge
// forever even after their scan finished.
func (r *PageWatchRepo) ListActivePageWatchesAfter(ctx context.Context, afterID string, limit int) ([]*PageWatch, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := r.db.QueryContext(ctx, pageWatchSelect+`
WHERE active_scan_id <> '' AND id > $1
ORDER BY id ASC LIMIT $2`, afterID, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanPageWatch)
}

// GetPageWatchByActiveScan returns the watch currently bound to scanID.
func (r *PageWatchRepo) GetPageWatchByActiveScan(ctx context.Context, scanID string) (*PageWatch, error) {
	rows, err := r.db.QueryContext(ctx, pageWatchSelect+` WHERE active_scan_id = $1`, scanID)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanPageWatch, ErrPageWatchNotFound)
}

// CompletePageWatchRun releases a claim/scan and schedules the next run.
// A successful run resets the failure streak; a failed run increments it so
// callers can size the failure backoff.
func (r *PageWatchRepo) CompletePageWatchRun(ctx context.Context, id, activeRef string, errMsg string, nextRun *time.Time, now time.Time) (bool, error) {
	success := strings.TrimSpace(errMsg) == ""
	res, err := r.db.ExecContext(ctx, `
UPDATE page_watch SET
    active_scan_id = '',
    last_error = $1,
    consecutive_failures = CASE WHEN $2 THEN 0 ELSE consecutive_failures + 1 END,
    next_run_at = $3,
    updated_at = $4
WHERE id = $5 AND active_scan_id = $6`,
		errMsg, success, nullableTime(nextRun), formatTime(now), id, activeRef)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (r *PageWatchRepo) UpdatePageWatch(ctx context.Context, w *PageWatch) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE page_watch SET url = $1, kind = $2, enabled = $3, interval_seconds = $4, cron = $5,
    next_run_at = $6, updated_at = $7
WHERE project_id = $8 AND id = $9`,
		w.URL, string(w.Kind), w.Enabled, int64(w.Interval/time.Second), w.Cron,
		nullableTime(w.NextRunAt), formatTime(w.UpdatedAt), w.ProjectID, w.ID)
	if isUniqueViolation(err) {
		return ErrPageWatchExists
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPageWatchNotFound
	}
	return nil
}

func (r *PageWatchRepo) DeletePageWatch(ctx context.Context, projectID, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM page_watch WHERE project_id = $1 AND id = $2`, projectID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPageWatchNotFound
	}
	return nil
}

// RecordPageFetch atomically writes the content blob (deduplicated by hash),
// optionally appends an observation, and updates the watch heartbeat/state.
// Any failure rolls the whole fetch back, so watch state never advances
// without its observation.
//
// Concurrency: the transaction locks the watch row and requires the caller's
// PrevHash/PrevUpdatedAt to still match. A mismatch (another fetch recorded,
// a heartbeat, a claim/attach/complete or a watch edit landed in between)
// aborts with ErrPageFetchConflict before anything is written — the winner's
// newer history stands instead of being duplicated or overwritten.
func (r *PageWatchRepo) RecordPageFetch(ctx context.Context, in PageFetchInput) (*PageObservation, error) {
	var obs *PageObservation
	err := withTx(ctx, r.db, func(tx *sql.Tx) error {
		var lastHash string
		var updatedAt time.Time
		if err := tx.QueryRowContext(ctx, `
SELECT last_hash, updated_at FROM page_watch WHERE project_id = $1 AND id = $2 FOR UPDATE`,
			in.ProjectID, in.WatchID).Scan(&lastHash, &updatedAt); err != nil {
			if isNoRows(err) {
				return ErrPageWatchNotFound
			}
			return err
		}
		if lastHash != in.PrevHash || !updatedAt.Equal(in.PrevUpdatedAt) {
			return ErrPageFetchConflict
		}
		// updated_at doubles as the row version the next fetch's
		// PrevUpdatedAt gate compares against: stamp it with the transaction
		// time (strictly increasing across writes), never with in.FetchedAt —
		// two fetches carrying the same timestamp must still advance the
		// version or the gate could admit both.
		stamp := formatTime(time.Now())

		if in.RecordObservation {
			if err := putContentBlob(ctx, tx, in.BodyHash, in.ContentType, in.Body); err != nil {
				return err
			}
			var id int64
			if err := tx.QueryRowContext(ctx, `
INSERT INTO page_observation (watch_id, scan_id, status_code, body_hash, length, similarity, change_kind, fetched_at)
VALUES ($1, NULLIF($2, ''), $3, $4, $5, $6, $7, $8)
RETURNING id`,
				in.WatchID, in.ScanID, in.StatusCode, in.BodyHash, in.Length, in.Similarity, string(in.ChangeKind), formatTime(in.FetchedAt)).Scan(&id); err != nil {
				return err
			}
			obs = &PageObservation{
				ID: id, WatchID: in.WatchID, ScanID: in.ScanID, StatusCode: in.StatusCode,
				BodyHash: in.BodyHash, Length: in.Length, Similarity: in.Similarity,
				ChangeKind: in.ChangeKind, FetchedAt: in.FetchedAt,
			}
			if _, err := tx.ExecContext(ctx, `
UPDATE page_watch SET last_status = $1, last_hash = $2, last_fetched_at = $3,
    last_changed_at = CASE WHEN $4 THEN $5 ELSE last_changed_at END, updated_at = $6
WHERE project_id = $7 AND id = $8`,
				in.StatusCode, in.BodyHash, formatTime(in.FetchedAt),
				in.Changed, formatTime(in.FetchedAt), stamp, in.ProjectID, in.WatchID); err != nil {
				return err
			}
			// One page_changed event per changed fetch, in the same transaction
			// as the observation and watch state. A retry after any failure
			// starts from the previous body, so it cannot duplicate an event.
			if in.NotifyChange && in.Changed && strings.TrimSpace(in.ScanID) != "" {
				payload := map[string]any{
					"watch_id":    in.WatchID,
					"url":         in.URL,
					"status_code": in.StatusCode,
					"similarity":  in.Similarity,
					"change_kind": string(in.ChangeKind),
					"body_hash":   in.BodyHash,
				}
				if _, err := tx.ExecContext(ctx, `
INSERT INTO scan_event (scan_id, type, payload, created_at)
VALUES ($1, $2, $3, $4)`,
					in.ScanID, PageWatchEventChanged, mustJSON(payload), formatTime(in.FetchedAt)); err != nil {
					return err
				}
			}
			return nil
		}

		// Unchanged heartbeat-only path: keep last_hash/last_changed_at.
		res, err := tx.ExecContext(ctx, `
UPDATE page_watch SET last_status = $1, last_fetched_at = $2, updated_at = $3
WHERE project_id = $4 AND id = $5`,
			in.StatusCode, formatTime(in.FetchedAt), stamp, in.ProjectID, in.WatchID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrPageWatchNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return obs, nil
}

const pageObservationSelect = `SELECT o.id, o.watch_id, COALESCE(o.scan_id, ''), o.status_code, o.body_hash,
    o.length, o.similarity, o.change_kind, o.fetched_at FROM page_observation o`

func scanPageObservation(row *sql.Rows) (*PageObservation, error) {
	var o PageObservation
	var changeKind string
	var fetchedRaw []byte
	if err := row.Scan(&o.ID, &o.WatchID, &o.ScanID, &o.StatusCode, &o.BodyHash,
		&o.Length, &o.Similarity, &changeKind, &fetchedRaw); err != nil {
		return nil, err
	}
	o.ChangeKind = ChangeKind(changeKind)
	o.FetchedAt = parseTime(fetchedRaw)
	return &o, nil
}

func (r *PageWatchRepo) ListPageObservations(ctx context.Context, projectID, watchID string, limit, offset int) ([]*PageObservation, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.QueryContext(ctx, pageObservationSelect+`
JOIN page_watch w ON w.id = o.watch_id
WHERE w.project_id = $1 AND o.watch_id = $2
ORDER BY o.fetched_at DESC, o.id DESC LIMIT $3 OFFSET $4`, projectID, watchID, limit, offset)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanPageObservation)
}

func (r *PageWatchRepo) CountPageObservations(ctx context.Context, projectID, watchID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM page_observation o JOIN page_watch w ON w.id = o.watch_id
WHERE w.project_id = $1 AND o.watch_id = $2`, projectID, watchID).Scan(&n)
	return n, err
}

func (r *PageWatchRepo) GetPageObservation(ctx context.Context, projectID string, observationID int64) (*PageObservation, error) {
	rows, err := r.db.QueryContext(ctx, pageObservationSelect+`
JOIN page_watch w ON w.id = o.watch_id
WHERE w.project_id = $1 AND o.id = $2`, projectID, observationID)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanPageObservation, ErrPageObservationNotFound)
}

func (r *PageWatchRepo) GetPageObservationContent(ctx context.Context, projectID string, observationID int64) (*PageObservationContent, error) {
	obs, err := r.GetPageObservation(ctx, projectID, observationID)
	if err != nil {
		return nil, err
	}
	blob, err := r.GetContentBlob(ctx, obs.BodyHash)
	if err != nil {
		return nil, err
	}
	return &PageObservationContent{Observation: *obs, Body: blob.Content, ContentType: blob.ContentType}, nil
}

// GetLatestPageContent returns the watch's current body (RAW bytes — text
// consumers validate UTF-8 at their own boundary), if it has one.
func (r *PageWatchRepo) GetLatestPageContent(ctx context.Context, projectID, watchID string) (hash string, body []byte, contentType string, ok bool, err error) {
	err = r.db.QueryRowContext(ctx, `
SELECT last_hash FROM page_watch WHERE project_id = $1 AND id = $2`, projectID, watchID).Scan(&hash)
	if isNoRows(err) {
		return "", nil, "", false, ErrPageWatchNotFound
	}
	if err != nil {
		return "", nil, "", false, err
	}
	if hash == "" {
		return "", nil, "", false, nil
	}
	blob, err := r.GetContentBlob(ctx, hash)
	if err != nil {
		return "", nil, "", false, err
	}
	return blob.Hash, blob.Content, blob.ContentType, true, nil
}

// PrunePageObservationsBefore deletes old observation history globally.
func (r *PageWatchRepo) PrunePageObservationsBefore(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM page_observation WHERE fetched_at < $1`, formatTime(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PrunePageObservationsKeep keeps the newest keep rows for one watch. keep=0
// deletes all history for that watch; keep<0 is rejected.
func (r *PageWatchRepo) PrunePageObservationsKeep(ctx context.Context, projectID, watchID string, keep int) (int64, error) {
	if keep < 0 {
		return 0, fmt.Errorf("keep must be >= 0")
	}
	var exists bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM page_watch WHERE project_id = $1 AND id = $2)`,
		projectID, watchID).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, ErrPageWatchNotFound
	}
	if keep == 0 {
		res, err := r.db.ExecContext(ctx, `DELETE FROM page_observation WHERE watch_id = $1`, watchID)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	}
	res, err := r.db.ExecContext(ctx, `
DELETE FROM page_observation
WHERE watch_id = $1 AND id NOT IN (
    SELECT id FROM page_observation WHERE watch_id = $2
    ORDER BY fetched_at DESC, id DESC LIMIT $3
)`, watchID, watchID, keep)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PrunePageObservationsRetention applies the retention window in one
// statement: observations fetched before `before` are deleted unless they
// are among the newest keepPerWatch rows of their watch — a quiet watch
// never loses its baseline just because time passed. keepPerWatch < 0 is an
// error; 0 keeps only what the time window keeps. Referenced content blobs
// are untouched here (PruneContentBlobsBefore handles bodies separately and
// re-checks every live reference: watch/page-observation references, asset
// attrs body_hash, and general observation attrs body_hash for JS history).
func (r *PageWatchRepo) PrunePageObservationsRetention(ctx context.Context, before time.Time, keepPerWatch int) (int64, error) {
	if keepPerWatch < 0 {
		return 0, fmt.Errorf("keep must be >= 0")
	}
	res, err := r.db.ExecContext(ctx, `
DELETE FROM page_observation o
WHERE o.fetched_at < $1
  AND o.id NOT IN (
      SELECT k.id FROM page_observation k
      WHERE k.watch_id = o.watch_id
      ORDER BY k.fetched_at DESC, k.id DESC
      LIMIT $2
  )`, formatTime(before), keepPerWatch)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
