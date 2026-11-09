package mem

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

var _ model.PolicyStore = (*Store)(nil)

// Policies use a private key in the test store's existing KV namespace. This
// keeps the policy implementation isolated to this file while retaining the
// Store mutex and deep-copy semantics.
const policyStateKey = "\x00xlens.scan_policies"

func clonePolicyDefinition(p *model.PolicyDefinition) *model.PolicyDefinition {
	out := *p
	out.Spec = append([]byte(nil), p.Spec...)
	return &out
}

// loadPoliciesLocked returns the policy map and hides rows whose project was
// deleted, mirroring SQLite's ON DELETE CASCADE at the repository boundary.
func (s *Store) loadPoliciesLocked() (map[string]*model.PolicyDefinition, error) {
	out := map[string]*model.PolicyDefinition{}
	raw := s.settings[policyStateKey]
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, err
		}
	}
	for id, p := range out {
		if _, ok := s.projects[p.ProjectID]; !ok {
			delete(out, id)
		}
	}
	return out, nil
}

func (s *Store) savePoliciesLocked(policies map[string]*model.PolicyDefinition) error {
	raw, err := json.Marshal(policies)
	if err != nil {
		return err
	}
	s.settings[policyStateKey] = string(raw)
	return nil
}

func (s *Store) CreatePolicy(_ context.Context, p *model.PolicyDefinition) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[p.ProjectID]; !ok {
		return model.ErrNotFound
	}
	policies, err := s.loadPoliciesLocked()
	if err != nil {
		return err
	}
	if _, ok := policies[p.ID]; ok {
		return model.ErrConflict
	}
	for _, other := range policies {
		if other.ProjectID == p.ProjectID && other.Name == p.Name {
			return model.ErrConflict
		}
	}
	policies[p.ID] = clonePolicyDefinition(p)
	return s.savePoliciesLocked(policies)
}

func (s *Store) GetPolicy(_ context.Context, id string) (*model.PolicyDefinition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	policies, err := s.loadPoliciesLocked()
	if err != nil {
		return nil, err
	}
	p, ok := policies[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return clonePolicyDefinition(p), nil
}

func (s *Store) GetPolicyByName(_ context.Context, projectID, name string) (*model.PolicyDefinition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	policies, err := s.loadPoliciesLocked()
	if err != nil {
		return nil, err
	}
	for _, p := range policies {
		if p.ProjectID == projectID && p.Name == name {
			return clonePolicyDefinition(p), nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *Store) ListPolicies(_ context.Context, projectID string) ([]*model.PolicyDefinition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	policies, err := s.loadPoliciesLocked()
	if err != nil {
		return nil, err
	}
	var out []*model.PolicyDefinition
	for _, p := range policies {
		if p.ProjectID == projectID {
			out = append(out, clonePolicyDefinition(p))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].ID < out[j].ID
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (s *Store) UpdatePolicy(_ context.Context, p *model.PolicyDefinition) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	policies, err := s.loadPoliciesLocked()
	if err != nil {
		return err
	}
	old, ok := policies[p.ID]
	if !ok {
		return model.ErrNotFound
	}
	for id, other := range policies {
		if id != p.ID && other.ProjectID == old.ProjectID && other.Name == p.Name {
			return model.ErrConflict
		}
	}
	cp := clonePolicyDefinition(p)
	// Ownership and creation time are immutable through update, as in SQLite.
	cp.ProjectID = old.ProjectID
	cp.CreatedAt = old.CreatedAt
	policies[p.ID] = cp
	return s.savePoliciesLocked(policies)
}

func (s *Store) DeletePolicy(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	policies, err := s.loadPoliciesLocked()
	if err != nil {
		return err
	}
	if _, ok := policies[id]; !ok {
		return model.ErrNotFound
	}
	delete(policies, id)
	return s.savePoliciesLocked(policies)
}
