package mem

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

type Store struct {
	mu           sync.RWMutex
	projects     map[string]*asset.Project
	assets       map[string]*asset.Asset
	assetsByKey  map[string]string
	edges        map[string]*asset.Edge
	taskFindings map[string]map[string]struct{}
	assetTasks   map[string]map[string]struct{}
	tasks        map[string]*task.Task
	jobs         map[string]*task.Job
	jobsByTask   map[string][]string
}

func New() *Store {
	return &Store{
		projects:     map[string]*asset.Project{},
		assets:       map[string]*asset.Asset{},
		assetsByKey:  map[string]string{},
		edges:        map[string]*asset.Edge{},
		taskFindings: map[string]map[string]struct{}{},
		assetTasks:   map[string]map[string]struct{}{},
		tasks:        map[string]*task.Task{},
		jobs:         map[string]*task.Job{},
		jobsByTask:   map[string][]string{},
	}
}

func cloneAttrs(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneTags(tags []string) []string {
	if len(tags) == 0 {
		return []string{}
	}
	out := make([]string, len(tags))
	copy(out, tags)
	return out
}

func cloneAsset(a *asset.Asset) *asset.Asset {
	cp := *a
	cp.Attrs = cloneAttrs(a.Attrs)
	cp.Tags = cloneTags(a.Tags)
	return &cp
}

func cloneProject(p *asset.Project) *asset.Project {
	cp := *p
	cp.ScopeDomains = cloneTags(p.ScopeDomains)
	cp.ScopeCIDRs = cloneTags(p.ScopeCIDRs)
	cp.Config = cloneAttrs(p.Config)
	return &cp
}

func cloneJob(j *task.Job) *task.Job {
	cp := *j
	cp.Params = cloneAttrs(j.Params)
	cp.InputRefs = cloneTags(j.InputRefs)
	return &cp
}

func key(projectID string, t asset.Type, value string) string {
	return projectID + "\x00" + string(t) + "\x00" + value
}

func (s *Store) UpsertAsset(_ context.Context, a *asset.Asset) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.assets[a.ID]
	if !ok {
		existing, ok = s.lookupByKey(a.ProjectID, a.Type, a.Value)
	}
	if !ok {
		cp := *a
		cp.Attrs = cloneAttrs(a.Attrs)
		cp.Tags = cloneTags(a.Tags)
		s.assets[a.ID] = &cp
		s.assetsByKey[key(a.ProjectID, a.Type, a.Value)] = a.ID
		return nil
	}
	mergeAttrs(existing, a)
	mergeTags(existing, a)
	if a.Source != "" {
		existing.Source = a.Source
	}
	if a.SourceTaskID != "" {
		existing.SourceTaskID = a.SourceTaskID
	}
	if !a.LastSeen.IsZero() {
		existing.LastSeen = a.LastSeen
	}
	if existing.FirstSeen.IsZero() && !a.FirstSeen.IsZero() {
		existing.FirstSeen = a.FirstSeen
	}
	return nil
}

func (s *Store) lookupByKey(projectID string, t asset.Type, value string) (*asset.Asset, bool) {
	id, ok := s.assetsByKey[key(projectID, t, value)]
	if !ok {
		return nil, false
	}
	a, ok := s.assets[id]
	return a, ok
}

func mergeAttrs(dst, src *asset.Asset) {
	if len(src.Attrs) == 0 {
		return
	}
	if dst.Attrs == nil {
		dst.Attrs = map[string]any{}
	}
	for k, v := range src.Attrs {
		dst.Attrs[k] = v
	}
}

func mergeTags(dst, src *asset.Asset) {
	if len(src.Tags) == 0 {
		return
	}
	seen := map[string]struct{}{}
	for _, t := range dst.Tags {
		seen[t] = struct{}{}
	}
	for _, t := range src.Tags {
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			dst.Tags = append(dst.Tags, t)
		}
	}
}

func (s *Store) UpsertEdge(_ context.Context, e *asset.Edge) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.edges[e.ID]
	if !ok {
		cp := *e
		cp.Attrs = cloneAttrs(e.Attrs)
		s.edges[e.ID] = &cp
		return nil
	}
	if len(e.Attrs) > 0 {
		if existing.Attrs == nil {
			existing.Attrs = map[string]any{}
		}
		for k, v := range e.Attrs {
			existing.Attrs[k] = v
		}
	}
	if !e.LastSeen.IsZero() {
		existing.LastSeen = e.LastSeen
	}
	return nil
}

func (s *Store) RecordTaskFinding(_ context.Context, taskID, assetID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taskFindings[taskID] == nil {
		s.taskFindings[taskID] = map[string]struct{}{}
	}
	s.taskFindings[taskID][assetID] = struct{}{}
	if s.assetTasks[assetID] == nil {
		s.assetTasks[assetID] = map[string]struct{}{}
	}
	s.assetTasks[assetID][taskID] = struct{}{}
	return nil
}

func (s *Store) CreateProject(_ context.Context, p *asset.Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[p.ID]; ok {
		return nil
	}
	cp := *cloneProject(p)
	s.projects[p.ID] = &cp
	return nil
}

func (s *Store) GetProject(_ context.Context, id string) (*asset.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.projects[id]
	if !ok {
		return nil, task.ErrNotFound
	}
	return cloneProject(p), nil
}

func (s *Store) UpdateProjectScope(_ context.Context, id string, domains, cidrs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[id]
	if !ok {
		return task.ErrNotFound
	}
	p.ScopeDomains = domains
	p.ScopeCIDRs = cidrs
	return nil
}

func (s *Store) ListProjects(_ context.Context) ([]*asset.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*asset.Project, 0, len(s.projects))
	for _, p := range s.projects {
		out = append(out, cloneProject(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *Store) GetAsset(_ context.Context, id string) (*asset.Asset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.assets[id]
	if !ok {
		return nil, task.ErrNotFound
	}
	return cloneAsset(a), nil
}

func (s *Store) ListAssets(_ context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*asset.Asset
	for _, a := range s.assets {
		if q.ProjectID != "" && a.ProjectID != q.ProjectID {
			continue
		}
		if len(q.Types) > 0 && !containsType(q.Types, a.Type) {
			continue
		}
		if q.Tag != "" && !hasTag(a.Tags, q.Tag) {
			continue
		}
		if q.TaskID != "" {
			set, ok := s.taskFindings[q.TaskID]
			if !ok {
				continue
			}
			if _, ok := set[a.ID]; !ok {
				continue
			}
		}
		if q.Search != "" && !strings.Contains(a.Value, q.Search) {
			continue
		}
		out = append(out, cloneAsset(a))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	if q.Offset > 0 && q.Offset < len(out) {
		out = out[q.Offset:]
	} else if q.Offset >= len(out) {
		return nil, nil
	}
	if q.Limit > 0 && q.Limit < len(out) {
		out = out[:q.Limit]
	}
	return out, nil
}

func (s *Store) ListAssetEdges(_ context.Context, assetID string) ([]*asset.Edge, []*asset.Asset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var edges []*asset.Edge
	neighborIDs := map[string]struct{}{}
	for _, e := range s.edges {
		if e.SrcID == assetID || e.DstID == assetID {
			cp := *e
			cp.Attrs = cloneAttrs(e.Attrs)
			edges = append(edges, &cp)
			neighborIDs[e.SrcID] = struct{}{}
			neighborIDs[e.DstID] = struct{}{}
		}
	}
	var neighbors []*asset.Asset
	for id := range neighborIDs {
		if a, ok := s.assets[id]; ok {
			neighbors = append(neighbors, cloneAsset(a))
		}
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].Relation < edges[j].Relation })
	return edges, neighbors, nil
}

func containsType(types []asset.Type, t asset.Type) bool {
	for _, x := range types {
		if x == t {
			return true
		}
	}
	return false
}

func hasTag(tags []string, tag string) bool {
	for _, t := range tags {
		if t == tag {
			return true
		}
	}
	return false
}

func (s *Store) SaveTask(_ context.Context, t *task.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *t
	cp.Params = cloneAttrs(t.Params)
	cp.Stats = cloneAttrs(t.Stats)
	s.tasks[t.ID] = &cp
	return nil
}

func (s *Store) SaveJob(_ context.Context, j *task.Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *j
	s.jobs[j.ID] = &cp
	if j.TaskID != "" {
		found := false
		for _, id := range s.jobsByTask[j.TaskID] {
			if id == j.ID {
				found = true
				break
			}
		}
		if !found {
			s.jobsByTask[j.TaskID] = append(s.jobsByTask[j.TaskID], j.ID)
		}
	}
	return nil
}

func (s *Store) GetTask(_ context.Context, id string) (*task.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tasks[id]
	if !ok {
		return nil, task.ErrNotFound
	}
	cp := *t
	cp.Params = cloneAttrs(t.Params)
	cp.Stats = cloneAttrs(t.Stats)
	return &cp, nil
}

func (s *Store) ListActiveTasks(_ context.Context) ([]*task.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*task.Task
	for _, t := range s.tasks {
		if !t.Status.Terminal() {
			cp := *t
			cp.Params = cloneAttrs(t.Params)
			cp.Stats = cloneAttrs(t.Stats)
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (s *Store) ListTasksByProject(_ context.Context, projectID string, limit int) ([]*task.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*task.Task
	for _, t := range s.tasks {
		if t.ProjectID == projectID {
			cp := *t
			cp.Params = cloneAttrs(t.Params)
			cp.Stats = cloneAttrs(t.Stats)
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) ListJobsByTask(_ context.Context, taskID string) ([]*task.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.jobsByTask[taskID]
	out := make([]*task.Job, 0, len(ids))
	for _, id := range ids {
		if j, ok := s.jobs[id]; ok {
			out = append(out, cloneJob(j))
		}
	}
	return out, nil
}
