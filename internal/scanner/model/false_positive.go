package model

import (
	"context"
	"time"
)

// FalsePositive suppresses matching vulnerability assets while preserving the
// underlying observation timeline. Empty ProjectID means all projects; empty
// Target means every target for the template.
type FalsePositive struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id,omitempty"`
	TemplateID string    `json:"template_id"`
	Target     string    `json:"target"`
	Matcher    string    `json:"matcher,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Enabled    bool      `json:"enabled"`
	CreatedBy  string    `json:"created_by,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type FalsePositiveStore interface {
	CreateFalsePositive(ctx context.Context, rule *FalsePositive) error
	UpdateFalsePositive(ctx context.Context, rule *FalsePositive) error
	GetFalsePositive(ctx context.Context, id string) (*FalsePositive, error)
	ListFalsePositives(ctx context.Context) ([]*FalsePositive, error)
	DeleteFalsePositive(ctx context.Context, id string) error
}
