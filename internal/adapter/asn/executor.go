package asn

import (
	"context"
	"fmt"
	"sync"

	"github.com/xyuxu/xlens/internal/adapter/params"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

const CapabilityName = "asn"

type Executor struct {
	resolver capability.ASNResolver
}

func NewExecutor(resolver capability.ASNResolver) *Executor {
	return &Executor{resolver: resolver}
}

func (e *Executor) Capability() string {
	return CapabilityName
}

type Params struct {
	IPs []string `json:"ips"`
}

func (e *Executor) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	p, err := params.Decode[Params](job.Params)
	if err != nil {
		return err
	}
	if len(p.IPs) == 0 {
		return fmt.Errorf("%w: asn requires ips", task.ErrBadRequest)
	}
	ips := make([]string, 0, len(p.IPs))
	for _, raw := range p.IPs {
		ip, err := asset.Normalize(asset.TypeIP, raw)
		if err != nil {
			continue
		}
		ips = append(ips, ip)
	}
	if len(ips) == 0 {
		return fmt.Errorf("%w: asn got no valid ips", task.ErrBadRequest)
	}

	var mu sync.Mutex
	enriched := map[uint32]string{}
	for _, ip := range ips {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		record, err := e.resolver.ResolveIP(ctx, ip)
		if err != nil {
			continue
		}
		mu.Lock()
		org, done := enriched[record.ASN]
		mu.Unlock()
		if !done {
			if asnRec, err := e.resolver.ResolveASN(ctx, record.ASN); err == nil && asnRec.Org != "" {
				org = asnRec.Org
			}
			mu.Lock()
			enriched[record.ASN] = org
			mu.Unlock()
		}
		attrs := map[string]any{
			"country":  record.Country,
			"registry": record.Registry,
			"prefixes": record.Prefixes,
		}
		if org != "" {
			attrs["org"] = org
		}
		value := fmt.Sprintf("AS%d", record.ASN)
		finding := asset.Finding{
			Type:   asset.TypeASN,
			Value:  value,
			Source: CapabilityName,
			Attrs:  attrs,
			Tags:   []string{"passive", "asn"},
			Relations: []asset.FindingRelation{
				{Relation: asset.RelAnnouncedBy, Target: asset.Ref{Type: asset.TypeIP, Value: ip}, Reversed: true},
			},
		}
		if err := emit(ctx, finding); err != nil {
			return err
		}
	}
	return nil
}
