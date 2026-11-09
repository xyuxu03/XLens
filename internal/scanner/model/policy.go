package model

import (
	"context"
	"encoding/json"
	"time"
)

// PolicyDefinition is a project-owned, reusable scan policy. Preset selects
// the built-in base policy and Spec is a validated ScanPolicy overlay.
type PolicyDefinition struct {
	ID        string          `json:"id"`
	ProjectID string          `json:"project_id"`
	Name      string          `json:"name"`
	Preset    string          `json:"preset"`
	Spec      json.RawMessage `json:"spec"`
	CreatedAt time.Time       `json:"created_at"`
}

// PolicyStore persists project-owned scan policy definitions.
type PolicyStore interface {
	CreatePolicy(ctx context.Context, p *PolicyDefinition) error
	GetPolicy(ctx context.Context, id string) (*PolicyDefinition, error)
	GetPolicyByName(ctx context.Context, projectID, name string) (*PolicyDefinition, error)
	ListPolicies(ctx context.Context, projectID string) ([]*PolicyDefinition, error)
	UpdatePolicy(ctx context.Context, p *PolicyDefinition) error
	DeletePolicy(ctx context.Context, id string) error
}
