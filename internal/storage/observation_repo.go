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
// via a Go-side merge inside a transaction.
type ObservationRepo struct {
	db *sql.DB
}

func NewObservationRepo(db *sql.DB) *ObservationRepo { return &ObservationRepo{db: db} }

func (r *ObservationRepo) RecordObservation(ctx context.Context, o *model.Observation) error {
	return withTx(ctx, r.db, func(conn *sql.Tx) error {
		return recordObservationTx(ctx, conn, o)
	})
}

// recordObservationTx is the transaction-scoped read-merge-write shared by
// the single-finding path and the finding-batch writer. The existing unique
// key (scan, stage, subject, state) already supports content-addressed JS
// document versions: the reducer/merger set state to js_body:<hash>, so an
// unchanged body merges into one logical observation while a changed body
// creates a second, historical row.
func recordObservationTx(ctx context.Context, conn *sql.Tx, o *model.Observation) error {
	var attrsRaw []byte
	err := conn.QueryRowContext(ctx, `
SELECT attrs FROM observation
WHERE scan_id = $1 AND stage_id = $2 AND subject_type = $3 AND subject_value = $4 AND state = $5`,
		o.ScanID, o.StageID, string(o.SubjectType), o.SubjectValue, o.State).Scan(&attrsRaw)
	switch {
	case isNoRows(err):
		_, err := conn.ExecContext(ctx, `
INSERT INTO observation (id, scan_id, stage_id, capability, subject_type, subject_value, state, attrs, observed_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			o.ID, o.ScanID, o.StageID, o.Capability, string(o.SubjectType), o.SubjectValue, o.State,
			mustJSON(o.Attrs), formatTime(o.ObservedAt))
		return err
	case err != nil:
		return err
	}
	_, err = conn.ExecContext(ctx, `
UPDATE observation SET attrs = $1, observed_at = $2, capability = $3
WHERE scan_id = $4 AND stage_id = $5 AND subject_type = $6 AND subject_value = $7 AND state = $8`,
		mustJSON(mergeAttrs(attrs(attrsRaw), o.Attrs)), formatTime(o.ObservedAt), o.Capability,
		o.ScanID, o.StageID, string(o.SubjectType), o.SubjectValue, o.State)
	return err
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

// maxObservationQueryLimit is the hard ceiling for one observation page. A
// zero (omitted) limit reads at most this many rows; an explicit page can
// never exceed it.
const maxObservationQueryLimit = 10000

func (r *ObservationRepo) ListObservations(ctx context.Context, q model.ObservationQuery) ([]*model.Observation, error) {
	if q.Limit <= 0 || q.Limit > maxObservationQueryLimit {
		q.Limit = maxObservationQueryLimit
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	where, args := observationWhere(q)
	sqlStr := observationSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	// Stable order: a coverage read that is truncated by Limit must keep the
	// same rows across builds. observed_at alone can tie for a batch.
	sqlStr += " ORDER BY observed_at DESC, id DESC"
	args = append(args, q.Limit)
	sqlStr += " LIMIT $" + itoa(len(args))
	if q.Offset > 0 {
		args = append(args, q.Offset)
		sqlStr += " OFFSET $" + itoa(len(args))
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanObservation)
}

// observationWhere builds the shared list/count predicate for observations.
// It never includes LIMIT/OFFSET, so the count and page read stay in lockstep.
func observationWhere(q model.ObservationQuery) ([]string, []any) {
	var where []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return "$" + itoa(len(args))
	}
	add := func(clause string) { where = append(where, clause) }
	if q.ProjectID != "" {
		// observation has no project column; scope through its scan. EXISTS
		// (rather than JOIN) keeps one observation row per match when scans
		// are unique by id, and makes cross-project reads impossible.
		add("EXISTS (SELECT 1 FROM scan s WHERE s.id = observation.scan_id AND s.project_id = " + arg(q.ProjectID) + ")")
	}
	if q.ScanID != "" {
		add("scan_id = " + arg(q.ScanID))
	}
	if q.StageID != "" {
		add("stage_id = " + arg(q.StageID))
	}
	if q.Capability != "" {
		add("capability = " + arg(q.Capability))
	}
	if q.SubjectType != "" {
		add("subject_type = " + arg(q.SubjectType))
	}
	if q.SubjectValue != "" {
		add("subject_value = " + arg(q.SubjectValue))
	}
	if !q.Since.IsZero() {
		add("observed_at >= " + arg(q.Since))
	}
	return where, args
}

// CountObservations returns the total number of observations matching q (the
// pagination envelope for the independent observation timeline). It shares the
// predicate with ListObservations so paging and the total never diverge.
func (r *ObservationRepo) CountObservations(ctx context.Context, q model.ObservationQuery) (int, error) {
	where, args := observationWhere(q)
	sqlStr := "SELECT count(*) FROM observation"
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	var n int
	if err := r.db.QueryRowContext(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// CountObservationsByType returns the distinct subject count per asset type
// for a scan (used by the scan summary endpoint).
func (r *ObservationRepo) CountObservationsByType(ctx context.Context, scanID string) (map[asset.Type]int, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT subject_type, COUNT(DISTINCT subject_value) FROM observation WHERE scan_id = $1 GROUP BY subject_type`, scanID)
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
