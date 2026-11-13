package storage

import (
	"context"
	"database/sql"
	"sort"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

type AssetRepo struct {
	db *sql.DB
}

func NewAssetRepo(db *sql.DB) *AssetRepo { return &AssetRepo{db: db} }

// UpsertAsset merges the finding into the latest asset state. The merge
// semantics mirror the PG-era implementation exactly: attrs/tags merge
// right-wins-per-key (shallow), non-empty source fields win, first_seen is
// kept, last_seen is refreshed. Done inside BEGIN IMMEDIATE so read-merge-
// write is atomic under the single-writer model.
func (r *AssetRepo) UpsertAsset(ctx context.Context, a *asset.Asset) error {
	tags := a.Tags
	if tags == nil {
		tags = []string{}
	}
	return immediateTx(ctx, r.db, func(conn *sql.Conn) error {
		var attrsRaw, tagsRaw []byte
		var source, sourceScanID string
		err := conn.QueryRowContext(ctx, `
SELECT attrs, tags, source, source_scan_id FROM asset WHERE project_id = ? AND type = ? AND value = ?`,
			a.ProjectID, string(a.Type), a.Value).Scan(&attrsRaw, &tagsRaw, &source, &sourceScanID)
		switch {
		case isNoRows(err):
			_, err := conn.ExecContext(ctx, `
INSERT INTO asset (id, project_id, type, value, attrs, tags, source, source_scan_id, first_seen, last_seen)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				a.ID, a.ProjectID, string(a.Type), a.Value, mustJSON(a.Attrs), mustJSON(tags),
				a.Source, a.SourceScanID, formatTime(a.FirstSeen), formatTime(a.LastSeen))
			return err
		case err != nil:
			return err
		}

		mergedAttrs := mergeAttrs(attrs(attrsRaw), a.Attrs)
		mergedTags := mergeTags(stringSlice(tagsRaw), tags)
		if a.Source != "" {
			source = a.Source
		}
		if a.SourceScanID != "" {
			sourceScanID = a.SourceScanID
		}
		_, err = conn.ExecContext(ctx, `
UPDATE asset SET attrs = ?, tags = ?, source = ?, source_scan_id = ?, last_seen = ?
WHERE project_id = ? AND type = ? AND value = ?`,
			mustJSON(mergedAttrs), mustJSON(mergedTags), source, sourceScanID, formatTime(a.LastSeen),
			a.ProjectID, string(a.Type), a.Value)
		return err
	})
}

// UpsertEdge merges edge attrs (right-wins-per-key) and refreshes last_seen.
func (r *AssetRepo) UpsertEdge(ctx context.Context, e *asset.Edge) error {
	return immediateTx(ctx, r.db, func(conn *sql.Conn) error {
		var attrsRaw []byte
		err := conn.QueryRowContext(ctx, `SELECT attrs FROM edge WHERE id = ?`, e.ID).Scan(&attrsRaw)
		switch {
		case isNoRows(err):
			_, err := conn.ExecContext(ctx, `
INSERT INTO edge (id, project_id, src_id, dst_id, relation, attrs, first_seen, last_seen)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				e.ID, e.ProjectID, e.SrcID, e.DstID, string(e.Relation), mustJSON(e.Attrs),
				formatTime(e.FirstSeen), formatTime(e.LastSeen))
			return err
		case err != nil:
			return err
		}
		_, err = conn.ExecContext(ctx, `UPDATE edge SET attrs = ?, last_seen = ? WHERE id = ?`,
			mustJSON(mergeAttrs(attrs(attrsRaw), e.Attrs)), formatTime(e.LastSeen), e.ID)
		return err
	})
}

// mergeAttrs merges src into dst; src keys win (PG "attrs || excluded.attrs").
func mergeAttrs(dst, src map[string]any) map[string]any {
	out := dst
	if out == nil {
		out = map[string]any{}
	}
	for k, v := range src {
		out[k] = v
	}
	return out
}

// mergeTags unions two tag lists preserving order (PG UNNEST DISTINCT).
func mergeTags(dst, src []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(dst)+len(src))
	for _, t := range dst {
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	for _, t := range src {
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}

const assetSelect = `SELECT id, project_id, type, value, attrs, tags, source, source_scan_id, first_seen, last_seen FROM asset`

func scanAsset(row *sql.Rows) (*asset.Asset, error) {
	var a asset.Asset
	var typ string
	var attrsRaw, tagsRaw, firstRaw, lastRaw []byte
	if err := row.Scan(&a.ID, &a.ProjectID, &typ, &a.Value, &attrsRaw, &tagsRaw, &a.Source, &a.SourceScanID, &firstRaw, &lastRaw); err != nil {
		return nil, err
	}
	a.Type = asset.Type(typ)
	a.Attrs = attrs(attrsRaw)
	a.Tags = stringSlice(tagsRaw)
	a.FirstSeen = parseTime(firstRaw)
	a.LastSeen = parseTime(lastRaw)
	return &a, nil
}

func (r *AssetRepo) GetAsset(ctx context.Context, id string) (*asset.Asset, error) {
	rows, err := r.db.QueryContext(ctx, assetSelect+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	assets, err := collect(rows, scanAsset)
	if err != nil {
		return nil, err
	}
	if len(assets) == 0 {
		return nil, model.ErrNotFound
	}
	return assets[0], nil
}

// assetWhere builds the shared list/count predicate. Attribute JSON paths are
// selected only from the core allow-list; values always use placeholders.
func assetWhere(q asset.AssetQuery) ([]string, []any) {
	var where []string
	var args []any
	add := func(clause string, vals ...any) {
		where = append(where, clause)
		args = append(args, vals...)
	}
	if !q.IncludeSuppressed {
		add(`NOT EXISTS (
			SELECT 1 FROM finding_suppression fs
			WHERE fs.enabled = 1
			  AND (fs.project_id = '' OR fs.project_id = asset.project_id)
			  AND fs.template_id = json_extract(asset.attrs, '$.template_id')
			  AND (fs.matcher = '' OR fs.matcher = json_extract(asset.attrs, '$.matcher'))
			  AND (fs.target = '' OR instr(asset.value, fs.target) > 0
			       OR instr(COALESCE(json_extract(asset.attrs, '$.matched_url'), ''), fs.target) > 0)
		)`)
	}
	if q.ProjectID != "" {
		add("project_id = ?", q.ProjectID)
	}
	if len(q.IDs) > 0 {
		ph := make([]string, len(q.IDs))
		for i, id := range q.IDs {
			ph[i] = "?"
			args = append(args, id)
		}
		add("id IN (" + strings.Join(ph, ",") + ")")
	}
	if len(q.Types) > 0 {
		ph := make([]string, len(q.Types))
		for i, t := range q.Types {
			ph[i] = "?"
			args = append(args, string(t))
		}
		add("type IN (" + strings.Join(ph, ",") + ")")
	}
	if q.Tag != "" {
		add("EXISTS (SELECT 1 FROM json_each(tags) WHERE value = ?)", q.Tag)
	}
	if q.ScanID != "" {
		add("EXISTS (SELECT 1 FROM observation o WHERE o.scan_id = ? AND o.subject_type = asset.type AND o.subject_value = asset.value)", q.ScanID)
	}
	if q.Search != "" {
		// Fuzzy search across the asset value, its JSON attributes (title,
		// technologies, server, ...) and tags, so one box covers the common
		// "where is this string" question.
		like := "%" + q.Search + "%"
		add("(value LIKE ? OR attrs LIKE ? OR tags LIKE ?)", like, like, like)
	}
	if q.Source != "" {
		add("source = ?", q.Source)
	}
	keys := make([]string, 0, len(q.Attrs))
	for key := range q.Attrs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := strings.TrimSpace(q.Attrs[key])
		if value == "" || !asset.AttrFilterAllowed(key) {
			continue
		}
		add("CAST(json_extract(attrs, '$."+key+"') AS TEXT) LIKE ? ESCAPE '\\'", "%"+likeEscape(value)+"%")
	}
	if len(q.StatusCodes) > 0 {
		ph := make([]string, len(q.StatusCodes))
		vals := make([]any, len(q.StatusCodes))
		for i, code := range q.StatusCodes {
			ph[i] = "?"
			vals[i] = code
		}
		in := strings.Join(ph, ",")
		add("(json_extract(attrs, '$.status_code') IN ("+in+") OR json_extract(attrs, '$.status') IN ("+in+"))", append(vals, vals...)...)
	}
	if q.AuthRequired != nil {
		v := 0
		if *q.AuthRequired {
			v = 1
		}
		add("json_extract(attrs, '$.auth_required') = ?", v)
	}
	if q.Severity != "" {
		sevs := strings.Split(q.Severity, ",")
		var orClauses []string
		for _, s := range sevs {
			s = strings.TrimSpace(strings.ToLower(s))
			if s == "" {
				continue
			}
			orClauses = append(orClauses, "json_extract(attrs, '$.severity') = ?")
			args = append(args, s)
		}
		if len(orClauses) > 0 {
			add("(" + strings.Join(orClauses, " OR ") + ")")
		}
	}
	if q.Since != nil {
		add("first_seen >= ?", formatTime(*q.Since))
	}
	if q.LastSeenSince != nil {
		add("last_seen >= ?", formatTime(*q.LastSeenSince))
	}
	return where, args
}

func likeEscape(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_")
	return r.Replace(s)
}

// CountAssets returns the total number of assets matching the query
// (pagination envelope, ADR 0009 M5.1).
func (r *AssetRepo) CountAssets(ctx context.Context, q asset.AssetQuery) (int, error) {
	where, args := assetWhere(q)
	sqlStr := "SELECT count(*) FROM asset"
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	var n int
	if err := r.db.QueryRowContext(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// CountAssetsByType returns per-type totals for the asset overview cards.
func (r *AssetRepo) CountAssetsByType(ctx context.Context, projectID string) (map[asset.Type]int, error) {
	sqlStr := "SELECT type, count(*) FROM asset"
	args := []any{}
	if projectID != "" {
		sqlStr += " WHERE project_id = ?"
		args = append(args, projectID)
	}
	sqlStr += " GROUP BY type"
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[asset.Type]int{}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			return nil, err
		}
		out[asset.Type(t)] = n
	}
	return out, rows.Err()
}

// CountAssetsByTypeQuery applies the same filters as ListAssets before
// grouping, used by source-specific dimensions such as WIH.
func (r *AssetRepo) CountAssetsByTypeQuery(ctx context.Context, q asset.AssetQuery) (map[asset.Type]int, error) {
	where, args := assetWhere(q)
	sqlStr := "SELECT type, count(*) FROM asset"
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " GROUP BY type"
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[asset.Type]int{}
	for rows.Next() {
		var typ string
		var n int
		if err := rows.Scan(&typ, &n); err != nil {
			return nil, err
		}
		out[asset.Type(typ)] = n
	}
	return out, rows.Err()
}

func (r *AssetRepo) ListAssets(ctx context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	where, args := assetWhere(q)
	sqlStr := assetSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY value"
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
	return collect(rows, scanAsset)
}

func (r *AssetRepo) ListAssetEdges(ctx context.Context, assetID string) ([]*asset.Edge, []*asset.Asset, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, project_id, src_id, dst_id, relation, attrs, first_seen, last_seen
FROM edge WHERE src_id = ? OR dst_id = ? ORDER BY relation`, assetID, assetID)
	if err != nil {
		return nil, nil, err
	}
	edges, err := collect(rows, func(row *sql.Rows) (*asset.Edge, error) {
		var e asset.Edge
		var rel string
		var attrsRaw, firstRaw, lastRaw []byte
		if err := row.Scan(&e.ID, &e.ProjectID, &e.SrcID, &e.DstID, &rel, &attrsRaw, &firstRaw, &lastRaw); err != nil {
			return nil, err
		}
		e.Relation = asset.Relation(rel)
		e.Attrs = attrs(attrsRaw)
		e.FirstSeen = parseTime(firstRaw)
		e.LastSeen = parseTime(lastRaw)
		return &e, nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(edges) == 0 {
		return edges, nil, nil
	}
	rows2, err := r.db.QueryContext(ctx, `
SELECT DISTINCT a.id, a.project_id, a.type, a.value, a.attrs, a.tags, a.source, a.source_scan_id, a.first_seen, a.last_seen
FROM asset a JOIN edge e ON (e.src_id = a.id OR e.dst_id = a.id)
WHERE e.src_id = ? OR e.dst_id = ?`, assetID, assetID)
	if err != nil {
		return nil, nil, err
	}
	neighbors, err := collect(rows2, scanAsset)
	if err != nil {
		return nil, nil, err
	}
	return edges, neighbors, nil
}

// UpdateAssetTags applies tag additions/removals (result-governance tags:
// 待测试 / 入口 / 自定义) and returns the refreshed asset.
func (r *AssetRepo) UpdateAssetTags(ctx context.Context, id string, add, remove []string) (*asset.Asset, error) {
	a, err := r.GetAsset(ctx, id)
	if err != nil {
		return nil, err
	}
	set := map[string]struct{}{}
	for _, t := range a.Tags {
		set[t] = struct{}{}
	}
	for _, t := range remove {
		delete(set, t)
	}
	for _, t := range add {
		if t = strings.TrimSpace(t); t != "" {
			set[t] = struct{}{}
		}
	}
	tags := make([]string, 0, len(set))
	for t := range set {
		tags = append(tags, t)
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE asset SET tags = ? WHERE id = ?`, mustJSON(tags), id); err != nil {
		return nil, err
	}
	a.Tags = tags
	return a, nil
}

// DeleteAssets removes assets by id along with any edges touching them.
func (r *AssetRepo) DeleteAssets(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	in := strings.Join(ph, ",")
	// the edge statement references the id list twice (src + dst)
	edgeArgs := append(append([]any{}, args...), args...)
	n := 0
	err := immediateTx(ctx, r.db, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `DELETE FROM edge WHERE src_id IN (`+in+`) OR dst_id IN (`+in+`)`, edgeArgs...); err != nil { //nolint:gosec // placeholders only
			return err
		}
		res, err := conn.ExecContext(ctx, `DELETE FROM asset WHERE id IN (`+in+`)`, args...) //nolint:gosec // placeholders only
		if err != nil {
			return err
		}
		aff, err := res.RowsAffected()
		if err != nil {
			return err
		}
		n = int(aff)
		return nil
	})
	return n, err
}
