package asset

import (
	"context"
	"log/slog"
	"time"
)

type Graph struct {
	store Store
	log   *slog.Logger
}

func NewGraph(store Store, log *slog.Logger) *Graph {
	if log == nil {
		log = slog.Default()
	}
	return &Graph{store: store, log: log}
}

func (g *Graph) Ingest(ctx context.Context, projectID, taskID string, f Finding) (*Asset, error) {
	value, err := Normalize(f.Type, f.Value)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	a := &Asset{
		ID:           ID(projectID, f.Type, value),
		ProjectID:    projectID,
		Type:         f.Type,
		Value:        value,
		Attrs:        f.Attrs,
		Tags:         f.Tags,
		Source:       f.Source,
		SourceTaskID: taskID,
		FirstSeen:    now,
		LastSeen:     now,
	}
	if err := g.store.UpsertAsset(ctx, a); err != nil {
		return nil, err
	}
	if err := g.store.RecordTaskFinding(ctx, taskID, a.ID); err != nil {
		g.log.Error("record task finding failed", "task_id", taskID, "asset_id", a.ID, "err", err)
	}
	for _, rel := range f.Relations {
		g.ingestRelation(ctx, projectID, taskID, a, rel)
	}
	return a, nil
}

func (g *Graph) ingestRelation(ctx context.Context, projectID, taskID string, src *Asset, rel FindingRelation) {
	targetValue, err := Normalize(rel.Target.Type, rel.Target.Value)
	if err != nil {
		g.log.Warn("skip invalid relation target", "relation", rel.Relation, "type", rel.Target.Type, "value", rel.Target.Value, "err", err)
		return
	}
	now := time.Now()
	target := &Asset{
		ID:           ID(projectID, rel.Target.Type, targetValue),
		ProjectID:    projectID,
		Type:         rel.Target.Type,
		Value:        targetValue,
		SourceTaskID: taskID,
		FirstSeen:    now,
		LastSeen:     now,
	}
	if err := g.store.UpsertAsset(ctx, target); err != nil {
		g.log.Warn("upsert relation target failed", "asset_id", target.ID, "err", err)
		return
	}
	if err := g.store.RecordTaskFinding(ctx, taskID, target.ID); err != nil {
		g.log.Error("record task finding failed", "task_id", taskID, "asset_id", target.ID, "err", err)
	}
	edge := &Edge{
		ID:        EdgeID(projectID, src.ID, target.ID, rel.Relation),
		ProjectID: projectID,
		SrcID:     src.ID,
		DstID:     target.ID,
		Relation:  rel.Relation,
		Attrs:     rel.Attrs,
		FirstSeen: now,
		LastSeen:  now,
	}
	if rel.Reversed {
		edge.ID = EdgeID(projectID, target.ID, src.ID, rel.Relation)
		edge.SrcID = target.ID
		edge.DstID = src.ID
	}
	if err := g.store.UpsertEdge(ctx, edge); err != nil {
		g.log.Warn("upsert edge failed", "edge_id", edge.ID, "err", err)
	}
}
