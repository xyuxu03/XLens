package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
)

// registerScanTools registers the project / scan / convenience /
// single-capability tools. Every scan-producing tool funnels through
// ScanService.Create — the same planner→scheduler path as REST, no bypass
// (architecture §5.4 / §11).
func registerScanTools(s *mcp.Server, svc *service.Services) {
	scans := svc.Scans
	queries := svc.Queries

	// ----- Projects ---------------------------------------------------------

	type createProjectIn struct {
		Name         string         `json:"name" jsonschema:"project name"`
		ScopeDomains []string       `json:"scope_domains,omitempty"`
		ScopeCIDRs   []string       `json:"scope_cidrs,omitempty"`
		EgressPolicy map[string]any `json:"egress_policy,omitempty"`
		Auth         map[string]any `json:"auth,omitempty" jsonschema:"optional HTTP auth for behind-login assets: {headers: {Authorization: 'Bearer …'}, cookies: 'session=…; token=…'} — applied to http_probe/crawl/vuln_scan"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "create_project", Description: "Create a project (scope + egress + optional auth). Pass auth.headers/auth.cookies to reach session-protected assets."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createProjectIn) (*mcp.CallToolResult, any, error) {
			p, err := svc.Projects.Create(ctx, service.CreateProjectRequest{
				Name: in.Name, ScopeDomains: in.ScopeDomains, ScopeCIDRs: in.ScopeCIDRs, EgressPolicy: in.EgressPolicy, Auth: in.Auth,
			})
			return toolOut(p, err)
		})

	type listProjectsIn struct{}
	mcp.AddTool(s, &mcp.Tool{Name: "list_projects", Description: "List all projects."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ listProjectsIn) (*mcp.CallToolResult, any, error) {
			ps, err := svc.Projects.List(ctx)
			return toolOut(listOut("projects", ps), err)
		})

	type getProjectIn struct {
		ProjectID string `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_project", Description: "Get a project by ID (full id or public seq)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in getProjectIn) (*mcp.CallToolResult, any, error) {
			return toolOut(svc.Projects.Get(ctx, in.ProjectID))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "delete_project", Description: "Delete a project and everything it owns (assets, endpoints, scans, schedules). Notification channels bound to it are detached (become global), not destroyed. Rejected while the project has active scans."},
		func(ctx context.Context, req *mcp.CallToolRequest, in getProjectIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("deleted"), svc.Projects.Delete(ctx, in.ProjectID))
		})

	// ----- Discovery (ADR 0009) ---------------------------------------------
	// The agent-ergonomic entry: targets + strategy → the platform expands
	// the asset graph autonomously (event-driven, budget-bounded). Agents
	// should prefer this over hand-picking pipeline templates.

	type discoverAssetsIn struct {
		ProjectID string                   `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Targets   []string                 `json:"targets" jsonschema:"raw targets (domains, subdomains, IPs, CIDRs, ranges, URLs)"`
		Strategy  string                   `json:"strategy" jsonschema:"subdomain|web|network|full|tls|vuln"`
		Name      string                   `json:"name,omitempty"`
		Confirm   bool                     `json:"confirm,omitempty" jsonschema:"set true to confirm an over-budget expansion estimate"`
		Preset    string                   `json:"preset,omitempty" jsonschema:"stealth|normal|aggressive|custom"`
		Params    *service.DiscoveryParams `json:"params,omitempty" jsonschema:"advanced: max_rounds (feedback depth), max_jobs_per_stage, tags (vuln only: nuclei tags, default = curated unauth/exposure presets), severities (vuln only: nuclei severity filter), no_brute (true = skip the active subdomain bruteforce stage)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "discover_assets", Description: "Start an autonomous discovery run: give targets + a discovery strategy (subdomain|web|network|full|tls|vuln); XLens expands the asset graph itself (event-driven, scope-guarded, budget-bounded) — no pipeline knowledge needed. The vuln strategy runs curated nuclei tags (unauth/exposure/misconfig/default-login) on live web assets; params.tags overrides. Returns the run handle, or an estimate requiring confirm=true."},
		func(ctx context.Context, req *mcp.CallToolRequest, in discoverAssetsIn) (*mcp.CallToolResult, any, error) {
			r := service.CreateScanRequest{
				ProjectID: in.ProjectID, Name: in.Name, Targets: in.Targets,
				Strategy: in.Strategy, Preset: in.Preset, Confirm: in.Confirm,
			}
			if in.Params != nil {
				b, err := json.Marshal(in.Params)
				if err != nil {
					return nil, nil, err
				}
				r.Params = b
			}
			return toolOut(scans.Create(ctx, r))
		})

	type listStrategiesIn struct{}
	mcp.AddTool(s, &mcp.Tool{Name: "list_strategies", Description: "List the discovery strategies (titles, descriptions, default budgets) with their stage chains."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ listStrategiesIn) (*mcp.CallToolResult, any, error) {
			return toolOut(listOut("strategies", service.ListStrategies()), nil)
		})

	type listDiscoveriesIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_discoveries", Description: "List discovery runs (strategy-driven scans), newest first."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listDiscoveriesIn) (*mcp.CallToolResult, any, error) {
			pid, err := svc.Projects.ResolveID(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			ds, err := scans.ListDiscoveries(ctx, pid, 100)
			return toolOut(listOut("discoveries", ds), err)
		})

	// ----- Scan creation ----------------------------------------------------

	type createScanIn struct {
		ProjectID string          `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Targets   []string        `json:"targets" jsonschema:"raw targets (domains, subdomains, IPs, CIDRs, ranges, ASN, URLs)"`
		Pipeline  string          `json:"pipeline,omitempty" jsonschema:"pipeline template name"`
		Preset    string          `json:"preset,omitempty" jsonschema:"stealth|normal|aggressive|custom"`
		Name      string          `json:"name,omitempty"`
		Confirm   bool            `json:"confirm,omitempty" jsonschema:"set true to confirm an over-budget expansion estimate"`
		Override  json.RawMessage `json:"override,omitempty" jsonschema:"strict policy override; unknown fields are rejected"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "create_scan", Description: "Create a scan from raw targets and a pipeline template. Returns the scan handle, or (when the expansion estimate exceeds the budget) an estimate that requires confirm=true."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createScanIn) (*mcp.CallToolResult, any, error) {
			return toolOut(scans.Create(ctx, service.CreateScanRequest{
				ProjectID: in.ProjectID, Name: in.Name, Targets: in.Targets,
				Pipeline: in.Pipeline, Preset: in.Preset, Override: in.Override, Confirm: in.Confirm,
			}))
		})

	type estimateScanIn struct {
		ProjectID string          `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Targets   []string        `json:"targets"`
		Pipeline  string          `json:"pipeline,omitempty"`
		Preset    string          `json:"preset,omitempty"`
		Override  json.RawMessage `json:"override,omitempty" jsonschema:"strict policy override; unknown fields are rejected"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "estimate_scan", Description: "Preview a scan: parse + validate targets and compute the expansion estimate without creating anything."},
		func(ctx context.Context, req *mcp.CallToolRequest, in estimateScanIn) (*mcp.CallToolResult, any, error) {
			return toolOut(scans.Estimate(ctx, service.CreateScanRequest{
				ProjectID: in.ProjectID, Targets: in.Targets,
				Pipeline: in.Pipeline, Preset: in.Preset, Override: in.Override,
			}))
		})

	// Convenience scan_*: thin wrappers choosing the pipeline per target kind
	// (architecture §11). Single semantic: create_scan → handle.
	type oneTargetIn struct {
		ProjectID string `json:"project_id"`
		Target    string `json:"target" jsonschema:"single raw target"`
		Preset    string `json:"preset,omitempty"`
		Confirm   bool   `json:"confirm,omitempty"`
	}
	convenience := map[string]struct {
		pipeline string
		desc     string
	}{
		"scan_domain":    {"discovery", "Scan a root domain: passive subdomain enumeration + DNS resolution + ASN mapping."},
		"scan_subdomain": {"dns", "Resolve a subdomain to its IPs (DNS records + assets)."},
		"scan_ip":        {"service_scan", "Scan one IP: ports → HTTP/TLS service fingerprinting."},
		"scan_cidr":      {"port_scan", "Scan a CIDR block (sharded, estimate-gated)."},
		"scan_ip_range":  {"port_scan", "Scan an IP range a-b (expanded to CIDRs, estimate-gated)."},
		"scan_asn":       {"port_scan", "Scan an AS number (prefixes resolved first, estimate-gated, confirm for large ASNs)."},
		"scan_url":       {"web_discovery", "Scan a URL: HTTP probe + TLS + crawl."},
	}
	for name, spec := range convenience {
		pipeline, desc := spec.pipeline, spec.desc
		mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc},
			func(ctx context.Context, req *mcp.CallToolRequest, in oneTargetIn) (*mcp.CallToolResult, any, error) {
				return toolOut(scans.Create(ctx, service.CreateScanRequest{
					ProjectID: in.ProjectID, Targets: []string{in.Target},
					Pipeline: pipeline, Preset: in.Preset, Confirm: in.Confirm,
				}))
			})
	}

	type scanBatchIn struct {
		ProjectID string   `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Targets   []string `json:"targets"`
		Pipeline  string   `json:"pipeline" jsonschema:"pipeline template for the batch"`
		Preset    string   `json:"preset,omitempty"`
		Confirm   bool     `json:"confirm,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "scan_batch", Description: "Scan a batch of mixed targets with one explicit pipeline."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scanBatchIn) (*mcp.CallToolResult, any, error) {
			return toolOut(scans.Create(ctx, service.CreateScanRequest{
				ProjectID: in.ProjectID, Targets: in.Targets,
				Pipeline: in.Pipeline, Preset: in.Preset, Confirm: in.Confirm,
			}))
		})

	// Single-capability runs: one stage, same execution path (§5.4).
	type singleCapIn struct {
		ProjectID string   `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Targets   []string `json:"targets"`
		Preset    string   `json:"preset,omitempty"`
	}
	singleCaps := map[string]struct {
		pipeline string
		desc     string
	}{
		"run_dns":     {"dns", "Resolve names via DNS (A/AAAA/CNAME/PTR records)."},
		"scan_ports":  {"port_scan", "TCP port scan (connect mode)."},
		"probe_http":  {"http_probe", "HTTP probe only (title/status/tech/CDN)."},
		"inspect_tls": {"tls_inspect", "TLS certificate inspection only."},
		"crawl_web":   {"crawl", "Web crawl only (URL discovery)."},
		"run_nuclei":  {"vulnerability_scan", "Nuclei vulnerability scan."},
		"run_fuzz":    {"fuzz", "Directory/content fuzz (ffuf; requires adapters.ffuf.binary_path)."},
	}
	for name, spec := range singleCaps {
		pipeline, desc := spec.pipeline, spec.desc
		mcp.AddTool(s, &mcp.Tool{Name: name, Description: "Run a single capability as a one-stage scan: " + desc},
			func(ctx context.Context, req *mcp.CallToolRequest, in singleCapIn) (*mcp.CallToolResult, any, error) {
				return toolOut(scans.Create(ctx, service.CreateScanRequest{
					ProjectID: in.ProjectID, Targets: in.Targets,
					Pipeline: pipeline, Preset: in.Preset,
				}))
			})
	}

	// ----- Scan lifecycle & read --------------------------------------------

	type scanIDIn struct {
		ScanID string `json:"scan_id" jsonschema:"full id (scan_<uuid>) or its public seq number (e.g. \"1\")"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_scan", Description: "Get one scan with its stages and progress."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scanIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(scans.Get(ctx, in.ScanID))
		})

	type listScansIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Status    string `json:"status,omitempty" jsonschema:"pending|running|pausing|paused|cancelling|completed|failed|cancelled"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_scans", Description: "List scans, newest first."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listScansIn) (*mcp.CallToolResult, any, error) {
			pid, err := svc.Projects.ResolveID(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			q := model.ScanQuery{ProjectID: pid, Limit: in.Limit}
			if in.Status != "" && model.ScanStatus(in.Status).Valid() {
				q.Statuses = []model.ScanStatus{model.ScanStatus(in.Status)}
			}
			lst, err := scans.List(ctx, q)
			return toolOut(listOut("scans", lst), err)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "cancel_scan", Description: "Cancel a scan (interrupt in-flight jobs, cancel queued)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scanIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("cancelled"), scans.Cancel(ctx, in.ScanID))
		})

	type pauseScanIn struct {
		ScanID string `json:"scan_id"`
		Mode   string `json:"mode,omitempty" jsonschema:"drain|graceful (default drain)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "pause_scan", Description: "Pause a scan (drain: finish in-flight; graceful: also interrupt them)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in pauseScanIn) (*mcp.CallToolResult, any, error) {
			mode := in.Mode
			if mode == "" {
				mode = "drain"
			}
			return toolOut(statusOK("pausing"), scans.Pause(ctx, in.ScanID, mode))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "resume_scan", Description: "Resume a paused scan."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scanIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("resumed"), scans.Resume(ctx, in.ScanID))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "retry_scan", Description: "Retry a scan's failed/dead jobs (same scan, progress kept)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scanIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("retrying"), scans.Retry(ctx, in.ScanID))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "delete_scan", Description: "Delete a terminal scan and its records (stages/jobs/events/observations). Discovered assets stay (project asset graph). Active scans are rejected — cancel first."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scanIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("deleted"), scans.Delete(ctx, in.ScanID))
		})

	type appendStageIn struct {
		ScanID string       `json:"scan_id"`
		Stage  *model.Stage `json:"stage" jsonschema:"stage to append (name/capability/inputs/deps)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "append_stage", Description: "Append a stage to a scan (mutable DAG)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in appendStageIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("appended"), scans.AppendStage(ctx, in.ScanID, in.Stage))
		})

	type resultsIn struct {
		ScanID  string `json:"scan_id"`
		Type    string `json:"type,omitempty" jsonschema:"optional asset type filter (subdomain|ip|port|url|webapp|endpoint|vulnerability|…)"`
		Limit   int    `json:"limit,omitempty" jsonschema:"page size (default 100, max 1000)"`
		Offset  int    `json:"offset,omitempty" jsonschema:"page cursor"`
		Verbose bool   `json:"verbose,omitempty" jsonschema:"true = full asset records"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_scan_results", Description: "Get the assets a scan produced (paginated envelope {items, total, offset, has_more}; value strings by default). Observations are excluded — use get_asset for details."},
		func(ctx context.Context, req *mcp.CallToolRequest, in resultsIn) (*mcp.CallToolResult, any, error) {
			id, err := scans.ResolveID(ctx, in.ScanID)
			if err != nil {
				return toolOut(nil, err)
			}
			q := asset.AssetQuery{ScanID: id, Limit: in.Limit, Offset: in.Offset}
			if in.Type != "" && asset.Type(in.Type).Valid() {
				q.Types = []asset.Type{asset.Type(in.Type)}
			}
			p, err := queries.ListAssetsPage(ctx, q)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(assetPageOut(p, in.Verbose), nil)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "scan_diff", Description: "New-asset diff of a scan (M11): assets first observed at/after the scan started, with per-type counts. Use after a scan or schedule run to see what was newly discovered."},
		func(ctx context.Context, req *mcp.CallToolRequest, in resultsIn) (*mcp.CallToolResult, any, error) {
			diff, err := scans.Diff(ctx, in.ScanID)
			if err != nil {
				return toolOut(nil, err)
			}
			if !in.Verbose {
				return toolOut(map[string]any{
					"scan_id": diff.ScanID, "since": diff.Since, "total": diff.Total, "by_type": diff.ByType,
					"assets": diff.AssetValues(),
				}, nil)
			}
			return toolOut(diff, nil)
		})

	type reportIn struct {
		ScanID string `json:"scan_id" jsonschema:"full id (scan_<uuid>) or its public seq number (e.g. \"1\")"`
		Format string `json:"format,omitempty" jsonschema:"md (default) | json | html"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "export_scan_report", Description: "Export a full scan report (M11d): scan metadata, stages, new-asset diff, assets and observations, rendered as markdown (default), JSON or HTML. Returns {format, filename, content}; save content to a file to hand it over."},
		func(ctx context.Context, req *mcp.CallToolRequest, in reportIn) (*mcp.CallToolResult, any, error) {
			rep, err := scans.Report(ctx, in.ScanID, in.Format)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(map[string]any{
				"format":   rep.Format,
				"filename": rep.Filename,
				"content":  string(rep.Body),
			}, nil)
		})

	type eventsIn struct {
		ScanID   string `json:"scan_id"`
		SinceSeq int64  `json:"since_seq,omitempty" jsonschema:"return only events with seq greater than this (incremental polling)"`
		Limit    int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_scan_events", Description: "Get scan events (stage transitions, job enqueues). Poll with since_seq for increments; the response carries last_seq to pass back next time."},
		func(ctx context.Context, req *mcp.CallToolRequest, in eventsIn) (*mcp.CallToolResult, any, error) {
			evs, err := scans.Events(ctx, in.ScanID, in.SinceSeq, in.Limit)
			if err != nil {
				return toolOut(nil, err)
			}
			var lastSeq int64
			if n := len(evs); n > 0 {
				lastSeq = evs[n-1].Seq
			}
			return toolOut(map[string]any{"events": evs, "last_seq": lastSeq}, nil)
		})
}

func statusOK(status string) map[string]string { return map[string]string{"status": status} }

// toolOut adapts (value, error) to the typed tool result contract: errors
// become tool errors (visible to the agent), values become structured
// content. ErrConfirmationRequired is NOT an error — it carries the estimate
// the agent needs to decide.
func toolOut(v any, err error) (*mcp.CallToolResult, any, error) {
	if err != nil && !errors.Is(err, service.ErrConfirmationRequired) {
		return nil, nil, err
	}
	return nil, v, nil
}

// listOut wraps a list result in an object so the tool's structuredContent is
// always a record (the MCP spec requires an object; strict clients such as
// opencode reject a bare JSON array). Empty lists are emitted as [] rather
// than null.
func listOut(key string, v any) any {
	rv := reflect.ValueOf(v)
	if v == nil || (rv.Kind() == reflect.Slice && rv.IsNil()) {
		return map[string]any{key: []any{}}
	}
	return map[string]any{key: v}
}

// ---------------------------------------------------------------------------
// Discovery run tools (agent main loop, M5.1)
// ---------------------------------------------------------------------------

// discoveryOut renders the run state + summary counters for agents.
func discoveryOut(sc *service.ScanDetail, sum *service.ScanSummary) any {
	out := map[string]any{
		"id":         sc.ID,
		"seq":        sc.Seq,
		"strategy":   sc.Pipeline,
		"status":     string(sc.Status),
		"progress":   sc.Progress,
		"created_at": sc.CreatedAt,
	}
	if sc.Error != "" {
		out["error"] = sc.Error
	}
	if sum != nil {
		out["asset_counts"] = sum.AssetCounts
	}
	return out
}

func registerDiscoveryTools(s *mcp.Server, svc *service.Services) {
	scans := svc.Scans

	type discoveryIDIn struct {
		DiscoveryID string `json:"discovery_id" jsonschema:"discovery run id (scan id of a discovery run)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_discovery", Description: "Get one discovery run: status, progress, strategy and per-type asset counts. Poll this while the run expands the asset graph."},
		func(ctx context.Context, req *mcp.CallToolRequest, in discoveryIDIn) (*mcp.CallToolResult, any, error) {
			sc, err := scans.Get(ctx, in.DiscoveryID)
			if err != nil {
				return toolOut(nil, err)
			}
			sum, err := scans.Summary(ctx, in.DiscoveryID)
			if err != nil {
				sum = nil
			}
			return toolOut(discoveryOut(sc, sum), nil)
		})

	type discoveredAssetsIn struct {
		DiscoveryID string `json:"discovery_id"`
		Type        string `json:"type,omitempty" jsonschema:"optional filter: subdomain|ip|url|webapp|endpoint|service|technology|certificate|vulnerability|…"`
		SinceSeq    int64  `json:"since_seq,omitempty" jsonschema:"cursor: return only discoveries with seq greater than this (incremental paging; start at 0, then pass last_seq)"`
		Limit       int    `json:"limit,omitempty" jsonschema:"page size (default 100, max 1000)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_discovered_assets", Description: "The discovered-asset feed of a discovery run: one item per finding in event order (asset_discovered events). Incremental: page with since_seq → last_seq; total ordering is stable. Items are 'type value' strings — the agent-friendly way to watch the asset graph grow."},
		func(ctx context.Context, req *mcp.CallToolRequest, in discoveredAssetsIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 1000 {
				in.Limit = 100
			}
			// Dense cursor: the store filters by event type so sparse feeds
			// (asset_discovered among scheduler events) page correctly.
			events, err := scans.EventsByType(ctx, in.DiscoveryID, in.SinceSeq, "asset_discovered", in.Limit)
			if err != nil {
				return toolOut(nil, err)
			}
			items := make([]any, 0, len(events))
			// The cursor follows the EVENT stream (not the filtered items):
			// a page without matches still advances so sparse type filters
			// keep paging to the matching tail.
			last := in.SinceSeq
			if len(events) > 0 {
				last = events[len(events)-1].Seq
			}
			for _, ev := range events {
				t, _ := ev.Payload["asset_type"].(string)
				if in.Type != "" && t != in.Type {
					continue
				}
				v, _ := ev.Payload["value"].(string)
				items = append(items, t+" "+v)
			}
			return toolOut(map[string]any{
				"items":    items,
				"last_seq": last,
				"limit":    in.Limit,
			}, nil)
		})

	type watchDiscoveryIn struct {
		DiscoveryID string `json:"discovery_id"`
		TimeoutSec  int    `json:"timeout_seconds,omitempty" jsonschema:"max seconds to wait for completion (default 60, max 300); returns the current state on timeout"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "watch_discovery", Description: "Block until a discovery run reaches a terminal state (completed/failed/cancelled) or the timeout expires; then return the run state + asset counts. Agent-friendly: one call instead of polling."},
		func(ctx context.Context, req *mcp.CallToolRequest, in watchDiscoveryIn) (*mcp.CallToolResult, any, error) {
			timeout := time.Duration(in.TimeoutSec) * time.Second
			if timeout <= 0 {
				timeout = 60 * time.Second
			}
			if timeout > 300*time.Second {
				timeout = 300 * time.Second
			}
			deadline := time.Now().Add(timeout)
			for {
				sc, err := scans.Get(ctx, in.DiscoveryID)
				if err != nil {
					return toolOut(nil, err)
				}
				if sc.Status.Terminal() {
					sum, err := scans.Summary(ctx, in.DiscoveryID)
					if err != nil {
						sum = nil
					}
					return toolOut(discoveryOut(sc, sum), nil)
				}
				if time.Now().After(deadline) {
					sum, _ := scans.Summary(ctx, in.DiscoveryID)
					out := discoveryOut(sc, sum)
					out.(map[string]any)["timeout"] = true
					return toolOut(out, nil)
				}
				select {
				case <-ctx.Done():
					return toolOut(nil, ctx.Err())
				case <-time.After(2 * time.Second):
				}
			}
		})
}
