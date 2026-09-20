package exec

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/reduce"
)

// Runner executes a job's decoded inputs and emits findings.
type Runner func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error

// OutputStore persists strongly typed stage output records consumed by
// downstream stages.
type OutputStore interface {
	AppendStageOutput(ctx context.Context, o *model.StageOutput) (int64, error)
}

// Executor adapts a Runner to model.Executor.
type Executor struct {
	capability string
	outputs    OutputStore
	run        Runner
}

// Capability returns the capability name.
func (e *Executor) Capability() string { return e.capability }

// WithOutputs enables stage output recording (downstream materialization).
func (e *Executor) WithOutputs(o OutputStore) *Executor { e.outputs = o; return e }

// Execute decodes the job inputs and runs the capability.
func (e *Executor) Execute(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
	var records []json.RawMessage
	if err := json.Unmarshal(job.Inputs, &records); err != nil {
		return fmt.Errorf("decode job inputs: %w", err)
	}
	return e.run(ctx, job, records, emit)
}

// sink returns a capability-style callback that records the typed output record
// (for downstream stages) and reduces the result into findings.
func (e *Executor) sink(ctx context.Context, job *model.Job, capName string, emit model.EmitFunc) (func(result any) error, error) {
	red, ok := reduce.For(capName)
	if !ok {
		return nil, fmt.Errorf("no reducer registered for capability %q", capName)
	}
	return func(result any) error {
		if e.outputs != nil {
			if rec, ok := toRecord(capName, result); ok {
				if _, err := e.outputs.AppendStageOutput(ctx, &model.StageOutput{
					StageID:   job.StageID,
					ScanID:    job.ScanID,
					Record:    rec,
					CreatedAt: time.Now(),
				}); err != nil {
					return err
				}
			}
		}
		for _, f := range red(result) {
			if err := emit(ctx, f); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

func decode[T any](records []json.RawMessage) ([]T, error) {
	out := make([]T, 0, len(records))
	for _, raw := range records {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Resolve builds an Executor for the resolve capability.
func Resolve(r capability.DomainResolver, base capability.ResolveQuery) *Executor {
	e := &Executor{capability: "resolve"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		names, err := decode[model.ResolveName](records)
		if err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "resolve", emit)
		if err != nil {
			return err
		}
		q := base
		q.Names = q.Names[:0]
		for _, n := range names {
			if n.Name != "" {
				q.Names = append(q.Names, n.Name)
			}
		}
		return r.Resolve(ctx, q, func(res capability.ResolveResult) error { return em(res) })
	}
	return e
}

// Subdomain builds an Executor for the subdomain capability.
func Subdomain(en capability.SubdomainEnumerator, base capability.SubdomainQuery) *Executor {
	e := &Executor{capability: "subdomain"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.Target](records)
		if err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "subdomain", emit)
		if err != nil {
			return err
		}
		for _, t := range targets {
			q := base
			q.Domain = t.Value
			if err := en.Enumerate(ctx, q, func(s capability.Subdomain) error { return em(s) }); err != nil {
				return err
			}
		}
		return nil
	}
	return e
}

// Port builds an Executor for the port_scan capability.
func Port(s capability.PortScanner, base capability.PortScanQuery) *Executor {
	e := &Executor{capability: "port_scan"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.PortTarget](records)
		if err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "port_scan", emit)
		if err != nil {
			return err
		}
		q := base
		q.Targets = q.Targets[:0]
		for _, t := range targets {
			if t.Host != "" {
				q.Targets = append(q.Targets, t.Host)
			}
		}
		return s.Scan(ctx, q, func(res capability.PortResult) error { return em(res) })
	}
	return e
}

// HTTP builds an Executor for the http_probe capability.
func HTTP(p capability.HTTPProber, base capability.ProbeQuery) *Executor {
	e := &Executor{capability: "http_probe"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.ProbeTarget](records)
		if err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "http_probe", emit)
		if err != nil {
			return err
		}
		q := base
		q.Targets = q.Targets[:0]
		for _, t := range targets {
			if t.URL != "" {
				q.Targets = append(q.Targets, t.URL)
			}
		}
		return p.Probe(ctx, q, func(res capability.ProbeResult) error { return em(res) })
	}
	return e
}

// TLS builds an Executor for the tls_inspect capability.
func TLS(ti capability.TLSInspector, base capability.TLSQuery) *Executor {
	e := &Executor{capability: "tls_inspect"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		hosts, err := decode[model.TLSHost](records)
		if err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "tls_inspect", emit)
		if err != nil {
			return err
		}
		q := base
		q.Hosts = q.Hosts[:0]
		for _, h := range hosts {
			if h.Host == "" {
				continue
			}
			if h.Port > 0 {
				q.Hosts = append(q.Hosts, fmt.Sprintf("%s:%d", h.Host, h.Port))
			} else {
				q.Hosts = append(q.Hosts, h.Host)
			}
		}
		return ti.Inspect(ctx, q, func(res capability.TLSResult) error { return em(res) })
	}
	return e
}
