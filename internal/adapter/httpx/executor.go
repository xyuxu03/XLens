package httpx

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

const CapabilityName = "httpx"

type Executor struct {
	prober capability.HTTPProber
}

func NewExecutor(prober capability.HTTPProber) *Executor {
	return &Executor{prober: prober}
}

func (e *Executor) Capability() string {
	return CapabilityName
}

type Params struct {
	Targets         []string `json:"targets"`
	Ports           string   `json:"ports,omitempty"`
	TechDetect      bool     `json:"tech_detect,omitempty"`
	FollowRedirects bool     `json:"follow_redirects,omitempty"`
	Threads         int      `json:"threads,omitempty"`
	TimeoutSec      int      `json:"timeout_sec,omitempty"`
}

func (e *Executor) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	p, err := params.Decode[Params](job.Params)
	if err != nil {
		return err
	}
	if len(p.Targets) == 0 {
		return fmt.Errorf("%w: httpx requires targets", task.ErrBadRequest)
	}
	targets := make([]string, 0, len(p.Targets))
	for _, raw := range p.Targets {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		targets = append(targets, t)
	}
	if len(targets) == 0 {
		return fmt.Errorf("%w: httpx got no valid targets", task.ErrBadRequest)
	}
	q := capability.ProbeQuery{
		Targets:         targets,
		Ports:           p.Ports,
		TechDetect:      p.TechDetect,
		CDNDetect:       true,
		FollowRedirects: p.FollowRedirects,
		Threads:         p.Threads,
		Timeout:         time.Duration(p.TimeoutSec) * time.Second,
	}
	return e.prober.Probe(ctx, q, func(r capability.ProbeResult) error {
		return emitProbeResult(ctx, emit, r)
	})
}

func emitProbeResult(ctx context.Context, emit task.EmitFunc, r capability.ProbeResult) error {
	urlValue, err := asset.Normalize(asset.TypeURL, r.URL)
	if err != nil {
		return nil
	}
	var serviceRef *asset.Ref
	if r.HostIP != "" && r.Port != "" {
		ip, err := asset.Normalize(asset.TypeIP, r.HostIP)
		if err == nil {
			serviceValue := fmt.Sprintf("%s/%s/%s", ip, r.Port, r.Scheme)
			service := asset.Finding{
				Type:   asset.TypeService,
				Value:  serviceValue,
				Source: CapabilityName,
				Attrs: map[string]any{
					"title":       r.Title,
					"status_code": r.StatusCode,
					"webserver":   r.WebServer,
				},
				Tags: []string{"active"},
				Relations: []asset.FindingRelation{
					{Relation: asset.RelListensOn, Target: asset.Ref{Type: asset.TypePort, Value: fmt.Sprintf("%s/%s/tcp", ip, r.Port)}},
				},
			}
			if err := emit(ctx, service); err != nil {
				return err
			}
			serviceRef = &asset.Ref{Type: asset.TypeService, Value: serviceValue}
		}
	}
	urlFinding := asset.Finding{
		Type:   asset.TypeURL,
		Value:  urlValue,
		Source: CapabilityName,
		Attrs: map[string]any{
			"title":          r.Title,
			"status_code":    r.StatusCode,
			"content_length": r.ContentLength,
			"webserver":      r.WebServer,
			"response_time":  r.ResponseTime,
			"jarm":           r.JarmHash,
			"favicon":        r.FavIconHash,
		},
		Tags: []string{"active", "http"},
	}
	if serviceRef != nil {
		urlFinding.Relations = []asset.FindingRelation{
			{Relation: asset.RelServedBy, Target: *serviceRef},
		}
	} else if r.Host != "" {
		urlFinding.Relations = []asset.FindingRelation{
			{Relation: asset.RelServedBy, Target: asset.Ref{Type: asset.TypeSubdomain, Value: r.Host}},
		}
	}
	if err := emit(ctx, urlFinding); err != nil {
		return err
	}
	for _, tech := range r.Technologies {
		tv, err := asset.Normalize(asset.TypeTechnology, tech)
		if err != nil {
			continue
		}
		finding := asset.Finding{
			Type:   asset.TypeTechnology,
			Value:  tv,
			Source: CapabilityName,
			Attrs:  map[string]any{"detected_on": urlValue},
			Tags:   []string{"tech"},
			Relations: []asset.FindingRelation{
				{Relation: asset.RelUsesTech, Target: asset.Ref{Type: asset.TypeURL, Value: urlValue}, Reversed: true},
			},
		}
		if err := emit(ctx, finding); err != nil {
			return err
		}
	}
	if r.CDN && r.CDNName != "" {
		cdnValue, err := asset.Normalize(asset.TypeCDN, r.CDNName)
		if err != nil {
			return nil
		}
		var target asset.Ref
		if serviceRef != nil {
			target = *serviceRef
		} else {
			target = asset.Ref{Type: asset.TypeSubdomain, Value: r.Host}
		}
		finding := asset.Finding{
			Type:   asset.TypeCDN,
			Value:  cdnValue,
			Source: CapabilityName,
			Attrs:  map[string]any{"detected_on": urlValue},
			Tags:   []string{"cdn"},
			Relations: []asset.FindingRelation{
				{Relation: asset.RelProtectedBy, Target: target, Reversed: true},
			},
		}
		if err := emit(ctx, finding); err != nil {
			return err
		}
	}
	return nil
}
