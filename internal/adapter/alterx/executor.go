package alterx

import (
	"context"
	"fmt"
	"time"

	"github.com/xyuxu/xlens/internal/adapter/params"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

const CapabilityName = "alterx"

type Executor struct {
	gen      capability.SubdomainGenerator
	resolver capability.DomainResolver
}

func NewExecutor(gen capability.SubdomainGenerator, resolver capability.DomainResolver) *Executor {
	return &Executor{gen: gen, resolver: resolver}
}

func (e *Executor) Capability() string {
	return CapabilityName
}

type Params struct {
	Domains           []string `json:"domains"`
	Root              string   `json:"root"`
	Limit             int      `json:"limit,omitempty"`
	DropWildcard      bool     `json:"drop_wildcard,omitempty"`
	ResolveTimeoutSec int      `json:"resolve_timeout_sec,omitempty"`
}

func (e *Executor) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	p, err := params.Decode[Params](job.Params)
	if err != nil {
		return err
	}
	if len(p.Domains) == 0 {
		return fmt.Errorf("%w: alterx requires sample subdomains", task.ErrBadRequest)
	}
	if p.Root == "" {
		return fmt.Errorf("%w: alterx requires root", task.ErrBadRequest)
	}
	root, err := asset.Normalize(asset.TypeDomain, p.Root)
	if err != nil {
		return fmt.Errorf("%w: alterx invalid root %q", task.ErrBadRequest, p.Root)
	}
	samples := make([]string, 0, len(p.Domains))
	seen := map[string]struct{}{}
	for _, raw := range p.Domains {
		fqdn, err := asset.Normalize(asset.TypeSubdomain, raw)
		if err != nil {
			continue
		}
		if _, dup := seen[fqdn]; dup {
			continue
		}
		seen[fqdn] = struct{}{}
		samples = append(samples, fqdn)
	}
	if len(samples) == 0 {
		return fmt.Errorf("%w: alterx got no valid samples", task.ErrBadRequest)
	}

	candidates := make([]string, 0, 64)
	genErr := e.gen.Generate(ctx, capability.GeneratorQuery{
		Samples: samples,
		Limit:   p.Limit,
	}, func(candidate string) error {
		if _, dup := seen[candidate]; dup {
			return nil
		}
		seen[candidate] = struct{}{}
		candidates = append(candidates, candidate)
		return nil
	})
	if genErr != nil {
		return genErr
	}
	if len(candidates) == 0 {
		return nil
	}
	seenRoot := map[string]struct{}{root: {}}
	for _, s := range samples {
		seenRoot[s] = struct{}{}
	}

	return e.resolver.Resolve(ctx, capability.ResolveQuery{
		Names:        candidates,
		DropWildcard: p.DropWildcard,
		Timeout:      time.Duration(p.ResolveTimeoutSec) * time.Second,
	}, func(r capability.ResolveResult) error {
		if len(r.IPs) == 0 || r.Wildcard {
			return nil
		}
		if _, known := seenRoot[r.Name]; known {
			return nil
		}
		return emit(ctx, asset.Finding{
			Type:   asset.TypeSubdomain,
			Value:  r.Name,
			Source: CapabilityName,
			Attrs:  map[string]any{"verified_ips": r.IPs},
			Tags:   []string{"permutation", "verified"},
			Relations: []asset.FindingRelation{
				{Relation: asset.RelSubdomainOf, Target: asset.Ref{Type: asset.TypeDomain, Value: root}},
			},
		})
	})
}
