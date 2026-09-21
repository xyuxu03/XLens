package storage

import (
	"context"
	"database/sql"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ObservationRepo stores the append-only observation timeline. Attrs merge
// right-wins-per-key (same semantics as the PG-era `attrs || excluded.attrs`)
// via a Go-side merge inside BEGIN IMMEDIATE.
type ObservationRepo struct {
	db *sql.DB
}

func NewObservationRepo(db *sql.DB) *ObservationRepo { return &ObservationRepo{db: db} }

func (r *ObservationRepo) RecordObservation(ctx context.Context, o *model.Observation) error {
	return immediateTx(ctx, r.db, func(conn *sql.Conn) error {
		var attrsRaw []byte
		err := conn.QueryRowContext(ctx, `
SELECT attrs FROM observation
WHERE scan_id = ? AND stage_id = ? AND subject_type = ? AND subject_value = ? AND state = ?`,
			o.ScanID, o.StageID, string(o.SubjectType), o.SubjectValue, o.State).Scan(&attrsRaw)
		switch {
		case isNoRows(err):
			_, err := conn.ExecContext(ctx, `
INSERT INTO observation (id, scan_id, stage_id, capability, subject_type, subject_value, state, attrs, observed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				o.ID, o.ScanID, o.StageID, o.Capability, string(o.SubjectType), o.SubjectValue, o.State,
				mustJSON(o.Attrs), formatTime(o.ObservedAt))
			return err
		case err != nil:
			return err
		}
		_, err = conn.ExecContext(ctx, `
UPDATE observation SET attrs = ?, observed_at = ?, capability = ?
WHERE scan_id = ? AND stage_id = ? AND subject_type = ? AND subject_value = ? AND state = ?`,
			mustJSON(mergeAttrs(attrs(attrsRaw), o.Attrs)), formatTime(o.ObservedAt), o.Capability,
			o.ScanID, o.StageID, string(o.SubjectType), o.SubjectValue, o.State)
		return err
	})
}

const observationSelect = `SELECT id, scan_id, stage_id, capability, subject_type, subject_value, state, attrs, observed_at FROM observation`

func scanObservation(row *sql.Rows) (*model.Observation, error) {
	var o model.Observation
	var subjectType string
	var attrsRaw, observedRaw []byte
	if err := row.Scan(&o.ID, &o.ScanID, &o.StageID, &o.Capability, &subjectType, &o.SubjectValue,
		&o.State, &attrsRaw, &observedRaw); err != nil {
		return nil, err
	}
	o.SubjectType = asset.Type(subjectType)
	o.Attrs = attrs(attrsRaw)
	o.ObservedAt = parseTime(observedRaw)
	return &o, nil
}

func (r *ObservationRepo) ListObservations(ctx context.Context, q model.ObservationQuery) ([]*model.Observation, error) {
	var where []string
	var args []any
	add := func(clause string, vals ...any) {
		args = append(args, vals...)
		where = append(where, clause)
	}
	if q.ScanID != "" {
		add("scan_id = ?", q.ScanID)
	}
	if q.StageID != "" {
		add("stage_id = ?", q.StageID)
	}
	if q.Capability != "" {
		add("capability = ?", q.Capability)
	}
	if q.SubjectType != "" {
		add("subject_type = ?", q.SubjectType)
	}
	if q.SubjectValue != "" {
		add("subject_value = ?", q.SubjectValue)
	}
	if !q.Since.IsZero() {
		add("observed_at >= ?", formatTime(q.Since))
	}
	sqlStr := observationSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	// RFC3339Nano (UTC-normalized) sorts lexicographically chronological.
	sqlStr += " ORDER BY observed_at DESC"
	if q.Limit > 0 {
		args = append(args, q.Limit)
		sqlStr += " LIMIT ?"
	}
	if q.Offset > 0 {
		args = append(args, q.Offset)
		sqlStr += " OFFSET ?"
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanObservation)
}

// CountObservationsByType returns the distinct subject count per asset type
// for a scan (used by the scan summary endpoint).
func (r *ObservationRepo) CountObservationsByType(ctx context.Context, scanID string) (map[asset.Type]int, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT subject_type, COUNT(DISTINCT subject_value) FROM observation WHERE scan_id = ? GROUP BY subject_type`, scanID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[asset.Type]int{}
	for rows.Next() {
		var typ string
		var n int64
		if err := rows.Scan(&typ, &n); err != nil {
			return nil, err
		}
		out[asset.Type(typ)] = int(n)
	}
	return out, rows.Err()
}
