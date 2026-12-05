package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Shared content/triage sentinel errors. Page-watch and sensitive findings
// both use these: content blobs are a shared content-addressed store and
// finding_triage is generic manual state.
var (
	ErrContentNotFound = errors.New("content not found")
	// ErrContentNotText marks a blob that is not valid UTF-8: text surfaces
	// must reject it instead of lossily coercing bytes (PDF/binary evidence
	// stays byte-addressed, read via GetContentBlob).
	ErrContentNotText = errors.New("content blob is not valid UTF-8 text")
	// ErrFindingTriageAssetMismatch marks a triage call whose project does
	// not own the asset: triage rows must never cross projects.
	ErrFindingTriageAssetMismatch = errors.New("finding triage asset belongs to another project")
	ErrFindingTriageAssetMissing  = errors.New("finding triage asset does not exist")
	ErrFindingTriageNotFound      = errors.New("finding triage not found")
	ErrInvalidTriageStatus        = errors.New("invalid finding triage status")
)

// ContentBlob is the shared content-addressed body store. Content holds the
// RAW bytes (page bodies, PDFs, any text/binary the sensitive scan accepts)
// — text consumers must validate UTF-8 at their own boundary.
type ContentBlob struct {
	Hash        string
	Content     []byte
	ContentType string
	Size        int64
	CreatedAt   time.Time
}

// FindingTriage is the generic manual state for secret/vulnerability/takeover
// findings.
type FindingTriage struct {
	ProjectID string
	AssetID   string
	Status    string
	Note      string
	UpdatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ValidTriageStatus reports whether status is one of the supported manual
// triage states.
func ValidTriageStatus(status string) bool {
	switch status {
	case "new", "confirmed", "ignored", "false_positive", "resolved":
		return true
	default:
		return false
	}
}

// FindingRepo persists the shared content-addressed evidence bodies and the
// generic finding triage state. It is deliberately independent of page-watch:
// the page-watch repository reuses it for its own content and observation
// writes, while sensitive/vulnerability findings depend only on this repo.
type FindingRepo struct {
	db *sql.DB
}

func NewFindingRepo(db *sql.DB) *FindingRepo { return &FindingRepo{db: db} }

// execQuerier is satisfied by *sql.DB (autocommit) and *sql.Tx (inside the
// finding-batch transaction).
type execQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// putContentBlob is the content-addressed insert shared by the single-finding
// path, the finding-batch writer and the page-watch fetch writer. Inside a
// batch transaction it guarantees the evidence row is written BEFORE the
// asset that references it (body_hash): any observer sees either both or
// neither.
func putContentBlob(ctx context.Context, q execQuerier, hash, contentType string, body []byte) error {
	if strings.TrimSpace(hash) == "" {
		return errors.New("content blob: empty hash")
	}
	_, err := q.ExecContext(ctx, `
INSERT INTO content_blob (hash, content, content_type, size, created_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (hash) DO NOTHING`,
		hash, body, contentType, len(body), formatTime(time.Now()))
	return err
}

// GetContentBlob returns the shared body for hash.
func (r *FindingRepo) GetContentBlob(ctx context.Context, hash string) (*ContentBlob, error) {
	var b ContentBlob
	var createdRaw []byte
	err := r.db.QueryRowContext(ctx, `
SELECT hash, content, content_type, size, created_at FROM content_blob WHERE hash = $1`, hash).
		Scan(&b.Hash, &b.Content, &b.ContentType, &b.Size, &createdRaw)
	if isNoRows(err) {
		return nil, ErrContentNotFound
	}
	if err != nil {
		return nil, err
	}
	b.CreatedAt = parseTime(createdRaw)
	return &b, nil
}

// PruneContentBlobsBefore deletes orphaned blobs created before the cutoff.
// A blob stays referenced by a watch's last_hash, any page-observation
// body_hash, any asset attrs body_hash, or any general observation attrs
// body_hash (JS document history). Assets deleted later release their
// reference, so the next prune reclaims the blob; historical JS observations
// intentionally keep their referenced bodies.
func (r *FindingRepo) PruneContentBlobsBefore(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
DELETE FROM content_blob cb
WHERE cb.created_at < $1
  AND NOT EXISTS (SELECT 1 FROM page_watch w WHERE w.last_hash = cb.hash)
  AND NOT EXISTS (SELECT 1 FROM page_observation o WHERE o.body_hash = cb.hash)
  AND NOT EXISTS (SELECT 1 FROM asset a WHERE a.attrs->>'body_hash' = cb.hash)
  AND NOT EXISTS (SELECT 1 FROM observation o WHERE o.attrs->>'body_hash' = cb.hash)`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PutContentBlob stores a content-addressed evidence body. Idempotent: an
// existing hash is kept untouched (content-addressed).
func (r *FindingRepo) PutContentBlob(ctx context.Context, hash, contentType string, body []byte) error {
	return putContentBlob(ctx, r.db, hash, contentType, body)
}

// ---------------------------------------------------------------------------
// Generic finding triage
// ---------------------------------------------------------------------------

// lockTriageAsset loads the asset's project_id with a row lock inside the
// caller's transaction. It is the single ownership gate for triage writes:
// an external projectID that does not own the asset (or an unknown asset)
// is rejected here — API-side checks alone cannot stop A-asset/B-project
// cross-links.
func (r *FindingRepo) lockTriageAsset(ctx context.Context, tx *sql.Tx, assetID string) (string, error) {
	var owner string
	err := tx.QueryRowContext(ctx, `
SELECT project_id FROM asset WHERE id = $1 FOR UPDATE`, assetID).Scan(&owner)
	if isNoRows(err) {
		return "", ErrFindingTriageAssetMissing
	}
	if err != nil {
		return "", err
	}
	return owner, nil
}

// checkTriageAsset verifies ownership without writing (read path guard).
func (r *FindingRepo) checkTriageAsset(ctx context.Context, tx *sql.Tx, projectID, assetID string) error {
	owner, err := r.lockTriageAsset(ctx, tx, assetID)
	if err != nil {
		return err
	}
	if owner != projectID {
		return ErrFindingTriageAssetMismatch
	}
	return nil
}

// SetFindingTriage upserts the human status/note. The asset must exist and
// belong to the triage row's project (verified under a row lock inside the
// same transaction); a mismatched project is rejected, never re-keyed.
func (r *FindingRepo) SetFindingTriage(ctx context.Context, t *FindingTriage) error {
	if !ValidTriageStatus(t.Status) {
		return fmt.Errorf("%w: %q", ErrInvalidTriageStatus, t.Status)
	}
	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.checkTriageAsset(ctx, tx, t.ProjectID, t.AssetID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO finding_triage (project_id, asset_id, status, note, updated_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (project_id, asset_id) DO UPDATE SET
    status = excluded.status,
    note = excluded.note,
    updated_by = excluded.updated_by,
    updated_at = excluded.updated_at`,
			t.ProjectID, t.AssetID, t.Status, t.Note, t.UpdatedBy, formatTime(t.CreatedAt), formatTime(t.UpdatedAt))
		return err
	})
}

const findingTriageSelect = `SELECT project_id, asset_id, status, note, updated_by, created_at, updated_at FROM finding_triage`

func scanFindingTriage(row *sql.Rows) (*FindingTriage, error) {
	var t FindingTriage
	var createdRaw, updatedRaw []byte
	if err := row.Scan(&t.ProjectID, &t.AssetID, &t.Status, &t.Note, &t.UpdatedBy, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	t.CreatedAt = parseTime(createdRaw)
	t.UpdatedAt = parseTime(updatedRaw)
	return &t, nil
}

func (r *FindingRepo) GetFindingTriage(ctx context.Context, projectID, assetID string) (*FindingTriage, error) {
	rows, err := r.db.QueryContext(ctx, findingTriageSelect+` WHERE project_id = $1 AND asset_id = $2`, projectID, assetID)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanFindingTriage, ErrFindingTriageNotFound)
}

func (r *FindingRepo) ListFindingTriage(ctx context.Context, projectID, status string, limit, offset int) ([]*FindingTriage, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	q := findingTriageSelect + ` WHERE project_id = $1`
	args := []any{projectID}
	if status != "" {
		args = append(args, status)
		q += ` AND status = $` + itoa(len(args))
	}
	args = append(args, limit, offset)
	q += ` ORDER BY updated_at DESC, asset_id ASC LIMIT $` + itoa(len(args)-1) + ` OFFSET $` + itoa(len(args))
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanFindingTriage)
}

func (r *FindingRepo) CountFindingTriage(ctx context.Context, projectID, status string) (int, error) {
	q := `SELECT COUNT(*) FROM finding_triage WHERE project_id = $1`
	args := []any{projectID}
	if status != "" {
		args = append(args, status)
		q += ` AND status = $` + itoa(len(args))
	}
	var n int
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}
