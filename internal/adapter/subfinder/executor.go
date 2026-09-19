package subfinder

import (
	"context"
	"fmt"
	"time"

	"github.com/xyuxu/xlens/internal/adapter/params"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

const CapabilityName = "subfinder"

type Executor struct {
	enum capability.SubdomainEnumerator
}

func NewExecutor(enum capability.SubdomainEnumerator) *Executor {
	return &Executor{enum: enum}
}

func (e *Executor) Capability() string {
	return CapabilityName
}

type Params struct {
	Domain     string   `json:"domain"`
	Sources    []string `json:"sources,omitempty"`
	TimeoutSec int      `json:"timeout_sec,omitempty"`
}

func (e *Executor) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	p, err := params.Decode[Params](job.Params)
	if err != nil {
		return err
	}
	if p.Domain == "" {
		return fmt.Errorf("%w: subfinder requires domain", task.ErrBadRequest)
	}
	domain, err := asset.Normalize(asset.TypeDomain, p.Domain)
	if err != nil {
		return fmt.Errorf("%w: invalid domain %q", task.ErrBadRequest, p.Domain)
	}
	q := capability.SubdomainQuery{
		Domain:  domain,
		Sources: p.Sources,
		Timeout: time.Duration(p.TimeoutSec) * time.Second,
	}
	return e.enum.Enumerate(ctx, q, func(s capability.Subdomain) error {
		return emit(ctx, asset.Finding{
			Type:   asset.TypeSubdomain,
			Value:  s.Host,
			Source: CapabilityName,
			Attrs:  map[string]any{"discovered_via": s.Source},
			Tags:   []string{"passive"},
			Relations: []asset.FindingRelation{
				{Relation: asset.RelSubdomainOf, Target: asset.Ref{Type: asset.TypeDomain, Value: domain}},
			},
		})
	})
}
