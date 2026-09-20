package storage

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// EventRepo persists scan events for progress replay and audit.
type EventRepo struct {
	db *pgxpool.Pool
}

func NewEventRepo(db *pgxpool.Pool) *EventRepo { return &EventRepo{db: db} }

func (r *EventRepo) AppendEvent(ctx context.Context, ev *model.ScanEvent) (int64, error) {
	var seq int64
	err := r.db.QueryRow(ctx, `
INSERT INTO scan_event (scan_id, type, payload, created_at)
VALUES ($1, $2, $3, $4) RETURNING seq`,
		ev.ScanID, ev.Type, mustJSON(ev.Payload), ev.CreatedAt).Scan(&seq)
	return seq, err
}

func (r *EventRepo) ListEvents(ctx context.Context, scanID string, sinceSeq int64, limit int) ([]*model.ScanEvent, error) {
	sqlStr := `SELECT seq, scan_id, type, payload, created_at FROM scan_event WHERE scan_id = $1 AND seq > $2 ORDER BY seq`
	args := []any{scanID, sinceSeq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $3"
	}
	rows, err := r.db.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*model.ScanEvent, error) {
		var ev model.ScanEvent
		var payloadRaw []byte
		if err := row.Scan(&ev.Seq, &ev.ScanID, &ev.Type, &payloadRaw, &ev.CreatedAt); err != nil {
			return nil, err
		}
		ev.Payload = attrs(payloadRaw)
		return &ev, nil
	})
}
