// Package project owns the project aggregate: scope (domains/CIDRs), egress
// policy, HTTP auth material and the deterministic recon-project derivation the
// MCP/WPS entry points share.
package project

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/platform"
)

// ProjectService manages projects (scope + egress configuration).
type ProjectService struct {
	projects asset.ProjectStore
	// scans guards deletion (rejects while the project has active scans);
	// notify detaches the project's channels on delete. Both optional —
	// minimal test stores skip the guards.
	scans  model.ScanStore
	notify model.NotifyStore
	// audit records scope/egress/auth changes and deletions (批次 5);
	// nil-safe.
	audit *platform.AuditService
	// proxies validates egress_policy.proxy_id references against the pool;
	// nil = format check only.
	proxies *platform.ProxyService
	// cleanup runs only after a successful atomic delete. The composition root
	// can use it to remove non-database artifacts such as screenshots.
	cleanup func(context.Context, string)
	// onProjectChange wakes realtime scope subscribers after a committed
	// project mutation. Nil-safe; must be fast.
	onProjectChange func(projectID string)
}

type atomicProjectDeleteStore interface {
	DeleteProjectAtomic(ctx context.Context, id string) error
}

// WithDeleteGuards wires the stores the delete path needs.
func (s *ProjectService) WithDeleteGuards(scans model.ScanStore, notify model.NotifyStore) *ProjectService {
	s.scans = scans
	s.notify = notify
	return s
}

// WithAudit wires the audit recorder for scope/egress/auth changes and
// deletions (批次 5).
func (s *ProjectService) WithAudit(a *platform.AuditService) *ProjectService {
	s.audit = a
	return s
}

// WithProxies wires the proxy-pool service for egress_policy.proxy_id
// validation (nil = references are format-checked only).
func (s *ProjectService) WithProxies(p *platform.ProxyService) *ProjectService {
	s.proxies = p
	return s
}

// WithOnProjectChange registers a best-effort post-commit notification hook
// (the realtime hub). It runs synchronously and must be fast.
func (s *ProjectService) WithOnProjectChange(fn func(projectID string)) *ProjectService {
	s.onProjectChange = fn
	return s
}

func (s *ProjectService) notifyProjectChange(projectID string) {
	if s.onProjectChange != nil {
		s.onProjectChange(projectID)
	}
}

// WithDeleteCleanup registers cleanup for artifacts outside the DB transaction
// (for example, <data>/screenshots/<project-id>). It runs synchronously only
// after the database delete commits, never on a rejected/active project.
func (s *ProjectService) WithDeleteCleanup(cleanup func(context.Context, string)) *ProjectService {
	s.cleanup = cleanup
	return s
}

// NewProjectService builds a ProjectService.
func NewProjectService(p asset.ProjectStore) *ProjectService { return &ProjectService{projects: p} }

// CreateProjectRequest is the payload for project creation.
type CreateProjectRequest struct {
	Name         string         `json:"name"`
	Group        string         `json:"group,omitempty"`
	ScopeDomains []string       `json:"scope_domains"`
	ScopeCIDRs   []string       `json:"scope_cidrs"`
	EgressPolicy map[string]any `json:"egress_policy"`
	// Auth is the optional HTTP auth material (headers/cookies) applied to
	// web-facing scans of this project.
	Auth map[string]any `json:"auth,omitempty"`
}

// Create makes a new project.
func (s *ProjectService) Create(ctx context.Context, req CreateProjectRequest) (*asset.Project, error) {
	if req.Name == "" {
		return nil, contract.Invalid("project name is required")
	}
	if _, err := merger.NewScope(req.ScopeDomains, req.ScopeCIDRs); err != nil {
		return nil, contract.Invalid(err.Error())
	}
	if err := validateEgress(ctx, req.EgressPolicy, s.proxies); err != nil {
		return nil, err
	}
	p := &asset.Project{
		ID:           "proj_" + uuid.NewString(),
		Name:         req.Name,
		ScopeDomains: req.ScopeDomains,
		ScopeCIDRs:   req.ScopeCIDRs,
		EgressPolicy: req.EgressPolicy,
		CreatedAt:    time.Now().UTC(),
	}
	if auth, err := ValidateAuth(req.Auth); err != nil {
		return nil, err
	} else if auth != nil {
		p.Config = map[string]any{"auth": auth}
	}
	if group := strings.TrimSpace(req.Group); group != "" {
		if len(group) > 80 {
			return nil, contract.Invalid("group name exceeds 80 characters")
		}
		if p.Config == nil {
			p.Config = map[string]any{}
		}
		p.Group = group
		p.Config["group"] = group
	}
	if err := s.projects.CreateProject(ctx, p); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionProjectCreated, "project", p.ID, p.Name)
	s.notifyProjectChange(p.ID)
	return p, nil
}

// Get returns a project by full id or seq.
func (s *ProjectService) Get(ctx context.Context, id string) (*asset.Project, error) {
	return contract.ResolveProjectRef(ctx, s.projects, id)
}

// ResolveID maps the public addressing form (plain seq "1" or the full id)
// onto the internal project id — for plumbing that filters by the raw id
// (asset queries, MCP filters). An empty ref resolves to the empty id.
func (s *ProjectService) ResolveID(ctx context.Context, idOrSeq string) (string, error) {
	if idOrSeq == "" {
		return "", nil
	}
	p, err := contract.ResolveProjectRef(ctx, s.projects, idOrSeq)
	if err != nil {
		return "", err
	}
	return p.ID, nil
}

// List returns all projects.
func (s *ProjectService) List(ctx context.Context) ([]*asset.Project, error) {
	return s.projects.ListProjects(ctx)
}

// egressSummary renders a compact, value-light summary of an egress change
// for the audit detail: booleans and list lengths only, no CIDR payloads.
func egressSummary(egress map[string]any) string {
	parts := make([]string, 0, len(egress))
	for _, k := range []string{"deny_private", "deny_metadata", "proxy_id"} {
		if v, ok := egress[k]; ok {
			parts = append(parts, fmt.Sprintf("%s=%v", k, v))
		}
	}
	for _, k := range []string{"allow_cidrs", "deny_cidrs"} {
		if list, ok := egress[k].([]any); ok {
			parts = append(parts, fmt.Sprintf("%s=%d", k, len(list)))
		}
	}
	return strings.Join(parts, " ")
}

// Delete removes a project and everything it owns — assets, edges,
// endpoints, scans and their records, schedules, policies (storage cascade).
// Notification channels bound to the project are detached (they become
// global) rather than destroyed, so no credentials are lost. Rejected with a
// 409 while any of the project's scans is still active: workers would write
// into deleted rows.
func (s *ProjectService) Delete(ctx context.Context, ref string) error {
	p, err := contract.ResolveProjectRef(ctx, s.projects, ref)
	if err != nil {
		return err
	}
	if atomic, ok := s.projects.(atomicProjectDeleteStore); ok {
		if err := atomic.DeleteProjectAtomic(ctx, p.ID); err != nil {
			return err
		}
		if s.cleanup != nil {
			s.cleanup(context.WithoutCancel(ctx), p.ID)
		}
		s.audit.Record(ctx, audit.ActionProjectDeleted, "project", p.ID, p.Name)
		s.notifyProjectChange(p.ID)
		return nil
	}
	// Lightweight alternative stores used by embedders/tests may not expose the
	// transactional method; retain the old guarded flow for those stores.
	if s.scans != nil {
		active, err := s.scans.ListActiveScans(ctx)
		if err != nil {
			return err
		}
		for _, sc := range active {
			if sc.ProjectID == p.ID {
				return fmt.Errorf("%w: project has an active scan (seq %d, %s); cancel it first", model.ErrInvalidState, sc.Seq, sc.Pipeline)
			}
		}
	}
	if s.notify != nil {
		if err := s.notify.DetachChannelProject(ctx, p.ID); err != nil {
			return err
		}
	}
	if err := s.projects.DeleteProject(ctx, p.ID); err != nil {
		return err
	}
	if s.cleanup != nil {
		s.cleanup(context.WithoutCancel(ctx), p.ID)
	}
	s.audit.Record(ctx, audit.ActionProjectDeleted, "project", p.ID, p.Name)
	s.notifyProjectChange(p.ID)
	return nil
}

// UpdateScope replaces a project's scope.
func (s *ProjectService) UpdateScope(ctx context.Context, id string, domains, cidrs []string) (*asset.Project, error) {
	if _, err := merger.NewScope(domains, cidrs); err != nil {
		return nil, contract.Invalid(err.Error())
	}
	p, err := contract.ResolveProjectRef(ctx, s.projects, id)
	if err != nil {
		return nil, err
	}
	if err := s.projects.UpdateProjectScope(ctx, p.ID, domains, cidrs); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionScopeUpdated, "project", p.ID,
		fmt.Sprintf("domains=%d cidrs=%d", len(domains), len(cidrs)))
	s.notifyProjectChange(p.ID)
	return s.projects.GetProject(ctx, p.ID)
}

// UpdateGroup moves a project to an ARL-style parent group. The value lives in
// the existing project config, so no schema or auth material changes are needed.
func (s *ProjectService) UpdateGroup(ctx context.Context, id, group string) (*asset.Project, error) {
	group = strings.TrimSpace(group)
	if len(group) > 80 {
		return nil, contract.Invalid("group name exceeds 80 characters")
	}
	p, err := contract.ResolveProjectRef(ctx, s.projects, id)
	if err != nil {
		return nil, err
	}
	if p.Config == nil {
		p.Config = map[string]any{}
	}
	if group == "" {
		delete(p.Config, "group")
	} else {
		p.Config["group"] = group
	}
	if err := s.projects.UpdateProjectConfig(ctx, p.ID, p.Config); err != nil {
		return nil, err
	}
	p.Group = group
	s.audit.Record(ctx, "project_group_updated", "project", p.ID, group)
	s.notifyProjectChange(p.ID)
	return p, nil
}

// UpdateEgress replaces a project's egress policy (deny_private /
// deny_metadata / proxy_id / allow_cidrs / deny_cidrs).
func (s *ProjectService) UpdateEgress(ctx context.Context, id string, egress map[string]any) (*asset.Project, error) {
	if err := validateEgress(ctx, egress, s.proxies); err != nil {
		return nil, err
	}
	p, err := contract.ResolveProjectRef(ctx, s.projects, id)
	if err != nil {
		return nil, err
	}
	if err := s.projects.UpdateProjectEgress(ctx, p.ID, egress); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionEgressUpdated, "project", p.ID, egressSummary(egress))
	s.notifyProjectChange(p.ID)
	return s.projects.GetProject(ctx, p.ID)
}

// UpdateAuth replaces the project's HTTP auth material (headers + cookies)
// applied to web-facing scans (http_probe / crawl / vuln_scan). An empty or nil
// auth clears the block.
func (s *ProjectService) UpdateAuth(ctx context.Context, id string, auth map[string]any) (*asset.Project, error) {
	clean, err := ValidateAuth(auth)
	if err != nil {
		return nil, err
	}
	p, err := contract.ResolveProjectRef(ctx, s.projects, id)
	if err != nil {
		return nil, err
	}
	cfg := make(map[string]any, len(p.Config))
	for k, v := range p.Config {
		cfg[k] = v
	}
	if clean == nil {
		delete(cfg, "auth")
	} else {
		cfg["auth"] = clean
	}
	if err := s.projects.UpdateProjectConfig(ctx, p.ID, cfg); err != nil {
		return nil, err
	}
	detail := "cleared"
	if clean != nil {
		hdrs, _ := clean["headers"].(map[string]any)
		detail = fmt.Sprintf("headers=%d", len(hdrs))
	}
	s.audit.Record(ctx, audit.ActionAuthUpdated, "project", p.ID, detail)
	s.notifyProjectChange(p.ID)
	return s.projects.GetProject(ctx, p.ID)
}

// validateAuth checks the auth payload shape and returns a normalized copy:
// an optional `headers` object (string→string, keys trimmed, empties dropped)
// and an optional `cookies` string (a raw Cookie header value).
func ValidateAuth(auth map[string]any) (map[string]any, error) {
	if auth == nil {
		return nil, nil
	}
	out := map[string]any{}
	for k, v := range auth {
		switch k {
		case "headers":
			m, ok := v.(map[string]any)
			if !ok {
				return nil, contract.Invalid("auth.headers must be an object of string values")
			}
			headers := map[string]any{}
			for hk, hv := range m {
				sv, ok := hv.(string)
				if !ok {
					return nil, contract.Invalid("auth.headers." + strings.TrimSpace(hk) + " must be a string")
				}
				hk = strings.TrimSpace(hk)
				sv = strings.TrimSpace(sv)
				if hk == "" || sv == "" {
					continue
				}
				headers[hk] = sv
			}
			if len(headers) > 0 {
				out["headers"] = headers
			}
		case "cookies":
			sv, ok := v.(string)
			if !ok {
				return nil, contract.Invalid("auth.cookies must be a string")
			}
			if sv = strings.TrimSpace(sv); sv != "" {
				out["cookies"] = sv
			}
		default:
			return nil, contract.Invalid("auth: unknown key " + k)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// validateEgress checks the known keys, that CIDR lists parse, and that
// proxy_id references a real pool entry ("" = platform default, "direct" =
// explicit direct egress).
func validateEgress(ctx context.Context, egress map[string]any, proxies *platform.ProxyService) error {
	if egress == nil {
		return nil
	}
	for k := range egress {
		switch k {
		case "deny_private", "deny_metadata":
			if _, ok := egress[k].(bool); !ok {
				return contract.Invalid("egress." + k + " must be a boolean")
			}
		case "proxy_id":
			v, ok := egress[k].(string)
			if !ok {
				return contract.Invalid("egress.proxy_id must be a string")
			}
			if err := platform.ValidateProxyID(ctx, proxies, v); err != nil {
				return err
			}
		case "allow_cidrs", "deny_cidrs":
			for _, raw := range contract.StringSliceOf(egress[k]) {
				if _, err := netip.ParsePrefix(raw); err != nil {
					return contract.Invalid("egress." + k + ": invalid CIDR " + raw)
				}
			}
		default:
			return contract.Invalid("egress: unknown key " + k)
		}
	}
	return nil
}
