package dnsx

import (
	"context"
	"fmt"
	"time"

	"github.com/xyuxu/xlens/internal/adapter/params"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

const CapabilityName = "dnsx"

type Executor struct {
	resolver capability.DomainResolver
}

func NewExecutor(resolver capability.DomainResolver) *Executor {
	return &Executor{resolver: resolver}
}

func (e *Executor) Capability() string {
	return CapabilityName
}

type Params struct {
	Names        []string `json:"names"`
	Types        []string `json:"types,omitempty"`
	DropWildcard bool     `json:"drop_wildcard,omitempty"`
	CDNCheck     bool     `json:"cdn_check,omitempty"`
	Resolvers    []string `json:"resolvers,omitempty"`
	Concurrency  int      `json:"concurrency,omitempty"`
	TimeoutSec   int      `json:"timeout_sec,omitempty"`
}

func (e *Executor) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	p, err := params.Decode[Params](job.Params)
	if err != nil {
		return err
	}
	if len(p.Names) == 0 {
		return fmt.Errorf("%w: dnsx requires names", task.ErrBadRequest)
	}
	names := make([]string, 0, len(p.Names))
	for _, raw := range p.Names {
		if isIP(raw) {
			ip, err := asset.Normalize(asset.TypeIP, raw)
			if err != nil {
				continue
			}
			names = append(names, ip)
			continue
		}
		fqdn, err := asset.Normalize(asset.TypeSubdomain, raw)
		if err != nil {
			continue
		}
		names = append(names, fqdn)
	}
	if len(names) == 0 {
		return fmt.Errorf("%w: dnsx got no valid names", task.ErrBadRequest)
	}
	q := capability.ResolveQuery{
		Names:        names,
		Types:        p.Types,
		DropWildcard: p.DropWildcard,
		CDNCheck:     p.CDNCheck,
		Resolvers:    p.Resolvers,
		Concurrency:  p.Concurrency,
		Timeout:      time.Duration(p.TimeoutSec) * time.Second,
	}
	return e.resolver.Resolve(ctx, q, func(r capability.ResolveResult) error {
		nameIsIP := isIP(r.Name)
		if len(r.IPs) > 0 && !nameIsIP {
			finding := asset.Finding{
				Type:   asset.TypeSubdomain,
				Value:  r.Name,
				Source: CapabilityName,
				Attrs:  map[string]any{"resolved_ips": r.IPs},
				Tags:   []string{"active", "resolved"},
			}
			if err := emit(ctx, finding); err != nil {
				return err
			}
		}
		for _, ip := range r.IPs {
			value, err := asset.Normalize(asset.TypeIP, ip)
			if err != nil {
				continue
			}
			finding := asset.Finding{
				Type:   asset.TypeIP,
				Value:  value,
				Source: CapabilityName,
				Tags:   []string{"active"},
			}
			if r.IsCDN {
				finding.Attrs = map[string]any{"cdn_ip": true, "cdn_name": r.CDNName}
				finding.Tags = append(finding.Tags, "cdn")
			}
			if !nameIsIP {
				finding.Relations = []asset.FindingRelation{
					{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeSubdomain, Value: r.Name}, Reversed: true},
				}
			}
			if err := emit(ctx, finding); err != nil {
				return err
			}
		}
		if r.CNAME != "" {
			cname, err := asset.Normalize(asset.TypeSubdomain, r.CNAME)
			if err == nil {
				finding := asset.Finding{
					Type:   asset.TypeSubdomain,
					Value:  r.Name,
					Source: CapabilityName,
					Attrs:  map[string]any{"cname": cname},
					Tags:   []string{"active"},
					Relations: []asset.FindingRelation{
						{Relation: asset.RelCnamesTo, Target: asset.Ref{Type: asset.TypeSubdomain, Value: cname}},
					},
				}
				if err := emit(ctx, finding); err != nil {
					return err
				}
			}
		}
		for _, ptr := range r.PTRs {
			pn, err := asset.Normalize(asset.TypeSubdomain, ptr)
			if err != nil {
				continue
			}
			finding := asset.Finding{
				Type:   asset.TypeSubdomain,
				Value:  pn,
				Source: CapabilityName,
				Attrs:  map[string]any{"ptr_for": r.Name},
				Tags:   []string{"active", "ptr"},
				Relations: []asset.FindingRelation{
					{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeIP, Value: r.Name}},
				},
			}
			if err := emit(ctx, finding); err != nil {
				return err
			}
		}
		return nil
	})
}
