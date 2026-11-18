package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/enrich/icp"
	"github.com/xyuxu/xlens/internal/service/intel"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// NewAIChatExecutor bridges the AI chat intent router to real platform tools.
// Only the explicit allowlist in chatPrompt is reachable. Mutating tools
// (project/scan/schedule) stay bounded: they reuse the same service layer as
// the console and never expose arbitrary DAGs or raw SQL.
func NewAIChatExecutor(q *intel.QueryService, sc *scan.ScanService, ps *project.ProjectService, icpClient *icp.Client, schedules *orchestration.ScheduleService) ai.ChatExecutor {
	return &aiChatExecutor{queries: q, scans: sc, projects: ps, icp: icpClient, schedules: schedules}
}

type aiChatExecutor struct {
	queries   *intel.QueryService
	scans     *scan.ScanService
	projects  *project.ProjectService
	icp       *icp.Client
	schedules *orchestration.ScheduleService
}

func (e *aiChatExecutor) Execute(ctx context.Context, projectID, name string, args json.RawMessage) (string, error) {
	switch name {
	case "search_assets":
		return e.searchAssets(ctx, projectID, args)
	case "get_asset_overview":
		return e.assetOverview(ctx, projectID)
	case "recon_start":
		return e.reconStart(ctx, projectID, args)
	case "recon_status":
		return e.reconStatus(ctx, projectID, args)
	case "create_project":
		return e.createProject(ctx, projectID, args)
	case "list_projects":
		return e.listProjects(ctx, projectID)
	case "lookup_icp":
		return e.lookupICP(ctx, args)
	case "create_schedule":
		return e.createSchedule(ctx, projectID, args)
	case "list_schedules":
		return e.listSchedules(ctx, projectID)
	case "run_schedule":
		return e.runSchedule(ctx, projectID, args)
	case "set_schedule_enabled":
		return e.setScheduleEnabled(ctx, projectID, args)
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
}

func (e *aiChatExecutor) searchAssets(ctx context.Context, projectID string, raw json.RawMessage) (string, error) {
	var in struct {
		Type   string `json:"type"`
		Search string `json:"search"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	q := asset.AssetQuery{ProjectID: projectID, Search: strings.TrimSpace(in.Search)}
	if in.Type != "" {
		q.Types = []asset.Type{asset.Type(in.Type)}
	}
	total, err := e.queries.CountAssets(ctx, q)
	if err != nil {
		return "", err
	}
	items, err := e.queries.ListAssets(ctx, q)
	if err != nil {
		return "", err
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	type row struct {
		Type   string `json:"type"`
		Value  string `json:"value"`
		Source string `json:"source,omitempty"`
	}
	rows := make([]row, 0, limit)
	for i, a := range items {
		if i >= limit {
			break
		}
		value := ai.RedactText(a.Value)
		if a.Type == asset.TypeSecret {
			value = ai.Redacted
		}
		rows = append(rows, row{Type: string(a.Type), Value: value, Source: ai.RedactText(a.Source)})
	}
	out, _ := json.Marshal(struct {
		Total   int   `json:"total"`
		HasMore bool  `json:"has_more"`
		Items   []row `json:"items"`
	}{Total: total, HasMore: total > len(rows), Items: rows})
	return string(out), nil
}

func (e *aiChatExecutor) assetOverview(ctx context.Context, projectID string) (string, error) {
	counts, err := e.queries.CountAssetsByType(ctx, projectID)
	if err != nil {
		return "", err
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	scope := projectID
	if scope == "" {
		scope = "all"
	}
	out, _ := json.Marshal(map[string]any{"project_id": scope, "asset_counts": counts, "total": total})
	return string(out), nil
}

func (e *aiChatExecutor) reconStart(ctx context.Context, projectID string, raw json.RawMessage) (string, error) {
	var in struct {
		Targets  []string `json:"targets"`
		Strategy string   `json:"strategy"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	if len(in.Targets) == 0 {
		return "", fmt.Errorf("targets is required")
	}
	strategy := strings.ToLower(strings.TrimSpace(in.Strategy))
	if strategy == "" {
		strategy = "full"
	}
	projectID = strings.TrimSpace(projectID)
	createdProject := false
	if projectID == "" {
		derived, created, err := e.projects.EnsureReconProject(ctx, in.Targets)
		if err != nil {
			return "", err
		}
		projectID, createdProject = derived, created
	}
	res, err := e.scans.Create(ctx, scan.CreateScanRequest{
		ProjectID: projectID, Name: "ai-chat", Targets: in.Targets, Strategy: strategy, Preset: "normal",
		// Chat write tools reach this executor only after a human approves the
		// exact target list; that approval is the expansion confirmation.
		Confirm: true,
	})
	if err != nil {
		return "", err
	}
	if res == nil || res.Scan == nil {
		return "", fmt.Errorf("no scan created")
	}
	out, _ := json.Marshal(map[string]any{
		"run_id": res.Scan.ID, "project_id": projectID, "created_project": createdProject,
		"strategy": strategy, "status": res.Scan.Status, "requires_confirmation": res.RequiresConfirmation,
	})
	return string(out), nil
}

func (e *aiChatExecutor) reconStatus(ctx context.Context, projectID string, raw json.RawMessage) (string, error) {
	var in struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	detail, err := e.scans.Get(ctx, strings.TrimSpace(in.RunID))
	if err != nil {
		return "", err
	}
	if detail == nil || detail.Scan == nil {
		return "", fmt.Errorf("scan not found")
	}
	if projectID != "" && detail.ProjectID != projectID {
		return "", fmt.Errorf("%w: scan is outside the chat project", ai.ErrOutOfScope)
	}
	out, _ := json.Marshal(map[string]any{
		"run_id": detail.ID, "status": detail.Status, "progress": detail.ProgressMap(),
	})
	return string(out), nil
}

func (e *aiChatExecutor) createProject(ctx context.Context, projectID string, raw json.RawMessage) (string, error) {
	if strings.TrimSpace(projectID) != "" {
		return "", fmt.Errorf("%w: create_project requires global chat scope", ai.ErrOutOfScope)
	}
	var in struct {
		Name    string   `json:"name"`
		Group   string   `json:"group"`
		Domains []string `json:"domains"`
		CIDRs   []string `json:"cidrs"`
		ProxyID string   `json:"proxy_id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return "", fmt.Errorf("name is required")
	}
	egress := map[string]any{"deny_private": true, "deny_metadata": true}
	if strings.TrimSpace(in.ProxyID) != "" {
		egress["proxy_id"] = strings.TrimSpace(in.ProxyID)
	}
	p, err := e.projects.Create(ctx, project.CreateProjectRequest{
		Name: in.Name, Group: strings.TrimSpace(in.Group),
		ScopeDomains: in.Domains, ScopeCIDRs: in.CIDRs, EgressPolicy: egress,
	})
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]any{
		"project_id": p.ID, "seq": p.Seq, "name": p.Name, "group": p.Group,
	})
	return string(out), nil
}

func (e *aiChatExecutor) listProjects(ctx context.Context, projectID string) (string, error) {
	projects, err := e.projects.List(ctx)
	if err != nil {
		return "", err
	}
	type row struct {
		ID    string `json:"project_id"`
		Seq   int    `json:"seq"`
		Name  string `json:"name"`
		Group string `json:"group,omitempty"`
	}
	rows := make([]row, 0, len(projects))
	total := 0
	for _, p := range projects {
		if projectID != "" && p.ID != projectID {
			continue
		}
		total++
		if len(rows) < 50 {
			rows = append(rows, row{ID: p.ID, Seq: p.Seq, Name: p.Name, Group: p.Group})
		}
	}
	out, _ := json.Marshal(map[string]any{"total": total, "items": rows})
	return string(out), nil
}

func (e *aiChatExecutor) lookupICP(ctx context.Context, raw json.RawMessage) (string, error) {
	if e.icp == nil {
		return "", fmt.Errorf("ICP lookup is not configured")
	}
	var in struct {
		Domain string `json:"domain"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	domain := normalizeChatDomain(in.Domain)
	if domain == "" {
		return "", fmt.Errorf("domain is required")
	}
	res, err := e.icp.Query(ctx, domain)
	if err != nil {
		return "", err
	}
	records := res.Records
	if len(records) > 10 {
		records = records[:10]
	}
	out, _ := json.Marshal(map[string]any{
		"domain": domain, "total": res.Total, "records": records, "cached": res.Cached,
	})
	return string(out), nil
}

func (e *aiChatExecutor) createSchedule(ctx context.Context, projectID string, raw json.RawMessage) (string, error) {
	if e.schedules == nil {
		return "", fmt.Errorf("schedule support is not configured")
	}
	var in struct {
		Name      string   `json:"name"`
		Targets   []string `json:"targets"`
		Strategy  string   `json:"strategy"`
		Preset    string   `json:"preset"`
		Cron      string   `json:"cron"`
		Kind      string   `json:"kind"`
		RunAt     string   `json:"run_at"`
		ProjectID string   `json:"project_id"`
		Enabled   *bool    `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	if len(in.Targets) == 0 {
		return "", fmt.Errorf("targets is required")
	}
	projectID = strings.TrimSpace(projectID)
	pid := strings.TrimSpace(in.ProjectID)
	if projectID != "" {
		if pid != "" && pid != projectID {
			return "", fmt.Errorf("%w: schedule project differs from chat scope", ai.ErrOutOfScope)
		}
		pid = projectID
	}
	createdProject := false
	if pid == "" {
		derived, created, err := e.projects.EnsureReconProject(ctx, in.Targets)
		if err != nil {
			return "", err
		}
		pid, createdProject = derived, created
	}
	strategy := strings.ToLower(strings.TrimSpace(in.Strategy))
	if strategy == "" {
		strategy = "full"
	}
	preset := strings.ToLower(strings.TrimSpace(in.Preset))
	if preset == "" {
		preset = "normal"
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = "cron"
	}
	var runAt *time.Time
	if strings.TrimSpace(in.RunAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(in.RunAt))
		if err != nil {
			return "", fmt.Errorf("run_at must be RFC3339, e.g. 2026-01-02T15:04:05Z")
		}
		runAt = &parsed
		kind = "once"
	}
	if kind == "cron" && strings.TrimSpace(in.Cron) == "" {
		return "", fmt.Errorf("cron is required for recurring schedules")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "ai-schedule"
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	sc, err := e.schedules.Create(ctx, orchestration.CreateScheduleRequest{
		Name: name, ProjectID: pid, Strategy: strategy, Preset: preset,
		Targets: in.Targets, Kind: kind, Cron: strings.TrimSpace(in.Cron), RunAt: runAt, Enabled: &enabled,
	})
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]any{
		"schedule_id": sc.ID, "seq": sc.Seq, "project_id": sc.ProjectID,
		"created_project": createdProject, "kind": sc.Kind, "cron": sc.Cron,
		"enabled": sc.Enabled, "next_run_at": sc.NextRunAt,
	})
	return string(out), nil
}

func (e *aiChatExecutor) listSchedules(ctx context.Context, projectID string) (string, error) {
	if e.schedules == nil {
		return "", fmt.Errorf("schedule support is not configured")
	}
	items, err := e.schedules.List(ctx, projectID)
	if err != nil {
		return "", err
	}
	type row struct {
		ScheduleID string     `json:"schedule_id"`
		Seq        int        `json:"seq"`
		Name       string     `json:"name"`
		ProjectID  string     `json:"project_id"`
		Strategy   string     `json:"strategy,omitempty"`
		Kind       string     `json:"kind"`
		Cron       string     `json:"cron,omitempty"`
		Enabled    bool       `json:"enabled"`
		NextRunAt  *time.Time `json:"next_run_at,omitempty"`
		LastError  string     `json:"last_error,omitempty"`
	}
	rows := make([]row, 0, len(items))
	for i, sc := range items {
		if i >= 50 {
			break
		}
		rows = append(rows, row{
			ScheduleID: sc.ID, Seq: sc.Seq, Name: sc.Name, ProjectID: sc.ProjectID,
			Strategy: sc.Strategy, Kind: sc.Kind, Cron: sc.Cron, Enabled: sc.Enabled,
			NextRunAt: sc.NextRunAt, LastError: sc.LastError,
		})
	}
	out, _ := json.Marshal(map[string]any{"total": len(items), "items": rows})
	return string(out), nil
}

func (e *aiChatExecutor) runSchedule(ctx context.Context, projectID string, raw json.RawMessage) (string, error) {
	if e.schedules == nil {
		return "", fmt.Errorf("schedule support is not configured")
	}
	var in struct {
		ScheduleID string `json:"schedule_id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	ref := strings.TrimSpace(in.ScheduleID)
	if ref == "" {
		return "", fmt.Errorf("schedule_id is required")
	}
	if projectID != "" {
		existing, err := e.schedules.Get(ctx, ref)
		if err != nil {
			return "", err
		}
		if existing == nil || existing.ProjectID != projectID {
			return "", fmt.Errorf("%w: schedule is outside the chat project", ai.ErrOutOfScope)
		}
	}
	sc, err := e.schedules.RunNow(ctx, ref)
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]any{
		"schedule_id": sc.ID, "seq": sc.Seq, "last_scan_id": sc.LastScanID,
		"last_run_at": sc.LastRunAt, "next_run_at": sc.NextRunAt,
	})
	return string(out), nil
}

func (e *aiChatExecutor) setScheduleEnabled(ctx context.Context, projectID string, raw json.RawMessage) (string, error) {
	if e.schedules == nil {
		return "", fmt.Errorf("schedule support is not configured")
	}
	var in struct {
		ScheduleID string `json:"schedule_id"`
		Enabled    bool   `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	ref := strings.TrimSpace(in.ScheduleID)
	if ref == "" {
		return "", fmt.Errorf("schedule_id is required")
	}
	if projectID != "" {
		existing, err := e.schedules.Get(ctx, ref)
		if err != nil {
			return "", err
		}
		if existing == nil || existing.ProjectID != projectID {
			return "", fmt.Errorf("%w: schedule is outside the chat project", ai.ErrOutOfScope)
		}
	}
	sc, err := e.schedules.SetEnabled(ctx, ref, in.Enabled)
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]any{"schedule_id": sc.ID, "seq": sc.Seq, "enabled": sc.Enabled})
	return string(out), nil
}

func normalizeChatDomain(raw string) string {
	value := strings.TrimSpace(raw)
	if i := strings.Index(value, "://"); i >= 0 {
		value = value[i+3:]
	}
	if i := strings.IndexAny(value, "/?#"); i >= 0 {
		value = value[:i]
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	return strings.TrimSuffix(strings.ToLower(value), ".")
}
