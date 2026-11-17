package asset

import (
	"context"
	"log/slog"
	"time"
)

type Graph struct {
	store          Store
	log            *slog.Logger
	relationFilter func(FindingRelation) (bool, error)
}

func NewGraph(store Store, log *slog.Logger) *Graph {
	if log == nil {
		log = slog.Default()
	}
	return &Graph{store: store, log: log}
}

// WithRelationFilter applies the caller's scope and egress policy to relation
// targets before they become assets. Returning false skips only that relation.
func (g *Graph) WithRelationFilter(filter func(FindingRelation) (bool, error)) *Graph {
	g.relationFilter = filter
	return g
}

func (g *Graph) Ingest(ctx context.Context, projectID, scanID string, f Finding) (*Asset, error) {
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
		SourceScanID: scanID,
		FirstSeen:    now,
		LastSeen:     now,
	}
	if err := g.store.UpsertAsset(ctx, a); err != nil {
		return nil, err
	}
	for _, rel := range f.Relations {
		if g.relationFilter != nil {
			allowed, err := g.relationFilter(rel)
			if err != nil {
				return nil, err
			}
			if !allowed {
				continue
			}
		}
		if err := g.ingestRelation(ctx, projectID, scanID, a, rel); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (g *Graph) ingestRelation(ctx context.Context, projectID, scanID string, src *Asset, rel FindingRelation) error {
	targetValue, err := Normalize(rel.Target.Type, rel.Target.Value)
	if err != nil {
		g.log.Warn("skip invalid relation target", "relation", rel.Relation, "type", rel.Target.Type, "value", rel.Target.Value, "err", err)
		return nil
	}
	now := time.Now()
	target := &Asset{
		ID:           ID(projectID, rel.Target.Type, targetValue),
		ProjectID:    projectID,
		Type:         rel.Target.Type,
		Value:        targetValue,
		SourceScanID: scanID,
		FirstSeen:    now,
		LastSeen:     now,
	}
	if err := g.store.UpsertAsset(ctx, target); err != nil {
		return err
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
		return err
	}
	return nil
}
