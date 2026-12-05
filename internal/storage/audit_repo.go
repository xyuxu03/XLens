package storage

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/core/audit"
)

// AuditRepo persists audit log entries (批次 5): security-relevant
// operations written fire-and-forget, read by the system_admin console.
type AuditRepo struct {
	db *sql.DB
}

func NewAuditRepo(db *sql.DB) *AuditRepo { return &AuditRepo{db: db} }

func (r *AuditRepo) RecordAudit(ctx context.Context, e *audit.Entry) error {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = nowUTC()
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO xlens_audit_log (id, created_at, actor, actor_kind, action, object_type, object_id, detail, ip)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		e.ID, formatTime(e.CreatedAt), e.Actor, e.ActorKind, e.Action, e.ObjectType, e.ObjectID, e.Detail, e.IP)
	return err
}

const auditSelect = `
SELECT id, created_at, actor, actor_kind, action, object_type, object_id, detail, ip
FROM xlens_audit_log WHERE 1=1`

func (r *AuditRepo) ListAudit(ctx context.Context, q audit.Query) ([]*audit.Entry, error) {
	where, args := auditWhere(q)
	// The clause is assembled from fixed fragments; user input stays in
	// placeholders (no SQL injection surface).
	// #nosec G202 -- built from constant clauses + bound args only
	sqlStr := auditSelect + where + ` ORDER BY created_at DESC`
	if q.Limit > 0 {
		args = append(args, q.Limit, max(q.Offset, 0))
		sqlStr += ` LIMIT $` + itoa(len(args)-1) + ` OFFSET $` + itoa(len(args))
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*audit.Entry
	for rows.Next() {
		e := &audit.Entry{}
		var created []byte
		if err := rows.Scan(&e.ID, &created, &e.Actor, &e.ActorKind, &e.Action, &e.ObjectType, &e.ObjectID, &e.Detail, &e.IP); err != nil {
			return nil, err
		}
		e.CreatedAt = parseTime(created)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *AuditRepo) CountAudit(ctx context.Context, q audit.Query) (int, error) {
	var n int
	clause, args := auditWhere(q)
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM xlens_audit_log WHERE 1=1`+clause, args...).Scan(&n)
	return n, err
}

func (r *AuditRepo) DeleteAudit(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "$" + itoa(i+1)
		args[i] = id
	}
	// Only the placeholder count varies; every ID remains a bound argument.
	// #nosec G202 -- fixed SQL plus generated placeholders, never raw IDs.
	res, err := r.db.ExecContext(ctx, `DELETE FROM xlens_audit_log WHERE id IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PruneAudit deletes entries older than the cutoff (rides the scan-event
// retention janitor) and returns the removed count.
func (r *AuditRepo) PruneAudit(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM xlens_audit_log WHERE created_at < $1`, formatTime(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func auditWhere(q audit.Query) (string, []any) {
	var (
		clause string
		args   []any
	)
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	if q.Action != "" {
		clause += ` AND action = ` + arg(q.Action)
	}
	if q.Actor != "" {
		clause += ` AND actor = ` + arg(q.Actor)
	}
	if q.ObjectType != "" {
		clause += ` AND object_type = ` + arg(q.ObjectType)
	}
	if q.ObjectID != "" {
		clause += ` AND object_id = ` + arg(q.ObjectID)
	}
	if q.Since != nil {
		clause += ` AND created_at >= ` + arg(*q.Since)
	}
	if q.Until != nil {
		clause += ` AND created_at <= ` + arg(*q.Until)
	}
	return clause, args
}

var _ audit.Store = (*AuditRepo)(nil)
