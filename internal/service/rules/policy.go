package rules

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// PolicyService manages reusable, project-owned scan policies.
type PolicyService struct {
	store    model.PolicyStore
	projects asset.ProjectStore
}

func NewPolicyService(store model.PolicyStore, projects asset.ProjectStore) *PolicyService {
	return &PolicyService{store: store, projects: projects}
}

// PolicyRequest is the create/update payload. An empty preset means normal;
// an empty spec means an empty overlay over that preset.
type PolicyRequest struct {
	Name   string          `json:"name"`
	Preset string          `json:"preset,omitempty"`
	Spec   json.RawMessage `json:"spec,omitempty"`
}

// Create validates and persists a policy in the given project.
func (s *PolicyService) Create(ctx context.Context, projectID string, req PolicyRequest) (*model.PolicyDefinition, error) {
	pid, err := s.projectID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	name, preset, spec, err := normalizePolicyRequest(req)
	if err != nil {
		return nil, err
	}
	p := &model.PolicyDefinition{
		ID:        "pol_" + uuid.NewString(),
		ProjectID: pid,
		Name:      name,
		Preset:    preset,
		Spec:      spec,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.store.CreatePolicy(ctx, p); err != nil {
		return nil, mapPolicyError(err, name)
	}
	return p, nil
}

// Update replaces the mutable fields of a policy resolved by id or name.
func (s *PolicyService) Update(ctx context.Context, projectID, ref string, req PolicyRequest) (*model.PolicyDefinition, error) {
	p, err := s.Resolve(ctx, projectID, ref)
	if err != nil {
		return nil, err
	}
	name, preset, spec, err := normalizePolicyRequest(req)
	if err != nil {
		return nil, err
	}
	p.Name = name
	p.Preset = preset
	p.Spec = spec
	if err := s.store.UpdatePolicy(ctx, p); err != nil {
		return nil, mapPolicyError(err, name)
	}
	return p, nil
}

// Get returns a project policy by id or name.
func (s *PolicyService) Get(ctx context.Context, projectID, ref string) (*model.PolicyDefinition, error) {
	return s.Resolve(ctx, projectID, ref)
}

// Resolve returns a project policy by id or name. An id owned by another
// project is deliberately indistinguishable from a missing policy.
func (s *PolicyService) Resolve(ctx context.Context, projectID, ref string) (*model.PolicyDefinition, error) {
	pid, err := s.projectID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, contract.Invalid("policy reference is empty")
	}
	p, err := s.store.GetPolicy(ctx, ref)
	if err == nil {
		if p.ProjectID != pid {
			return nil, contract.NotFound("policy not found")
		}
		return p, nil
	}
	if !errors.Is(err, model.ErrNotFound) {
		return nil, err
	}
	p, err = s.store.GetPolicyByName(ctx, pid, ref)
	if err != nil {
		return nil, mapPolicyError(err, ref)
	}
	return p, nil
}

// List returns all policies owned by the project, ordered by name.
func (s *PolicyService) List(ctx context.Context, projectID string) ([]*model.PolicyDefinition, error) {
	pid, err := s.projectID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return s.store.ListPolicies(ctx, pid)
}

// Delete removes a project policy resolved by id or name.
func (s *PolicyService) Delete(ctx context.Context, projectID, ref string) error {
	p, err := s.Resolve(ctx, projectID, ref)
	if err != nil {
		return err
	}
	return mapPolicyError(s.store.DeletePolicy(ctx, p.ID), p.Name)
}

// ScanDefault resolves a stored definition into the two inputs needed by the
// planner: its built-in preset and its validated overlay. The caller should
// pass the overlay as planner.Request.PolicyDefault.
func (s *PolicyService) ScanDefault(ctx context.Context, projectID, ref string) (string, *policy.ScanPolicy, error) {
	p, err := s.Resolve(ctx, projectID, ref)
	if err != nil {
		return "", nil, err
	}
	overlay, err := decodePolicySpec(p.Spec)
	if err != nil {
		return "", nil, fmt.Errorf("stored policy %q: %w", p.Name, err)
	}
	if _, err := policy.Preset(p.Preset); err != nil {
		return "", nil, fmt.Errorf("stored policy %q: %w", p.Name, err)
	}
	return p.Preset, overlay, nil
}

func (s *PolicyService) projectID(ctx context.Context, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", contract.Invalid("project_id is required")
	}
	if s.projects == nil {
		return ref, nil
	}
	p, err := contract.ResolveProjectRef(ctx, s.projects, ref)
	if err != nil {
		return "", contract.MapNotFound(err, "project")
	}
	return p.ID, nil
}

func normalizePolicyRequest(req PolicyRequest) (string, string, json.RawMessage, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", "", nil, contract.Invalid("policy name is required")
	}
	preset := strings.TrimSpace(req.Preset)
	if preset == "" {
		preset = policy.PresetNormal
	}
	if _, err := policy.Preset(preset); err != nil {
		return "", "", nil, contract.Invalid(err.Error())
	}
	spec, err := decodePolicySpec(req.Spec)
	if err != nil {
		return "", "", nil, err
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return "", "", nil, err
	}
	return name, preset, raw, nil
}

func decodePolicySpec(raw json.RawMessage) (*policy.ScanPolicy, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	if raw[0] != '{' {
		return nil, contract.Invalid("spec must be a JSON object")
	}
	p, err := policy.UnmarshalStrict(raw)
	if err != nil {
		return nil, contract.Invalid("spec: " + strings.TrimPrefix(err.Error(), "override: "))
	}
	// UnmarshalStrict rejects unknown fields but intentionally decodes only
	// one JSON value; reject trailing values for persisted documents too.
	if !json.Valid(raw) {
		return nil, contract.Invalid("spec: invalid JSON document")
	}
	if err := p.Validate(); err != nil {
		return nil, contract.Invalid("spec: " + err.Error())
	}
	return p, nil
}

func mapPolicyError(err error, name string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, model.ErrConflict) {
		return contract.Conflict(fmt.Sprintf("policy name %q already exists in project", name))
	}
	if errors.Is(err, model.ErrNotFound) {
		return contract.NotFound("policy not found")
	}
	return err
}
