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
	res, err := r.db.ExecContext(ctx, `
INSERT INTO scan_event (scan_id, type, payload, created_at)
VALUES (?, ?, ?, ?)`,
		ev.ScanID, ev.Type, mustJSON(ev.Payload), formatTime(ev.CreatedAt))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListEventsByType returns events of one type after sinceSeq (dense paging
// over a sparse feed — asset_discovered, M5.1).
func (r *EventRepo) ListEventsByType(ctx context.Context, scanID string, sinceSeq int64, evType string, limit int) ([]*model.ScanEvent, error) {
	sqlStr := `SELECT seq, scan_id, type, payload, created_at FROM scan_event WHERE scan_id = ? AND seq > ? AND type = ? ORDER BY seq`
	args := []any{scanID, sinceSeq, evType}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT ?"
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
	sqlStr := `SELECT seq, scan_id, type, payload, created_at FROM scan_event WHERE seq > ? ORDER BY seq`
	args := []any{seq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT ?"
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
	if beforeSeq > 0 {
		where = append(where, "seq < ?")
		args = append(args, beforeSeq)
	}
	if sinceSeq > 0 {
		where = append(where, "seq > ?")
		args = append(args, sinceSeq)
	}
	if eventType = strings.TrimSpace(eventType); eventType != "" {
		where = append(where, "type = ?")
		args = append(args, eventType)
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
	sqlStr += " LIMIT ?"
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanEventRow)
}

func (r *EventRepo) ListEvents(ctx context.Context, scanID string, sinceSeq int64, limit int) ([]*model.ScanEvent, error) {
	sqlStr := `SELECT seq, scan_id, type, payload, created_at FROM scan_event WHERE scan_id = ? AND seq > ? ORDER BY seq`
	args := []any{scanID, sinceSeq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT ?"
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

// PruneEvents deletes events older than the cutoff (scan_event retention,
// ADR 0007) and returns the number of removed rows.
func (r *EventRepo) PruneEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM scan_event WHERE created_at < ?`, formatTime(before))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, nil
}
