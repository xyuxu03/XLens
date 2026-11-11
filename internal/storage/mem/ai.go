package mem

import (
	"context"
	"sort"
	"sync"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// AIStore is an independent in-memory AI persistence implementation. Keeping
// it separate avoids widening the central scanner test store.
type AIStore struct {
	mu          sync.RWMutex
	runs        map[string]*ai.Run
	insights    map[string]*ai.Insight
	actions     map[string]*ai.Action
	checkpoints map[string][]byte
}

func NewAIStore() *AIStore {
	return &AIStore{
		runs: map[string]*ai.Run{}, insights: map[string]*ai.Insight{},
		actions: map[string]*ai.Action{}, checkpoints: map[string][]byte{},
	}
}

func cloneAIRun(v *ai.Run) *ai.Run {
	if v == nil {
		return nil
	}
	cp := *v
	if v.StartedAt != nil {
		t := *v.StartedAt
		cp.StartedAt = &t
	}
	if v.FinishedAt != nil {
		t := *v.FinishedAt
		cp.FinishedAt = &t
	}
	return &cp
}

func cloneAIInsight(v *ai.Insight) *ai.Insight {
	if v == nil {
		return nil
	}
	cp := *v
	cp.Labels = append([]string(nil), v.Labels...)
	cp.EvidenceRefs = append([]string(nil), v.EvidenceRefs...)
	cp.Payload = append([]byte(nil), v.Payload...)
	return &cp
}

func (s *AIStore) CreateRun(_ context.Context, run *ai.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.runs[run.ID]; exists {
		return model.ErrConflict
	}
	s.runs[run.ID] = cloneAIRun(run)
	return nil
}

func (s *AIStore) GetRun(_ context.Context, id string) (*ai.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	run, ok := s.runs[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneAIRun(run), nil
}

func (s *AIStore) UpdateRun(_ context.Context, run *ai.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.runs[run.ID]; !ok {
		return model.ErrNotFound
	}
	s.runs[run.ID] = cloneAIRun(run)
	return nil
}

func (s *AIStore) ListRuns(_ context.Context, q ai.RunQuery) ([]*ai.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*ai.Run, 0)
	for _, run := range s.runs {
		if q.ProjectID != "" && run.ProjectID != q.ProjectID || q.AssetID != "" && run.AssetID != q.AssetID {
			continue
		}
		out = append(out, cloneAIRun(run))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return paginateAI(out, q.Offset, q.Limit), nil
}

func (s *AIStore) CreateInsight(_ context.Context, in *ai.Insight) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.insights[in.ID]; exists {
		return model.ErrConflict
	}
	cached := s.findCachedLocked(in.ProjectID, in.AssetID, in.Kind, in.EvidenceHash, in.Provider, in.Model, in.PromptVersion)
	if cached != nil {
		return model.ErrConflict
	}
	s.insights[in.ID] = cloneAIInsight(in)
	return nil
}

func (s *AIStore) GetInsight(_ context.Context, id string) (*ai.Insight, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	in, ok := s.insights[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneAIInsight(in), nil
}

func (s *AIStore) ListInsights(_ context.Context, q ai.InsightQuery) ([]*ai.Insight, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*ai.Insight, 0)
	for _, in := range s.insights {
		if q.ProjectID != "" && in.ProjectID != q.ProjectID || q.AssetID != "" && in.AssetID != q.AssetID {
			continue
		}
		out = append(out, cloneAIInsight(in))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return paginateAI(out, q.Offset, q.Limit), nil
}

func (s *AIStore) FindCachedInsight(_ context.Context, projectID, assetID, evidenceHash, provider, modelName, promptVersion string) (*ai.Insight, error) {
	return s.FindCachedInsightKind(context.Background(), projectID, assetID, ai.KindServiceInsight, evidenceHash, provider, modelName, promptVersion)
}

func (s *AIStore) FindCachedInsightKind(_ context.Context, projectID, assetID, kind, evidenceHash, provider, modelName, promptVersion string) (*ai.Insight, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneAIInsight(s.findCachedLocked(projectID, assetID, kind, evidenceHash, provider, modelName, promptVersion)), nil
}

func (s *AIStore) findCachedLocked(projectID, assetID, kind, evidenceHash, provider, modelName, promptVersion string) *ai.Insight {
	for _, in := range s.insights {
		if in.ProjectID == projectID && in.AssetID == assetID && in.Kind == kind &&
			in.EvidenceHash == evidenceHash && in.Provider == provider && in.Model == modelName && in.PromptVersion == promptVersion {
			return in
		}
	}
	return nil
}

func paginateAI[T any](items []T, offset, limit int) []T {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 20
	}
	if offset >= len(items) {
		return []T{}
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	return items[offset:end]
}

var _ ai.Store = (*AIStore)(nil)
