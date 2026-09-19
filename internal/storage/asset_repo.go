package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

type AssetRepo struct {
	db *pgxpool.Pool
}

func NewAssetRepo(db *pgxpool.Pool) *AssetRepo {
	return &AssetRepo{db: db}
}

func mustJSON(v any) []byte {
	if v == nil {
		return []byte("{}")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return b
}

func attrs(b []byte) map[string]any {
	if len(b) == 0 {
		return map[string]any{}
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return map[string]any{}
	}
	return m
}

func (r *AssetRepo) UpsertAsset(ctx context.Context, a *asset.Asset) error {
	tags := a.Tags
	if tags == nil {
		tags = []string{}
	}
	_, err := r.db.Exec(ctx, `
INSERT INTO asset (id, project_id, type, value, attrs, tags, source, source_task_id, first_seen, last_seen)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (project_id, type, value) DO UPDATE SET
    attrs = asset.attrs || EXCLUDED.attrs,
    tags = (SELECT ARRAY(SELECT DISTINCT UNNEST(asset.tags || EXCLUDED.tags))),
    source = CASE WHEN EXCLUDED.source = '' THEN asset.source ELSE EXCLUDED.source END,
    source_task_id = CASE WHEN EXCLUDED.source_task_id = '' THEN asset.source_task_id ELSE EXCLUDED.source_task_id END,
    last_seen = EXCLUDED.last_seen`,
		a.ID, a.ProjectID, string(a.Type), a.Value, mustJSON(a.Attrs), tags, a.Source, a.SourceTaskID,
		a.FirstSeen, a.LastSeen)
	return err
}

func (r *AssetRepo) UpsertEdge(ctx context.Context, e *asset.Edge) error {
	_, err := r.db.Exec(ctx, `
INSERT INTO edge (id, project_id, src_id, dst_id, relation, attrs, first_seen, last_seen)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (id) DO UPDATE SET
    attrs = edge.attrs || EXCLUDED.attrs,
    last_seen = EXCLUDED.last_seen`,
		e.ID, e.ProjectID, e.SrcID, e.DstID, string(e.Relation), mustJSON(e.Attrs), e.FirstSeen, e.LastSeen)
	return err
}

func (r *AssetRepo) RecordTaskFinding(ctx context.Context, taskID, assetID string) error {
	_, err := r.db.Exec(ctx, `
INSERT INTO task_finding (task_id, asset_id, first_seen) VALUES ($1, $2, now())
ON CONFLICT (task_id, asset_id) DO NOTHING`, taskID, assetID)
	return err
}

func (r *AssetRepo) GetAsset(ctx context.Context, id string) (*asset.Asset, error) {
	rows, err := r.db.Query(ctx, assetSelect+" WHERE a.id = $1", id)
	if err != nil {
		return nil, err
	}
	a, err := pgx.CollectOneRow(rows, scanAsset)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, task.ErrNotFound
		}
		return nil, err
	}
	return a, nil
}

const assetSelect = `SELECT a.id, a.project_id, a.type, a.value, a.attrs, a.tags, a.source, a.source_task_id, a.first_seen, a.last_seen FROM asset a`

func scanAsset(row pgx.CollectableRow) (*asset.Asset, error) {
	var a asset.Asset
	var typ string
	var attrsRaw []byte
	if err := row.Scan(&a.ID, &a.ProjectID, &typ, &a.Value, &attrsRaw, &a.Tags, &a.Source, &a.SourceTaskID, &a.FirstSeen, &a.LastSeen); err != nil {
		return nil, err
	}
	a.Type = asset.Type(typ)
	a.Attrs = attrs(attrsRaw)
	return &a, nil
}

func (r *AssetRepo) ListAssets(ctx context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	var where []string
	var args []any
	add := func(clause string, vals ...any) {
		args = append(args, vals...)
		where = append(where, fmt.Sprintf(clause, placeholders(len(args)-len(vals)+1, len(vals))...))
	}
	if q.ProjectID != "" {
		add("a.project_id = %s", q.ProjectID)
	}
	if len(q.Types) > 0 {
		types := make([]string, len(q.Types))
		for i, t := range q.Types {
			types[i] = string(t)
		}
		add("a.type = ANY(%s)", types)
	}
	if q.Tag != "" {
		add("%s = ANY(a.tags)", q.Tag)
	}
	if q.TaskID != "" {
		add("EXISTS (SELECT 1 FROM task_finding tf WHERE tf.task_id = %s AND tf.asset_id = a.id)", q.TaskID)
	}
	if q.Search != "" {
		add("a.value ILIKE %s", "%"+q.Search+"%")
	}
	sqlStr := assetSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY a.value"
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
	return pgx.CollectRows(rows, scanAsset)
}

func placeholders(start, n int) []any {
	out := make([]any, n)
	for i := 0; i < n; i++ {
		out[i] = fmt.Sprintf("$%d", start+i)
	}
	return out
}

func (r *AssetRepo) ListAssetEdges(ctx context.Context, assetID string) ([]*asset.Edge, []*asset.Asset, error) {
	rows, err := r.db.Query(ctx, `
SELECT id, project_id, src_id, dst_id, relation, attrs, first_seen, last_seen
FROM edge WHERE src_id = $1 OR dst_id = $1 ORDER BY relation`, assetID)
	if err != nil {
		return nil, nil, err
	}
	edges, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*asset.Edge, error) {
		var e asset.Edge
		var rel string
		var attrsRaw []byte
		if err := row.Scan(&e.ID, &e.ProjectID, &e.SrcID, &e.DstID, &rel, &attrsRaw, &e.FirstSeen, &e.LastSeen); err != nil {
			return nil, err
		}
		e.Relation = asset.Relation(rel)
		e.Attrs = attrs(attrsRaw)
		return &e, nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(edges) == 0 {
		return edges, nil, nil
	}
	rows2, err := r.db.Query(ctx, `
SELECT DISTINCT a.id, a.project_id, a.type, a.value, a.attrs, a.tags, a.source, a.source_task_id, a.first_seen, a.last_seen
FROM asset a JOIN edge e ON (e.src_id = a.id OR e.dst_id = a.id)
WHERE e.src_id = $1 OR e.dst_id = $1`, assetID)
	if err != nil {
		return nil, nil, err
	}
	neighbors, err := pgx.CollectRows(rows2, scanAsset)
	if err != nil {
		return nil, nil, err
	}
	return edges, neighbors, nil
}
