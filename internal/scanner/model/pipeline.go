package model

import (
	"context"
	"encoding/json"
	"time"
)

// Pipeline is a persisted, user-defined pipeline definition (ADR 0010). The
// Spec is the canonical declarative document (kept verbatim); SchemaVersion
// gates cross-version compatibility on read.
type Pipeline struct {
	ID            string          `json:"id"`
	Seq           int             `json:"seq"`
	Name          string          `json:"name"`
	Title         string          `json:"title,omitempty"`
	Description   string          `json:"description,omitempty"`
	Scope         string          `json:"scope"`                // global|project
	ProjectID     string          `json:"project_id,omitempty"` // set when scope=project
	Spec          json.RawMessage `json:"spec"`
	SchemaVersion int             `json:"schema_version"`
	Version       int             `json:"version"`
	CreatedBy     string          `json:"created_by,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// Pipeline scopes.
const (
	PipelineScopeGlobal  = "global"
	PipelineScopeProject = "project"
)

// PipelineStore persists user-defined pipelines. It is intentionally separate
// from Store so the pipeline feature can be wired without touching every store
// implementation; the concrete SQLite store implements it.
type PipelineStore interface {
	CreatePipeline(ctx context.Context, p *Pipeline) error
	GetPipeline(ctx context.Context, id string) (*Pipeline, error)
	GetPipelineBySeq(ctx context.Context, seq int) (*Pipeline, error)
	GetPipelineByName(ctx context.Context, name string) (*Pipeline, error)
	// ListPipelines returns global pipelines plus the given project's own
	// (projectID empty = global only).
	ListPipelines(ctx context.Context, projectID string) ([]*Pipeline, error)
	UpdatePipeline(ctx context.Context, p *Pipeline) error
	DeletePipeline(ctx context.Context, id string) error
}
