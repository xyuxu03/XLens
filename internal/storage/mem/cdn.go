package mem

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/cdn"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func cloneCDNRule(rule *cdn.Rule) *cdn.Rule {
	if rule == nil {
		return nil
	}
	clone := *rule
	clone.CIDRs = cloneStrings(rule.CIDRs)
	clone.CNAMESuffixes = cloneStrings(rule.CNAMESuffixes)
	return &clone
}

func (s *Store) ListCDNRules(_ context.Context) ([]cdn.Rule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]cdn.Rule, 0, len(s.cdnRules))
	for _, rule := range s.cdnRules {
		out = append(out, *cloneCDNRule(rule))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *Store) GetCDNRule(_ context.Context, id string) (*cdn.Rule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rule, ok := s.cdnRules[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneCDNRule(rule), nil
}

func (s *Store) CreateCDNRule(_ context.Context, rule *cdn.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	if rule.ID == "" {
		rule.ID = "cdn_" + uuid.NewString()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.cdnRules[rule.ID]; exists {
		return model.ErrConflict
	}
	s.cdnRules[rule.ID] = cloneCDNRule(rule)
	return nil
}

func (s *Store) UpdateCDNRule(_ context.Context, rule *cdn.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.cdnRules[rule.ID]
	if !ok {
		return model.ErrNotFound
	}
	// created_at is immutable, mirroring the SQL UPDATE statement.
	rule.CreatedAt = existing.CreatedAt
	s.cdnRules[rule.ID] = cloneCDNRule(rule)
	return nil
}

func (s *Store) DeleteCDNRules(_ context.Context, ids []string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted := 0
	for _, id := range ids {
		if _, ok := s.cdnRules[id]; !ok {
			continue
		}
		delete(s.cdnRules, id)
		deleted++
	}
	return deleted, nil
}
