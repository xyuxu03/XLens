package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/task"
)

var (
	ErrBadRequest  = errors.New("bad request")
	ErrNotFound    = errors.New("not found")
	ErrOutOfScope  = errors.New("target out of project scope")
	ErrUnavailable = errors.New("capability unavailable")
)

type TaskEngine interface {
	SubmitTask(ctx context.Context, t *task.Task, jobs []*task.Job) error
	CancelTask(ctx context.Context, taskID string) error
	Wait(ctx context.Context, taskID string) error
	Registered() []string
}

type Service struct {
	projects    asset.ProjectStore
	assets      asset.Store
	query       asset.QueryStore
	tasks       task.Store
	engine      TaskEngine
	bus         *event.Bus
	log         *slog.Logger
	caps        map[string]capabilityValidator
	recipes     map[string]Recipe
	mu          sync.Mutex
	oob         capability.OOBDetector
	oobSessions map[string]*oobEntry
	oobTTLConf  time.Duration
}

type Recipe struct {
	Name        string
	Description string
	Build       func(p map[string]any) ([]*task.Job, error)
}

func New(projects asset.ProjectStore, assets asset.Store, tasks task.Store,
	engine TaskEngine, bus *event.Bus, log *slog.Logger,
) (*Service, error) {
	if log == nil {
		log = slog.Default()
	}
	s := &Service{
		projects: projects,
		assets:   assets,
		tasks:    tasks,
		engine:   engine,
		bus:      bus,
		log:      log,
		caps:     defaultCapabilities(),
	}
	qs, ok := assets.(asset.QueryStore)
	if !ok {
		return nil, fmt.Errorf("asset store does not support queries")
	}
	s.query = qs
	s.recipes = map[string]Recipe{
		"vuln_scan": {
			Name:        "vuln_scan",
			Description: "漏洞扫描（nuclei 模板，沙箱化执行；OOB 未配置时 oast 模板自动降级）",
			Build: func(p map[string]any) ([]*task.Job, error) {
				targets, err := stringSliceParam(p, "targets")
				if err != nil {
					return nil, err
				}
				jobParams := map[string]any{"targets": targets}
				if v, ok := p["tags"].([]any); ok && len(v) > 0 {
					jobParams["tags"] = v
				} else if v, ok := p["tags"].([]string); ok && len(v) > 0 {
					jobParams["tags"] = v
				}
				if v, ok := p["severities"].([]any); ok && len(v) > 0 {
					jobParams["severities"] = v
				} else if v, ok := p["severities"].([]string); ok && len(v) > 0 {
					jobParams["severities"] = v
				}
				return []*task.Job{
					{Capability: "nuclei", Params: jobParams},
				}, nil
			},
		},
		"web_crawl": {
			Name:        "web_crawl",
			Description: "Web 爬取（katana standard 引擎，纯 Go 无浏览器）",
			Build: func(p map[string]any) ([]*task.Job, error) {
				url, _ := p["url"].(string)
				if url == "" {
					return nil, fmt.Errorf("%w: web_crawl requires url", ErrBadRequest)
				}
				if _, err := asset.Normalize(asset.TypeURL, url); err != nil {
					return nil, fmt.Errorf("%w: web_crawl invalid url %q", ErrBadRequest, url)
				}
				jobParams := map[string]any{"url": url}
				if d, ok := p["depth"].(float64); ok && d > 0 {
					jobParams["depth"] = int(d)
				}
				return []*task.Job{
					{Capability: "katana", Params: jobParams},
				}, nil
			},
		},
		"port_scan": {
			Name:        "port_scan",
			Description: "主动端口扫描（naabu connect 模式，入参 IP/CIDR/主机；大网段自动分片）",
			Build: func(p map[string]any) ([]*task.Job, error) {
				targets, err := stringSliceParam(p, "targets")
				if err != nil {
					return nil, err
				}
				var jobs []*task.Job
				var batch []string
				flush := func() {
					if len(batch) > 0 {
						jobs = append(jobs, &task.Job{Capability: "naabu", Params: map[string]any{"targets": append([]string{}, batch...)}})
						batch = batch[:0]
					}
				}
				for _, raw := range targets {
					if shards, ok := shardCIDR(raw); ok && len(shards) > 1 {
						for _, s := range shards {
							batch = append(batch, s)
							if len(batch) >= 4 {
								flush()
							}
						}
						continue
					}
					batch = append(batch, raw)
					if len(batch) >= 4 {
						flush()
					}
				}
				flush()
				return jobs, nil
			},
		},
		"passive_recon": {
			Name:        "passive_recon",
			Description: "被动情报链路：subfinder→dnsx→httpx→tlsx + TLS SAN 反哺",
			Build: func(p map[string]any) ([]*task.Job, error) {
				domain, _ := p["domain"].(string)
				if domain == "" {
					return nil, fmt.Errorf("%w: passive_recon requires domain", ErrBadRequest)
				}
				d, err := asset.Normalize(asset.TypeDomain, domain)
				if err != nil {
					return nil, fmt.Errorf("%w: invalid domain %q", ErrBadRequest, domain)
				}
				return []*task.Job{
					{Capability: "subfinder", Params: map[string]any{"domain": d}},
					{Capability: "dnsx", Params: map[string]any{"names": []string{d}, "cdn_check": true}},
				}, nil
			},
		},
	}
	return s, nil
}

func (s *Service) Capabilities() []string {
	return s.engine.Registered()
}

func (s *Service) Recipes() []Recipe {
	out := make([]Recipe, 0, len(s.recipes))
	for _, r := range s.recipes {
		out = append(out, r)
	}
	return out
}

func (s *Service) CreateProject(ctx context.Context, name string, scopeDomains, scopeCIDRs []string) (*asset.Project, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("%w: project name required", ErrBadRequest)
	}
	scope, err := asset.NewScope(scopeDomains, scopeCIDRs)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid scope: %w", ErrBadRequest, err)
	}
	p := &asset.Project{
		ID:           uuid.NewString(),
		Name:         strings.TrimSpace(name),
		ScopeDomains: scope.Domains,
		ScopeCIDRs:   scope.CIDRsString(),
		CreatedAt:    time.Now(),
	}
	if err := s.projects.CreateProject(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Service) GetProject(ctx context.Context, id string) (*asset.Project, error) {
	return s.projects.GetProject(ctx, id)
}

func (s *Service) ListProjects(ctx context.Context) ([]*asset.Project, error) {
	return s.projects.ListProjects(ctx)
}

type CreateTaskRequest struct {
	ProjectID  string
	Recipe     string
	Capability string
	Params     map[string]any
	WaitSec    int
}

func (s *Service) CreateTask(ctx context.Context, req CreateTaskRequest) (*task.Task, error) {
	if req.ProjectID == "" {
		return nil, fmt.Errorf("%w: project_id required", ErrBadRequest)
	}
	project, err := s.projects.GetProject(ctx, req.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("%w: project not found", ErrNotFound)
	}
	scope, err := asset.NewScope(project.ScopeDomains, project.ScopeCIDRs)
	if err != nil {
		return nil, fmt.Errorf("%w: project scope invalid", ErrBadRequest)
	}

	var jobs []*task.Job
	kind := ""
	if req.Recipe != "" {
		recipe, ok := s.recipes[req.Recipe]
		if !ok {
			return nil, fmt.Errorf("%w: unknown recipe %q", ErrBadRequest, req.Recipe)
		}
		jobs, err = recipe.Build(req.Params)
		if err != nil {
			return nil, err
		}
		kind = "recipe:" + req.Recipe
		for _, j := range jobs {
			if err := s.validateJob(j, scope); err != nil {
				return nil, err
			}
		}
	} else if req.Capability != "" {
		job := &task.Job{Capability: req.Capability, Params: req.Params}
		if err := s.validateJob(job, scope); err != nil {
			return nil, err
		}
		jobs = []*task.Job{job}
		kind = "capability:" + req.Capability
	} else {
		return nil, fmt.Errorf("%w: recipe or capability required", ErrBadRequest)
	}

	t := &task.Task{
		ProjectID: req.ProjectID,
		Kind:      kind,
		Params:    req.Params,
	}
	if err := s.engine.SubmitTask(ctx, t, jobs); err != nil {
		return nil, err
	}
	if req.WaitSec > 0 {
		waitCtx, cancel := context.WithTimeout(ctx, time.Duration(req.WaitSec)*time.Second)
		defer cancel()
		_ = s.engine.Wait(waitCtx, t.ID)
	}
	return t, nil
}

func (s *Service) GetTask(ctx context.Context, id string) (*task.Task, error) {
	t, err := s.tasks.GetTask(ctx, id)
	if err != nil {
		return nil, ErrNotFound
	}
	return t, nil
}

func (s *Service) ListTasks(ctx context.Context, projectID string) ([]*task.Task, error) {
	return s.tasks.ListTasksByProject(ctx, projectID, 200)
}

func (s *Service) CancelTask(ctx context.Context, id string) (*task.Task, error) {
	if err := s.engine.CancelTask(ctx, id); err != nil {
		return nil, ErrNotFound
	}
	return s.tasks.GetTask(ctx, id)
}

func (s *Service) TaskResults(ctx context.Context, taskID string) ([]*asset.Asset, error) {
	_, err := s.tasks.GetTask(ctx, taskID)
	if err != nil {
		return nil, ErrNotFound
	}
	return s.query.ListAssets(ctx, asset.AssetQuery{TaskID: taskID, Limit: 1000})
}

func (s *Service) QueryAssets(ctx context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	return s.query.ListAssets(ctx, q)
}

func (s *Service) GetAsset(ctx context.Context, id string) (*asset.Asset, error) {
	a, err := s.query.GetAsset(ctx, id)
	if err != nil {
		return nil, ErrNotFound
	}
	return a, nil
}

func (s *Service) AssetGraph(ctx context.Context, id string) ([]*asset.Edge, []*asset.Asset, error) {
	return s.query.ListAssetEdges(ctx, id)
}

func (s *Service) SubscribeEvents(taskID string) *event.Subscription {
	return s.bus.Subscribe(taskID)
}

type capabilityValidator func(p map[string]any, scope *asset.Scope) error

func defaultCapabilities() map[string]capabilityValidator {
	return map[string]capabilityValidator{
		"subfinder": validateDomainParam,
		"dnsx":      validateNamesParam("names"),
		"httpx":     validateHostListParam("targets"),
		"tlsx":      validateHostListParam("hosts"),
		"alterx":    validateAlterx,
		"naabu":     validateHostListParam("targets"),
		"asn":       validateHostListParam("ips"),
		"nuclei":    validateHostListParam("targets"),
		"katana":    validateKatanaParam,
	}
}

func (s *Service) validateJob(j *task.Job, scope *asset.Scope) error {
	validate, ok := s.caps[j.Capability]
	if !ok {
		if _, registered := containsStr(s.engine.Registered(), j.Capability); !registered {
			return fmt.Errorf("%w: unknown capability %q", ErrBadRequest, j.Capability)
		}
		return nil
	}
	return validate(j.Params, scope)
}

func containsStr(list []string, v string) (int, bool) {
	for i, x := range list {
		if x == v {
			return i, true
		}
	}
	return 0, false
}

func validateDomainParam(p map[string]any, scope *asset.Scope) error {
	domain, _ := p["domain"].(string)
	if domain == "" {
		return fmt.Errorf("%w: domain required", ErrBadRequest)
	}
	d, err := asset.Normalize(asset.TypeDomain, domain)
	if err != nil {
		return fmt.Errorf("%w: invalid domain %q", ErrBadRequest, domain)
	}
	if !scope.AllowsDomain(d) {
		return fmt.Errorf("%w: %s", ErrOutOfScope, d)
	}
	return nil
}

func validateNamesParam(key string) capabilityValidator {
	return func(p map[string]any, scope *asset.Scope) error {
		names, err := stringSliceParam(p, key)
		if err != nil {
			return err
		}
		for _, raw := range names {
			if !targetInScope(raw, scope) {
				return fmt.Errorf("%w: %s", ErrOutOfScope, raw)
			}
		}
		return nil
	}
}

func validateHostListParam(key string) capabilityValidator {
	return func(p map[string]any, scope *asset.Scope) error {
		targets, err := stringSliceParam(p, key)
		if err != nil {
			return err
		}
		for _, raw := range targets {
			host := extractHost(raw)
			if host == "" {
				return fmt.Errorf("%w: invalid target %q", ErrBadRequest, raw)
			}
			if !targetInScope(host, scope) {
				return fmt.Errorf("%w: %s", ErrOutOfScope, host)
			}
		}
		return nil
	}
}

func validateKatanaParam(p map[string]any, scope *asset.Scope) error {
	if p == nil {
		return fmt.Errorf("%w: url required", ErrBadRequest)
	}
	raw, _ := p["url"].(string)
	if raw == "" {
		return fmt.Errorf("%w: url required", ErrBadRequest)
	}
	if _, err := asset.Normalize(asset.TypeURL, raw); err != nil {
		return fmt.Errorf("%w: invalid url %q", ErrBadRequest, raw)
	}
	if !targetInScope(raw, scope) {
		return fmt.Errorf("%w: %s", ErrOutOfScope, raw)
	}
	return nil
}

func validateAlterx(p map[string]any, scope *asset.Scope) error {
	domains, err := stringSliceParam(p, "domains")
	if err != nil {
		return err
	}
	for _, d := range domains {
		if _, err := asset.Normalize(asset.TypeSubdomain, d); err != nil {
			return fmt.Errorf("%w: invalid sample %q", ErrBadRequest, d)
		}
		if !targetInScope(d, scope) {
			return fmt.Errorf("%w: %s", ErrOutOfScope, d)
		}
	}
	root, _ := p["root"].(string)
	r, err := asset.Normalize(asset.TypeDomain, root)
	if err != nil {
		return fmt.Errorf("%w: root required", ErrBadRequest)
	}
	if !scope.AllowsDomain(r) {
		return fmt.Errorf("%w: %s", ErrOutOfScope, r)
	}
	return nil
}

func stringSliceParam(p map[string]any, key string) ([]string, error) {
	if p == nil {
		return nil, fmt.Errorf("%w: %s required", ErrBadRequest, key)
	}
	raw, ok := p[key]
	if !ok {
		return nil, fmt.Errorf("%w: %s required", ErrBadRequest, key)
	}
	switch v := raw.(type) {
	case []string:
		if len(v) == 0 {
			return nil, fmt.Errorf("%w: %s must not be empty", ErrBadRequest, key)
		}
		return v, nil
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, _ := item.(string)
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("%w: %s must not be empty", ErrBadRequest, key)
		}
		return out, nil
	}
	return nil, fmt.Errorf("%w: %s must be a list", ErrBadRequest, key)
}

func extractHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if ip, err := netip.ParseAddr(raw); err == nil {
		return ip.String()
	}
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Hostname()
	}
	if h, _, err := splitHostPort(raw); err == nil {
		return h
	}
	return raw
}

func splitHostPort(raw string) (string, string, error) {
	i := strings.LastIndex(raw, ":")
	if i <= 0 || i == len(raw)-1 {
		return "", "", fmt.Errorf("no port")
	}
	if strings.Count(raw, ":") > 1 && !strings.Contains(raw, "]") {
		return "", "", fmt.Errorf("no port")
	}
	return strings.Trim(raw[:i], "[]"), raw[i+1:], nil
}

func targetInScope(raw string, scope *asset.Scope) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if strings.Contains(raw, "/") {
		if prefix, err := netip.ParsePrefix(raw); err == nil {
			return scope.Allows(asset.TypeCIDR, prefix.Masked().String())
		}
	}
	if ip, err := netip.ParseAddr(raw); err == nil {
		return scope.AllowsIP(ip)
	}
	host := extractHost(raw)
	if host == "" {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return scope.AllowsIP(ip)
	}
	return scope.AllowsDomain(host)
}
