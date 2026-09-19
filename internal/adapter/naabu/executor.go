package naabu

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/xyuxu/xlens/internal/adapter/params"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

const CapabilityName = "naabu"

type Executor struct {
	scanner capability.PortScanner
}

func NewExecutor(scanner capability.PortScanner) *Executor {
	return &Executor{scanner: scanner}
}

func (e *Executor) Capability() string {
	return CapabilityName
}

type Params struct {
	Targets  []string `json:"targets"`
	Ports    string   `json:"ports,omitempty"`
	TopPorts string   `json:"top_ports,omitempty"`
	Mode     string   `json:"mode,omitempty"`
}

func (e *Executor) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	p, err := params.Decode[Params](job.Params)
	if err != nil {
		return err
	}
	if len(p.Targets) == 0 {
		return fmt.Errorf("%w: naabu requires targets", task.ErrBadRequest)
	}
	targets := make([]string, 0, len(p.Targets))
	for _, raw := range p.Targets {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if _, err := netip.ParsePrefix(t); err != nil {
			ip, err2 := asset.Normalize(asset.TypeIP, t)
			if err2 != nil {
				fqdn, err3 := asset.Normalize(asset.TypeSubdomain, t)
				if err3 != nil {
					continue
				}
				targets = append(targets, fqdn)
				continue
			}
			t = ip
		}
		targets = append(targets, t)
	}
	if len(targets) == 0 {
		return fmt.Errorf("%w: naabu got no valid targets", task.ErrBadRequest)
	}
	q := capability.PortScanQuery{
		Targets:  targets,
		Ports:    p.Ports,
		TopPorts: p.TopPorts,
		Mode:     p.Mode,
	}
	return e.scanner.Scan(ctx, q, func(r capability.PortResult) error {
		return emitPortResult(ctx, emit, r)
	})
}

func emitPortResult(ctx context.Context, emit task.EmitFunc, r capability.PortResult) error {
	ip, err := asset.Normalize(asset.TypeIP, r.IP)
	if err != nil {
		return nil
	}
	proto := strings.ToLower(r.Proto)
	if proto == "" {
		proto = "tcp"
	}
	if proto != "tcp" && proto != "udp" {
		proto = "tcp"
	}
	value := fmt.Sprintf("%s/%d/%s", ip, r.Port, proto)
	finding := asset.Finding{
		Type:   asset.TypePort,
		Value:  value,
		Source: CapabilityName,
		Tags:   []string{"active", "port"},
		Relations: []asset.FindingRelation{
			{Relation: asset.RelBindsOn, Target: asset.Ref{Type: asset.TypeIP, Value: ip}},
		},
	}
	if r.TLS {
		finding.Tags = append(finding.Tags, "tls")
	}
	return emit(ctx, finding)
}
