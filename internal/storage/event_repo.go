package storage

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// EventRepo persists scan events for progress replay and audit.
type EventRepo struct {
	db *sql.DB
}

func NewEventRepo(db *sql.DB) *EventRepo { return &EventRepo{db: db} }

func (r *EventRepo) AppendEvent(ctx context.Context, ev *model.ScanEvent) (int64, error) {
	var seq int64
	if err := appendEventTx(ctx, r.db, ev, &seq); err != nil {
		return 0, err
	}
	return seq, nil
}

// eventQuerier is satisfied by *sql.DB (autocommit) and *sql.Tx (inside the
// finding-batch transaction).
type eventQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// appendEventTx inserts one scan_event and records the assigned sequence
// number on the event. Batch appends call it in input order: the BIGSERIAL
// primary key keeps seq globally monotonic and insertion-ordered, and
// running inside one transaction makes a batch's whole event group visible
// atomically to the notification cursor.
func appendEventTx(ctx context.Context, q eventQuerier, ev *model.ScanEvent, seq *int64) error {
	err := q.QueryRowContext(ctx, `
INSERT INTO scan_event (scan_id, type, payload, created_at)
VALUES ($1, $2, $3, $4)
RETURNING seq`,
		ev.ScanID, ev.Type, mustJSON(ev.Payload), formatTime(ev.CreatedAt)).Scan(seq)
	if err != nil {
		return err
	}
	ev.Seq = *seq
	return nil
}

// ListEventsByType returns events of one type after sinceSeq (dense paging
// over a sparse feed — asset_discovered, M5.1).
func (r *EventRepo) ListEventsByType(ctx context.Context, scanID string, sinceSeq int64, evType string, limit int) ([]*model.ScanEvent, error) {
	sqlStr := `SELECT seq, scan_id, type, payload, created_at FROM scan_event WHERE scan_id = $1 AND seq > $2 AND type = $3 ORDER BY seq`
	args := []any{scanID, sinceSeq, evType}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $" + itoa(len(args))
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row *sql.Rows) (*model.ScanEvent, error) {
		var ev model.ScanEvent
		var payloadRaw []byte
		var createdRaw []byte
		if err := row.Scan(&ev.Seq, &ev.ScanID, &ev.Type, &payloadRaw, &createdRaw); err != nil {
			return nil, err
		}
		ev.Payload = attrs(payloadRaw)
		ev.CreatedAt = parseTime(createdRaw)
		return &ev, nil
	})
}

// scanEventRow scans one scan_event row.
func scanEventRow(row *sql.Rows) (*model.ScanEvent, error) {
	var ev model.ScanEvent
	var payloadRaw, createdRaw []byte
	if err := row.Scan(&ev.Seq, &ev.ScanID, &ev.Type, &payloadRaw, &createdRaw); err != nil {
		return nil, err
	}
	ev.Payload = attrs(payloadRaw)
	ev.CreatedAt = parseTime(createdRaw)
	return &ev, nil
}

// ListEventsSince returns events across all scans after the global seq cursor
// (the notification worker feed, M11).
func (r *EventRepo) ListEventsSince(ctx context.Context, seq int64, limit int) ([]*model.ScanEvent, error) {
	sqlStr := `SELECT seq, scan_id, type, payload, created_at FROM scan_event WHERE seq > $1 ORDER BY seq`
	args := []any{seq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $" + itoa(len(args))
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanEventRow)
}

// RecentEvents returns the global event feed newest-first. beforeSeq is an
// exclusive backwards cursor; zero starts at the newest row. eventType is an
// optional exact type filter. Payload fields are preserved for the API viewer,
// which is responsible for role-specific redaction.
func (r *EventRepo) RecentEvents(ctx context.Context, beforeSeq int64, limit int, eventType string) ([]*model.ScanEvent, error) {
	return r.listGlobalEvents(ctx, beforeSeq, 0, limit, eventType, true)
}

// LatestEvents returns the global event feed oldest-first after the exclusive
// sinceSeq cursor, allowing incremental polling without replaying old rows.
func (r *EventRepo) LatestEvents(ctx context.Context, sinceSeq int64, limit int, eventType string) ([]*model.ScanEvent, error) {
	return r.listGlobalEvents(ctx, 0, sinceSeq, limit, eventType, false)
}

func (r *EventRepo) listGlobalEvents(ctx context.Context, beforeSeq, sinceSeq int64, limit int, eventType string, newestFirst bool) ([]*model.ScanEvent, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	where := []string{}
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	if beforeSeq > 0 {
		where = append(where, "seq < "+arg(beforeSeq))
	}
	if sinceSeq > 0 {
		where = append(where, "seq > "+arg(sinceSeq))
	}
	if eventType = strings.TrimSpace(eventType); eventType != "" {
		where = append(where, "type = "+arg(eventType))
	}
	sqlStr := `SELECT seq, scan_id, type, payload, created_at FROM scan_event`
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	if newestFirst {
		sqlStr += " ORDER BY seq DESC"
	} else {
		sqlStr += " ORDER BY seq"
	}
	args = append(args, limit)
	sqlStr += " LIMIT $" + itoa(len(args))
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanEventRow)
}

func (r *EventRepo) ListEvents(ctx context.Context, scanID string, sinceSeq int64, limit int) ([]*model.ScanEvent, error) {
	sqlStr := `SELECT seq, scan_id, type, payload, created_at FROM scan_event WHERE scan_id = $1 AND seq > $2 ORDER BY seq`
	args := []any{scanID, sinceSeq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $" + itoa(len(args))
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row *sql.Rows) (*model.ScanEvent, error) {
		var ev model.ScanEvent
		var payloadRaw, createdRaw []byte
		if err := row.Scan(&ev.Seq, &ev.ScanID, &ev.Type, &payloadRaw, &createdRaw); err != nil {
			return nil, err
		}
		ev.Payload = attrs(payloadRaw)
		ev.CreatedAt = parseTime(createdRaw)
		return &ev, nil
	})
}

// ListEventWindow returns one bounded page of a scan's events selected by an
// exclusive seq cursor. With no cursor it reads the newest page (seq DESC,
// limit+1 rows so the caller can detect a previous page). beforeSeq reads older
// rows (seq < beforeSeq, newest-first); afterSeq reads newer rows (seq >
// afterSeq, oldest-first). The two cursors are mutually exclusive; the caller
// validates that and reverses a newest-first page into oldest-first order.
//
// The query uses the scan_event_scan(scan_id, seq) index in both directions.
func (r *EventRepo) ListEventWindow(ctx context.Context, scanID string, beforeSeq, afterSeq int64, limit int) ([]*model.ScanEvent, error) {
	if limit <= 0 {
		limit = 300
	}
	sqlStr := `SELECT seq, scan_id, type, payload, created_at FROM scan_event WHERE scan_id = $1`
	args := []any{scanID}
	switch {
	case beforeSeq > 0:
		args = append(args, beforeSeq)
		sqlStr += " AND seq < $" + itoa(len(args)) + " ORDER BY seq DESC"
	case afterSeq > 0:
		args = append(args, afterSeq)
		sqlStr += " AND seq > $" + itoa(len(args)) + " ORDER BY seq ASC"
	default:
		sqlStr += " ORDER BY seq DESC"
	}
	args = append(args, limit)
	sqlStr += " LIMIT $" + itoa(len(args))
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanEventRow)
}

// HasEventBefore reports whether the scan has any event with seq < boundary.
// The check is scoped to one scan_id: a global seq gap must never be read as
// "this scan has older rows".
func (r *EventRepo) HasEventBefore(ctx context.Context, scanID string, boundary int64) (bool, error) {
	return r.eventExists(ctx, `SELECT EXISTS (SELECT 1 FROM scan_event WHERE scan_id = $1 AND seq < $2)`, scanID, boundary)
}

// HasEventAfter reports whether the scan has any event with seq > boundary,
// scoped to the same scan_id.
func (r *EventRepo) HasEventAfter(ctx context.Context, scanID string, boundary int64) (bool, error) {
	return r.eventExists(ctx, `SELECT EXISTS (SELECT 1 FROM scan_event WHERE scan_id = $1 AND seq > $2)`, scanID, boundary)
}

func (r *EventRepo) eventExists(ctx context.Context, sqlStr, scanID string, boundary int64) (bool, error) {
	var exists bool
	if err := r.db.QueryRowContext(ctx, sqlStr, scanID, boundary).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

// PruneEvents deletes events older than the cutoff (scan_event retention,
// ADR 0007) and returns the number of removed rows.
func (r *EventRepo) PruneEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM scan_event WHERE created_at < $1`, formatTime(before))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, nil
}
