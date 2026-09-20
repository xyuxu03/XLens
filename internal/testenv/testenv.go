package testenv

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/pipeline"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

type Exec struct {
	Name string
	Fn   func(ctx context.Context, job *task.Job, emit task.EmitFunc) error
}

func (q *Exec) Capability() string { return q.Name }

func (q *Exec) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	return q.Fn(ctx, job, emit)
}

func stringParamSlice(p map[string]any, key string) []string {
	if p == nil {
		return nil
	}
	switch v := p[key].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

var DefaultExecs = []*Exec{
	{Name: "subfinder", Fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error { return nil }},
	{Name: "dnsx", Fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		for _, name := range stringParamSlice(job.Params, "names") {
			_ = emit(ctx, asset.Finding{Type: asset.TypeSubdomain, Value: name, Source: "dnsx"})
		}
		return nil
	}},
	{Name: "httpx", Fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error { return nil }},
	{Name: "nuclei", Fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error { return nil }},
	{Name: "katana", Fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error { return nil }},
	{Name: "tlsx", Fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error { return nil }},
	{Name: "alterx", Fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error { return nil }},
}

func New(t *testing.T) (*service.Service, *task.Engine, *mem.Store) {
	t.Helper()
	store := mem.New()
	log := slog.New(slog.DiscardHandler)
	ctx := context.Background()
	bus := event.NewBus()
	submitter := &pipeline.LazySubmitter{}
	graph := pipeline.NewGraph(asset.NewGraph(store, log), store, store, submitter,
		pipeline.Config{Rules: pipeline.PassiveRules()}, log)
	engine := task.New(task.Config{DefaultTimeout: 10 * time.Second}, store, graph, bus, log)
	submitter.Set(engine)
	require.NoError(t, engine.Start(ctx))
	for _, ex := range DefaultExecs {
		require.NoError(t, engine.Register(ex))
	}
	svc, err := service.New(store, store, store, engine, bus, log)
	require.NoError(t, err)
	t.Cleanup(func() {
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = engine.Shutdown(sctx)
	})
	return svc, engine, store
}

func NewProject(t *testing.T, svc *service.Service) *asset.Project {
	t.Helper()
	p, err := svc.CreateProject(context.Background(), "proj-"+t.Name(), []string{"scanme.sh"}, nil)
	require.NoError(t, err)
	return p
}
