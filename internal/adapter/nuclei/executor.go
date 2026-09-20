package nuclei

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

const CapabilityName = "nuclei"

type Executor struct {
	scanner capability.VulnerabilityScanner
}

func NewExecutor(scanner capability.VulnerabilityScanner) *Executor {
	return &Executor{scanner: scanner}
}

func (e *Executor) Capability() string {
	return CapabilityName
}

type Params struct {
	Targets      []string `json:"targets"`
	Tags         []string `json:"tags,omitempty"`
	Severities   []string `json:"severities,omitempty"`
	TemplateDirs []string `json:"template_dirs,omitempty"`
}

func (e *Executor) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	p, err := params.Decode[Params](job.Params)
	if err != nil {
		return err
	}
	if len(p.Targets) == 0 {
		return fmt.Errorf("%w: nuclei requires targets", task.ErrBadRequest)
	}
	targets := make([]string, 0, len(p.Targets))
	for _, raw := range p.Targets {
		t := strings.TrimSpace(raw)
		if t != "" {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return fmt.Errorf("%w: nuclei got no valid targets", task.ErrBadRequest)
	}
	q := capability.VulnScanQuery{
		Targets:      targets,
		Tags:         p.Tags,
		Severities:   p.Severities,
		TemplateDirs: p.TemplateDirs,
	}
	return e.scanner.Scan(ctx, q, func(r capability.VulnResult) error {
		return emitVulnResult(ctx, emit, r)
	})
}

func emitVulnResult(ctx context.Context, emit task.EmitFunc, r capability.VulnResult) error {
	if r.TemplateID == "" {
		return nil
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = strings.TrimSpace(r.MatchedAt)
	}
	if host == "" {
		return nil
	}
	target, ok := targetRef(host)
	if !ok {
		return nil
	}
	value := strings.ToLower(r.TemplateID) + "@" + strings.ToLower(target.Value)
	finding := asset.Finding{
		Type:   asset.TypeVulnerability,
		Value:  value,
		Source: CapabilityName,
		Attrs: map[string]any{
			"name":       r.Name,
			"severity":   r.Severity,
			"tags":       r.Tags,
			"matched_at": r.MatchedAt,
			"ip":         r.IP,
			"type":       r.Type,
			"curl":       r.CURLCommand,
			"extracted":  r.Extracted,
		},
		Tags: []string{"vuln", r.Severity},
		Relations: []asset.FindingRelation{
			{Relation: asset.RelHasVuln, Target: target, Reversed: true},
		},
	}
	return emit(ctx, finding)
}

func targetRef(host string) (asset.Ref, bool) {
	if strings.Contains(host, "://") {
		if v, err := asset.Normalize(asset.TypeURL, host); err == nil {
			return asset.Ref{Type: asset.TypeURL, Value: v}, true
		}
	}
	if _, err := netip.ParseAddr(host); err == nil {
		if v, err := asset.Normalize(asset.TypeIP, host); err == nil {
			return asset.Ref{Type: asset.TypeIP, Value: v}, true
		}
		return asset.Ref{}, false
	}
	if v, err := asset.Normalize(asset.TypeSubdomain, host); err == nil {
		return asset.Ref{Type: asset.TypeSubdomain, Value: v}, true
	}
	return asset.Ref{}, false
}
