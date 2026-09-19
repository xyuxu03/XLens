package pipeline

import (
	"context"
	"log/slog"
	"sync"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

type JobSubmitter interface {
	AppendJobs(ctx context.Context, taskID string, jobs []*task.Job) error
}

type Rule struct {
	Name       string
	OnType     asset.Type
	Capability string
	Match      func(a *asset.Asset) bool
	Params     func(a *asset.Asset) map[string]any
	Key        func(a *asset.Asset) string
}

type Config struct {
	Rules                 []Rule
	FeedbackBudgetPerTask int
}

type Graph struct {
	inner     *asset.Graph
	store     asset.Store
	projects  asset.ProjectStore
	submitter JobSubmitter
	cfg       Config
	log       *slog.Logger

	mu        sync.Mutex
	triggered map[string]struct{}
	seenKeys  map[string]struct{}
	budget    map[string]int
	scopes    map[string]*asset.Scope
}

func NewGraph(inner *asset.Graph, store asset.Store, projects asset.ProjectStore, submitter JobSubmitter, cfg Config, log *slog.Logger) *Graph {
	if cfg.FeedbackBudgetPerTask <= 0 {
		cfg.FeedbackBudgetPerTask = 200
	}
	if log == nil {
		log = slog.Default()
	}
	return &Graph{
		inner:     inner,
		store:     store,
		projects:  projects,
		submitter: submitter,
		cfg:       cfg,
		log:       log,
		triggered: map[string]struct{}{},
		seenKeys:  map[string]struct{}{},
		budget:    map[string]int{},
		scopes:    map[string]*asset.Scope{},
	}
}

func (g *Graph) Ingest(ctx context.Context, projectID, taskID string, f asset.Finding) (*asset.Asset, error) {
	isNew := false
	if value, err := asset.Normalize(f.Type, f.Value); err == nil {
		isNew = g.markNew(ctx, projectID, asset.ID(projectID, f.Type, value))
	}
	a, err := g.inner.Ingest(ctx, projectID, taskID, f)
	if err != nil {
		return a, err
	}
	if isNew {
		g.trigger(ctx, projectID, taskID, a)
	}
	return a, nil
}

func (g *Graph) markNew(ctx context.Context, projectID, id string) bool {
	if qs, ok := g.store.(asset.QueryStore); ok {
		if _, err := qs.GetAsset(ctx, id); err == nil {
			return false
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, done := g.triggered[id]; done {
		return false
	}
	g.triggered[id] = struct{}{}
	return true
}

func (g *Graph) trigger(ctx context.Context, projectID, taskID string, a *asset.Asset) {
	scope, err := g.scopeFor(ctx, projectID)
	if err != nil {
		g.log.Warn("pipeline scope lookup failed; rules disabled", "project_id", projectID, "err", err)
		return
	}
	var jobs []*task.Job
	for _, rule := range g.cfg.Rules {
		if rule.OnType != a.Type {
			continue
		}
		if scope != nil && !scope.Allows(a.Type, a.Value) {
			continue
		}
		if rule.Match != nil && !rule.Match(a) {
			continue
		}
		key := a.Value
		if rule.Key != nil {
			key = rule.Key(a)
		}
		dedup := rule.Name + "|" + projectID + "|" + key
		g.mu.Lock()
		if _, ok := g.budget[taskID]; !ok {
			g.budget[taskID] = g.cfg.FeedbackBudgetPerTask
		}
		if _, dup := g.seenKeys[dedup]; dup {
			g.mu.Unlock()
			continue
		}
		g.seenKeys[dedup] = struct{}{}
		if g.budget[taskID] <= 0 {
			g.mu.Unlock()
			g.log.Warn("feedback budget exhausted", "task_id", taskID, "rule", rule.Name)
			continue
		}
		g.budget[taskID]--
		g.mu.Unlock()
		if rule.Params == nil {
			continue
		}
		p := rule.Params(a)
		if len(p) == 0 {
			continue
		}
		jobs = append(jobs, &task.Job{Capability: rule.Capability, Params: p})
	}
	if len(jobs) == 0 {
		return
	}
	if err := g.submitter.AppendJobs(ctx, taskID, jobs); err != nil {
		g.log.Warn("append feedback jobs failed", "task_id", taskID, "jobs", len(jobs), "err", err)
	}
}

func (g *Graph) scopeFor(ctx context.Context, projectID string) (*asset.Scope, error) {
	g.mu.Lock()
	if s, ok := g.scopes[projectID]; ok {
		g.mu.Unlock()
		return s, nil
	}
	g.mu.Unlock()
	if g.projects == nil {
		return nil, nil
	}
	p, err := g.projects.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if len(p.ScopeDomains) == 0 && len(p.ScopeCIDRs) == 0 {
		return nil, nil
	}
	scope, err := asset.NewScope(p.ScopeDomains, p.ScopeCIDRs)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	g.scopes[projectID] = scope
	g.mu.Unlock()
	return scope, nil
}
