package storage

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ObservationRepo stores the append-only observation timeline.
type ObservationRepo struct {
	db *pgxpool.Pool
}

func NewObservationRepo(db *pgxpool.Pool) *ObservationRepo { return &ObservationRepo{db: db} }

func (r *ObservationRepo) RecordObservation(ctx context.Context, o *model.Observation) error {
	_, err := r.db.Exec(ctx, `
INSERT INTO observation (id, scan_id, stage_id, capability, subject_type, subject_value, state, attrs, observed_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (scan_id, stage_id, subject_type, subject_value, state) DO UPDATE SET
    attrs = observation.attrs || EXCLUDED.attrs,
    observed_at = EXCLUDED.observed_at,
    capability = EXCLUDED.capability`,
		o.ID, o.ScanID, o.StageID, o.Capability, string(o.SubjectType), o.SubjectValue, o.State,
		mustJSON(o.Attrs), o.ObservedAt)
	return err
}

const observationSelect = `SELECT id, scan_id, stage_id, capability, subject_type, subject_value, state, attrs, observed_at FROM observation`

func scanObservation(row pgx.CollectableRow) (*model.Observation, error) {
	var o model.Observation
	var subjectType string
	var attrsRaw []byte
	if err := row.Scan(&o.ID, &o.ScanID, &o.StageID, &o.Capability, &subjectType, &o.SubjectValue,
		&o.State, &attrsRaw, &o.ObservedAt); err != nil {
		return nil, err
	}
	o.SubjectType = asset.Type(subjectType)
	o.Attrs = attrs(attrsRaw)
	return &o, nil
}

func (r *ObservationRepo) ListObservations(ctx context.Context, q model.ObservationQuery) ([]*model.Observation, error) {
	var where []string
	var args []any
	add := func(clause string, vals ...any) {
		args = append(args, vals...)
		where = append(where, fmt.Sprintf(clause, placeholders(len(args)-len(vals)+1, len(vals))...))
	}
	if q.ScanID != "" {
		add("scan_id = %s", q.ScanID)
	}
	if q.StageID != "" {
		add("stage_id = %s", q.StageID)
	}
	if q.Capability != "" {
		add("capability = %s", q.Capability)
	}
	if q.SubjectType != "" {
		add("subject_type = %s", q.SubjectType)
	}
	if q.SubjectValue != "" {
		add("subject_value = %s", q.SubjectValue)
	}
	if !q.Since.IsZero() {
		add("observed_at >= %s", q.Since)
	}
	sqlStr := observationSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY observed_at DESC"
	if q.Limit > 0 {
		args = append(args, q.Limit)
		sqlStr += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	if q.Offset > 0 {
		args = append(args, q.Offset)
		sqlStr += fmt.Sprintf(" OFFSET $%d", len(args))
	}
	rows, err := r.db.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanObservation)
}

func (r *ObservationRepo) CountObservationsByType(ctx context.Context, scanID string) (map[asset.Type]int, error) {
	rows, err := r.db.Query(ctx, `
SELECT subject_type, COUNT(DISTINCT subject_value) FROM observation WHERE scan_id = $1 GROUP BY subject_type`,
		scanID)
	if err != nil {
		return nil, err
	}
	type typeCount struct {
		typ   string
		count int64
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (typeCount, error) {
		var tc typeCount
		if err := row.Scan(&tc.typ, &tc.count); err != nil {
			return tc, err
		}
		return tc, nil
	})
	if err != nil {
		return nil, err
	}
	out := make(map[asset.Type]int, len(items))
	for _, it := range items {
		out[asset.Type(it.typ)] = int(it.count)
	}
	return out, nil
}
