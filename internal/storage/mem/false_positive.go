package mem

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

var _ model.FalsePositiveStore = (*Store)(nil)

const falsePositiveStateKey = "\x00xlens.false_positives"

func cloneFalsePositive(rule *model.FalsePositive) *model.FalsePositive {
	out := *rule
	return &out
}

func (s *Store) loadFalsePositivesLocked() (map[string]*model.FalsePositive, error) {
	out := map[string]*model.FalsePositive{}
	if raw := s.settings[falsePositiveStateKey]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) saveFalsePositivesLocked(rules map[string]*model.FalsePositive) error {
	raw, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	s.settings[falsePositiveStateKey] = string(raw)
	return nil
}

func (s *Store) CreateFalsePositive(_ context.Context, rule *model.FalsePositive) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := s.loadFalsePositivesLocked()
	if err != nil {
		return err
	}
	if _, exists := rules[rule.ID]; exists {
		return model.ErrConflict
	}
	rules[rule.ID] = cloneFalsePositive(rule)
	return s.saveFalsePositivesLocked(rules)
}

func (s *Store) UpdateFalsePositive(_ context.Context, rule *model.FalsePositive) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := s.loadFalsePositivesLocked()
	if err != nil {
		return err
	}
	if _, exists := rules[rule.ID]; !exists {
		return model.ErrNotFound
	}
	rules[rule.ID] = cloneFalsePositive(rule)
	return s.saveFalsePositivesLocked(rules)
}

func (s *Store) GetFalsePositive(_ context.Context, id string) (*model.FalsePositive, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rules, err := s.loadFalsePositivesLocked()
	if err != nil {
		return nil, err
	}
	rule, ok := rules[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneFalsePositive(rule), nil
}

func (s *Store) ListFalsePositives(_ context.Context) ([]*model.FalsePositive, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rules, err := s.loadFalsePositivesLocked()
	if err != nil {
		return nil, err
	}
	out := make([]*model.FalsePositive, 0, len(rules))
	for _, rule := range rules {
		out = append(out, cloneFalsePositive(rule))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *Store) DeleteFalsePositive(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := s.loadFalsePositivesLocked()
	if err != nil {
		return err
	}
	if _, exists := rules[id]; !exists {
		return model.ErrNotFound
	}
	delete(rules, id)
	return s.saveFalsePositivesLocked(rules)
}

func (s *Store) assetSuppressedLocked(a *asset.Asset) bool {
	if a.Type != asset.TypeVulnerability {
		return false
	}
	rules, err := s.loadFalsePositivesLocked()
	if err != nil {
		return false
	}
	templateID, _ := a.Attrs["template_id"].(string)
	matcher, _ := a.Attrs["matcher"].(string)
	matchedURL, _ := a.Attrs["matched_url"].(string)
	for _, rule := range rules {
		if !rule.Enabled || rule.TemplateID != templateID || (rule.ProjectID != "" && rule.ProjectID != a.ProjectID) {
			continue
		}
		if rule.Matcher != "" && rule.Matcher != matcher {
			continue
		}
		if rule.Target != "" && !strings.Contains(a.Value, rule.Target) && !strings.Contains(matchedURL, rule.Target) {
			continue
		}
		return true
	}
	return false
}
