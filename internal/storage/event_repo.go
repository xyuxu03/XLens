package storage

import (
	"context"
	"database/sql"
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
