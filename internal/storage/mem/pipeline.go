package mem

import (
	"context"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

var _ model.PipelineStore = (*Store)(nil)

func clonePipeline(p *model.Pipeline) *model.Pipeline {
	out := *p
	out.Spec = append([]byte(nil), p.Spec...)
	return &out
}

func (s *Store) CreatePipeline(_ context.Context, p *model.Pipeline) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.pipelines[p.ID]; ok {
		return model.ErrConflict
	}
	if _, ok := s.pipelineByName[p.Name]; ok {
		return model.ErrConflict
	}
	max := 0
	for _, other := range s.pipelines {
		if other.Seq > max {
			max = other.Seq
		}
	}
	p.Seq = max + 1
	s.pipelines[p.ID] = clonePipeline(p)
	s.pipelineByName[p.Name] = p.ID
	return nil
}

func (s *Store) GetPipeline(_ context.Context, id string) (*model.Pipeline, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.pipelines[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return clonePipeline(p), nil
}

func (s *Store) GetPipelineBySeq(_ context.Context, seq int) (*model.Pipeline, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.pipelines {
		if p.Seq == seq {
			return clonePipeline(p), nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *Store) GetPipelineByName(_ context.Context, name string) (*model.Pipeline, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.pipelineByName[name]
	if !ok {
		return nil, model.ErrNotFound
	}
	return clonePipeline(s.pipelines[id]), nil
}

func (s *Store) ListPipelines(_ context.Context, projectID string) ([]*model.Pipeline, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Pipeline
	for _, p := range s.pipelines {
		if p.Scope == model.PipelineScopeProject && (projectID == "" || p.ProjectID != projectID) {
			continue
		}
		out = append(out, clonePipeline(p))
	}
	sortPipelines(out)
	return out, nil
}

func (s *Store) UpdatePipeline(_ context.Context, p *model.Pipeline) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.pipelines[p.ID]
	if !ok {
		return model.ErrNotFound
	}
	if id, taken := s.pipelineByName[p.Name]; taken && id != p.ID {
		return model.ErrConflict
	}
	if old.Name != p.Name {
		delete(s.pipelineByName, old.Name)
	}
	s.pipelines[p.ID] = clonePipeline(p)
	s.pipelineByName[p.Name] = p.ID
	return nil
}

func (s *Store) DeletePipeline(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pipelines[id]
	if !ok {
		return model.ErrNotFound
	}
	delete(s.pipelines, id)
	delete(s.pipelineByName, p.Name)
	return nil
}

func sortPipelines(list []*model.Pipeline) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j-1].Seq > list[j].Seq; j-- {
			list[j-1], list[j] = list[j], list[j-1]
		}
	}
}
