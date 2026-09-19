package tlsx

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/adapter/params"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

const CapabilityName = "tlsx"

type Executor struct {
	inspector capability.TLSInspector
}

func NewExecutor(inspector capability.TLSInspector) *Executor {
	return &Executor{inspector: inspector}
}

func (e *Executor) Capability() string {
	return CapabilityName
}

type Params struct {
	Hosts      []string `json:"hosts"`
	SNI        string   `json:"sni,omitempty"`
	Mode       string   `json:"mode,omitempty"`
	TimeoutSec int      `json:"timeout_sec,omitempty"`
}

func (e *Executor) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	p, err := params.Decode[Params](job.Params)
	if err != nil {
		return err
	}
	if len(p.Hosts) == 0 {
		return fmt.Errorf("%w: tlsx requires hosts", task.ErrBadRequest)
	}
	hosts := make([]string, 0, len(p.Hosts))
	for _, raw := range p.Hosts {
		h := strings.TrimSpace(raw)
		if h == "" {
			continue
		}
		hosts = append(hosts, h)
	}
	if len(hosts) == 0 {
		return fmt.Errorf("%w: tlsx got no valid hosts", task.ErrBadRequest)
	}
	q := capability.TLSQuery{
		Hosts:   hosts,
		SNI:     p.SNI,
		Mode:    p.Mode,
		Timeout: time.Duration(p.TimeoutSec) * time.Second,
	}
	return e.inspector.Inspect(ctx, q, func(r capability.TLSResult) error {
		return emitTLSResult(ctx, emit, r)
	})
}

func emitTLSResult(ctx context.Context, emit task.EmitFunc, r capability.TLSResult) error {
	if r.CN == "" && len(r.SANs) == 0 {
		return nil
	}
	fp := strings.ToLower(r.FingerprintSHA256)
	if len(fp) != 64 {
		return nil
	}
	hostRef := asset.Ref{Type: asset.TypeSubdomain, Value: r.Host}
	if !strings.Contains(r.Host, ".") {
		hostRef = asset.Ref{Type: asset.TypeIP, Value: r.Host}
	}
	attrs := map[string]any{
		"cn":          r.CN,
		"sans":        r.SANs,
		"issuer_cn":   r.IssuerCN,
		"issuer_dn":   r.IssuerDN,
		"not_before":  r.NotBefore,
		"not_after":   r.NotAfter,
		"tls_version": r.TLSVersion,
		"cipher":      r.Cipher,
		"jarm":        r.JarmHash,
		"ja3":         r.Ja3Hash,
		"expired":     r.Expired,
		"self_signed": r.SelfSigned,
	}
	finding := asset.Finding{
		Type:   asset.TypeCertificate,
		Value:  fp,
		Source: CapabilityName,
		Attrs:  attrs,
		Tags:   []string{"active", "tls"},
		Relations: []asset.FindingRelation{
			{Relation: asset.RelIssuedFor, Target: hostRef},
		},
	}
	return emit(ctx, finding)
}
