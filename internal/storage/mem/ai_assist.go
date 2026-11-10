package mem

import (
	"context"
	"sort"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func cloneAIAction(v *ai.Action) *ai.Action {
	if v == nil {
		return nil
	}
	cp := *v
	cp.Targets = append([]string(nil), v.Targets...)
	cp.EvidenceRefs = append([]string(nil), v.EvidenceRefs...)
	cp.ResultSummary = append([]byte(nil), v.ResultSummary...)
	if v.DecidedAt != nil {
		t := *v.DecidedAt
		cp.DecidedAt = &t
	}
	if v.FinishedAt != nil {
		t := *v.FinishedAt
		cp.FinishedAt = &t
	}
	return &cp
}

func (s *AIStore) CreateAction(_ context.Context, action *ai.Action) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.actions[action.ID]; exists {
		return model.ErrConflict
	}
	for _, existing := range s.actions {
		if existing.ProjectID == action.ProjectID && existing.DedupeKey == action.DedupeKey {
			return model.ErrConflict
		}
	}
	s.actions[action.ID] = cloneAIAction(action)
	return nil
}

func (s *AIStore) GetAction(_ context.Context, id string) (*ai.Action, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	action, ok := s.actions[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneAIAction(action), nil
}

func (s *AIStore) UpdateAction(_ context.Context, action *ai.Action) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.actions[action.ID]; !ok {
		return model.ErrNotFound
	}
	s.actions[action.ID] = cloneAIAction(action)
	return nil
}

func (s *AIStore) ListActions(_ context.Context, q ai.ActionQuery) ([]*ai.Action, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*ai.Action, 0)
	for _, action := range s.actions {
		if q.RunID != "" && action.RunID != q.RunID || q.ProjectID != "" && action.ProjectID != q.ProjectID ||
			q.Status != "" && action.Status != q.Status {
			continue
		}
		out = append(out, cloneAIAction(action))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return paginateAI(out, q.Offset, q.Limit), nil
}

func (s *AIStore) FindActionByDedupeKey(_ context.Context, projectID, key string) (*ai.Action, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, action := range s.actions {
		if action.ProjectID == projectID && action.DedupeKey == key {
			return cloneAIAction(action), nil
		}
	}
	return nil, nil
}

func (s *AIStore) Get(_ context.Context, checkpointID string) ([]byte, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	payload, ok := s.checkpoints[checkpointID]
	return append([]byte(nil), payload...), ok, nil
}

func (s *AIStore) Set(_ context.Context, checkpointID string, payload []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.runs[checkpointID]; !ok {
		return model.ErrNotFound
	}
	s.checkpoints[checkpointID] = append([]byte(nil), payload...)
	return nil
}

func (s *AIStore) Delete(_ context.Context, checkpointID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.checkpoints, checkpointID)
	return nil
}

var _ ai.AssistStore = (*AIStore)(nil)
var _ ai.CheckpointStore = (*AIStore)(nil)
