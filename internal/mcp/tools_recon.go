package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/target"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/intel"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// registerReconTools is the AI-first task surface. It deliberately hides
// projects, pipelines, stages and policy snapshots behind six semantic tools;
// the older discover/create/query tools remain available for power users.
// Every operation still goes through the same service layer as REST.
func registerReconTools(s *sdkmcp.Server, svc *service.Services) {
	type reconStartIn struct {
		Targets   []string `json:"targets" jsonschema:"domains, subdomains, IPs, CIDRs or URLs; multiple targets are one run"`
		Mode      string   `json:"mode,omitempty" jsonschema:"quick|standard|deep; default standard. quick=passive web recon, standard=full web asset discovery without vulnerability scanning, deep=full network+web+TLS/endpoint discovery without vulnerability scanning"`
		Rate      string   `json:"rate,omitempty" jsonschema:"slow|normal|fast; default normal. Controls velocity independently of collection depth"`
		ProjectID string   `json:"project_id,omitempty" jsonschema:"optional existing project; omit to create/reuse a scoped project automatically"`
		Name      string   `json:"name,omitempty" jsonschema:"optional human-readable run name"`
	}
	sdkmcp.AddTool(s, catalogTool("recon_start"),
		func(ctx context.Context, req *sdkmcp.CallToolRequest, in reconStartIn) (*sdkmcp.CallToolResult, any, error) {
			if len(in.Targets) == 0 {
				return toolOut(nil, errors.New("targets is required"))
			}
			mode := strings.ToLower(strings.TrimSpace(in.Mode))
			if mode == "" {
				mode = "standard"
			}
			rateName := strings.ToLower(strings.TrimSpace(in.Rate))
			if rateName == "" {
				rateName = "normal"
			}
			strategy, params, err := reconMode(mode)
			if err != nil {
				return toolOut(nil, err)
			}
			preset, err := reconRate(rateName)
			if err != nil {
				return toolOut(nil, err)
			}
			projectID := strings.TrimSpace(in.ProjectID)
			createdProject := false
			if projectID == "" {
				projectID, createdProject, err = ensureReconProject(ctx, svc, in.Targets)
			}
			if err != nil {
				return toolOut(nil, err)
			}
			reqScan := scan.CreateScanRequest{
				ProjectID: projectID, Name: in.Name, Targets: in.Targets,
				Strategy: strategy, Preset: preset, Confirm: true,
			}
			if params != nil {
				reqScan.Params, err = json.Marshal(params)
				if err != nil {
					return toolOut(nil, err)
				}
			}
			// Multi-target submissions fan out into independent scans: a noisy
			// target cannot block its siblings, and the batch remains one run
			// id for the agent.
			if len(in.Targets) > 1 && svc.Batches != nil {
				reqBatch := orchestration.CreateBatchRequest{
					ProjectID: projectID, Name: in.Name, Targets: in.Targets,
					Strategy: strategy, Preset: preset, Params: reqScan.Params, Confirm: true,
				}
				batch, berr := svc.Batches.Create(ctx, reqBatch)
				if berr != nil {
					return toolOut(nil, berr)
				}
				out := map[string]any{
					"run_id": batch.Batch.ID, "batch_id": batch.Batch.ID,
					"project_id": projectID, "mode": mode, "rate": rateName,
					"strategy": strategy, "created_project": createdProject,
					"target_count": batch.Batch.TargetCount,
					"scan_count":   len(batch.Scans),
					"status":       batch.Batch.Status,
					"next":         "call recon_wait(run_id) or recon_status(run_id)",
				}
				if len(batch.Errors) > 0 {
					out["errors"] = batch.Errors
				}
				return toolOut(out, nil)
			}
			res, err := svc.Scans.Create(ctx, reqScan)
			if err != nil {
				return toolOut(nil, err)
			}
			out := map[string]any{
				"project_id": projectID, "mode": mode, "rate": rateName,
				"strategy": strategy, "created_project": createdProject,
			}
			if res != nil && res.Scan != nil {
				out["run_id"] = res.Scan.ID
				out["scan_id"] = res.Scan.ID
				out["status"] = res.Scan.Status
				out["next"] = "call recon_wait(run_id) or recon_status(run_id)"
			}
			if res != nil && len(res.Skipped) > 0 {
				out["skipped"] = res.Skipped
			}
			return toolOut(out, nil)
		})

	type reconRunIn struct {
		RunID string `json:"run_id" jsonschema:"run id returned by recon_start (scan id or public sequence)"`
	}
	sdkmcp.AddTool(s, catalogTool("recon_status"),
		func(ctx context.Context, req *sdkmcp.CallToolRequest, in reconRunIn) (*sdkmcp.CallToolResult, any, error) {
			out, err := reconRunStatus(ctx, svc, in.RunID)
			return toolOut(out, err)
		})

	type reconWaitIn struct {
		RunID          string `json:"run_id" jsonschema:"run id returned by recon_start"`
		TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"maximum wait in seconds (default 900, max 3600); returns current status on timeout"`
	}
	sdkmcp.AddTool(s, catalogTool("recon_wait"),
		func(ctx context.Context, req *sdkmcp.CallToolRequest, in reconWaitIn) (*sdkmcp.CallToolResult, any, error) {
			if strings.TrimSpace(in.RunID) == "" {
				return toolOut(nil, errors.New("run_id is required"))
			}
			seconds := in.TimeoutSeconds
			if seconds <= 0 {
				seconds = 900
			}
			if seconds > 3600 {
				seconds = 3600
			}
			deadline := time.Now().Add(time.Duration(seconds) * time.Second)
			for {
				out, err := reconRunStatus(ctx, svc, in.RunID)
				if err != nil {
					return toolOut(nil, err)
				}
				terminal, _ := out["terminal"].(bool)
				coreDone, _ := out["core_done"].(bool)
				if terminal || coreDone || time.Now().After(deadline) {
					return toolOut(out, nil)
				}
				select {
				case <-ctx.Done():
					return toolOut(out, nil)
				case <-time.After(2 * time.Second):
				}
			}
		})

	sdkmcp.AddTool(s, catalogTool("recon_stop"),
		func(ctx context.Context, req *sdkmcp.CallToolRequest, in reconRunIn) (*sdkmcp.CallToolResult, any, error) {
			if strings.TrimSpace(in.RunID) == "" {
				return toolOut(nil, errors.New("run_id is required"))
			}
			if isBatchRun(in.RunID) && svc.Batches != nil {
				view, err := svc.Batches.Stop(ctx, in.RunID)
				if err != nil {
					return toolOut(nil, err)
				}
				return toolOut(map[string]any{
					"run_id": in.RunID, "batch_id": in.RunID,
					"status": view.Batch.Status, "stopped": true,
				}, nil)
			}
			return toolOut(statusOK("cancelled"), svc.Scans.Cancel(ctx, in.RunID))
		})

	type reconResultsIn struct {
		RunID string `json:"run_id" jsonschema:"run id returned by recon_start"`
		View  string `json:"view,omitempty" jsonschema:"summary|web|subdomains|network|vulns|high_value|endpoints; default summary"`
		Limit int    `json:"limit,omitempty" jsonschema:"maximum items per section (default 50, max 200)"`
	}
	sdkmcp.AddTool(s, catalogTool("recon_results"),
		func(ctx context.Context, req *sdkmcp.CallToolRequest, in reconResultsIn) (*sdkmcp.CallToolResult, any, error) {
			out, err := reconResults(ctx, svc, in.RunID, in.View, in.Limit)
			return toolOut(out, err)
		})

	type assetProfileIn struct {
		Target    string `json:"target" jsonschema:"domain, subdomain, IP, CIDR or URL to profile"`
		RunID     string `json:"run_id,omitempty" jsonschema:"optional run id used to select the project context"`
		ProjectID string `json:"project_id,omitempty" jsonschema:"optional explicit project context"`
		Limit     int    `json:"limit,omitempty" jsonschema:"maximum related items per section (default 50)"`
	}
	sdkmcp.AddTool(s, catalogTool("asset_profile"),
		func(ctx context.Context, req *sdkmcp.CallToolRequest, in assetProfileIn) (*sdkmcp.CallToolResult, any, error) {
			pid, err := reconProfileProject(ctx, svc, in.ProjectID, in.RunID)
			if err != nil {
				return toolOut(nil, err)
			}
			limit := in.Limit
			if limit <= 0 || limit > 200 {
				limit = 50
			}
			profile, err := reconAssetProfile(ctx, svc, pid, strings.TrimSpace(in.Target), limit)
			return toolOut(profile, err)
		})
}

func reconMode(mode string) (strategy string, params *rules.DiscoveryParams, err error) {
	switch mode {
	case "quick":
		return "web", &rules.DiscoveryParams{NoBrute: true}, nil
	case "standard":
		return "web", nil, nil
	case "deep":
		return "full", nil, nil
	default:
		return "", nil, fmt.Errorf("unknown mode %q: want quick|standard|deep", mode)
	}
}

func reconRate(rateName string) (string, error) {
	switch rateName {
	case "slow":
		return "stealth", nil
	case "normal":
		return "normal", nil
	case "fast":
		return "aggressive", nil
	default:
		return "", fmt.Errorf("unknown rate %q: want slow|normal|fast", rateName)
	}
}

// ensureReconProject derives the smallest scope that contains the supplied
// targets. A deterministic name lets repeated runs with the same scope reuse
// the project, so assets and history stay in one place.
func ensureReconProject(ctx context.Context, svc *service.Services, raw []string) (string, bool, error) {
	parsed, skipped := target.Parse(raw)
	if len(parsed) == 0 {
		return "", false, fmt.Errorf("no valid scan targets: %v", skipped)
	}
	var domains, cidrs []string
	seen := map[string]bool{}
	add := func(list *[]string, value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value != "" && !seen[value] {
			seen[value] = true
			*list = append(*list, value)
		}
	}
	for _, t := range parsed {
		switch t.Type {
		case model.TargetDomain, model.TargetSubdomain:
			add(&domains, t.Value)
		case model.TargetURL:
			u, err := url.Parse(t.Value)
			if err != nil || u.Hostname() == "" {
				return "", false, fmt.Errorf("invalid URL target %q", t.Value)
			}
			add(&domains, u.Hostname())
		case model.TargetIP:
			ip := net.ParseIP(t.Value)
			if ip == nil {
				return "", false, fmt.Errorf("invalid IP target %q", t.Value)
			}
			if ip.To4() != nil {
				add(&cidrs, t.Value+"/32")
			} else {
				add(&cidrs, t.Value+"/128")
			}
		case model.TargetCIDR:
			add(&cidrs, t.Value)
		default:
			return "", false, fmt.Errorf("target %q requires an explicit project scope; use create_project + discover_assets", t.Value)
		}
	}
	sort.Strings(domains)
	sort.Strings(cidrs)
	digest := sha256.Sum256([]byte(strings.Join(append(domains, cidrs...), "\n")))
	name := "recon-" + hex.EncodeToString(digest[:])[:10]
	projects, err := svc.Projects.List(ctx)
	if err != nil {
		return "", false, err
	}
	for _, p := range projects {
		if p.Name == name {
			return p.ID, false, nil
		}
	}
	p, err := svc.Projects.Create(ctx, project.CreateProjectRequest{
		Name: name, ScopeDomains: domains, ScopeCIDRs: cidrs,
		EgressPolicy: map[string]any{"deny_private": true, "deny_metadata": true},
	})
	if err != nil {
		return "", false, err
	}
	return p.ID, true, nil
}

func reconRunStatus(ctx context.Context, svc *service.Services, runID string) (map[string]any, error) {
	if strings.TrimSpace(runID) == "" {
		return nil, errors.New("run_id is required")
	}
	if isBatchRun(runID) {
		return reconBatchStatus(ctx, svc, runID)
	}
	detail, err := svc.Scans.Get(ctx, runID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"run_id": detail.ID, "project_id": detail.ProjectID, "name": detail.Name,
		"status": detail.Status, "execution_mode": detail.ExecutionMode, "progress": detail.Progress,
		"started_at": detail.StartedAt, "finished_at": detail.FinishedAt,
	}
	if detail.Error != "" {
		out["error"] = detail.Error
	}
	coreDone := true
	stageViews := make([]map[string]any, 0, len(detail.Stages))
	for _, st := range detail.Stages {
		stageViews = append(stageViews, map[string]any{
			"name": st.Name, "ordinal": st.Ordinal, "status": st.Status, "round": st.Round,
			"jobs": st.TotalJobs, "done_jobs": st.DoneJobs, "failed_jobs": st.FailedJobs,
			"findings": st.Findings, "error": st.Error,
			"started_at": st.StartedAt, "finished_at": st.FinishedAt,
			"hint": reconStageHint(st.Name, st.Error),
		})
		if reconCoreStage(st.Name) && st.Status != model.StageDone {
			coreDone = false
		}
	}
	terminal := detail.Status == model.ScanCompleted || detail.Status == model.ScanFailed || detail.Status == model.ScanCancelled
	out["stages"] = stageViews
	out["core_done"] = coreDone || terminal
	out["enhancement_done"] = terminal
	out["terminal"] = terminal
	if sum, err := svc.Scans.Summary(ctx, runID); err == nil {
		out["asset_counts"] = sum.AssetCounts
	}
	if stats, err := reconSubdomainStats(ctx, svc, detail.ProjectID, detail.ID); err == nil {
		out["subdomain_stats"] = stats
	}
	out["passive_provider_credentials"] = svc.SubfinderConfigured
	return out, nil
}

func isBatchRun(id string) bool {
	return strings.HasPrefix(strings.TrimSpace(id), "batch_")
}

func reconBatchStatus(ctx context.Context, svc *service.Services, runID string) (map[string]any, error) {
	if svc.Batches == nil {
		return nil, errors.New("batch support is not configured")
	}
	view, err := svc.Batches.Get(ctx, runID)
	if err != nil {
		return nil, err
	}
	results, _ := svc.Batches.Results(ctx, runID)
	scans := make([]map[string]any, 0, len(view.Scans))
	for _, sc := range view.Scans {
		scans = append(scans, map[string]any{
			"scan_id": sc.ID, "status": sc.Status, "progress": sc.Progress, "error": sc.Error,
		})
	}
	terminal := view.Batch.Status.Terminal()
	out := map[string]any{
		"run_id": view.Batch.ID, "batch_id": view.Batch.ID,
		"project_id": view.Batch.ProjectID, "name": view.Batch.Name,
		"status": view.Batch.Status, "target_count": view.Batch.TargetCount,
		"scan_ids": view.Batch.ScanIDs, "scans": scans,
		"started_at": view.Batch.CreatedAt, "finished_at": view.Batch.FinishedAt,
		"terminal": terminal, "core_done": terminal, "enhancement_done": terminal,
		"passive_provider_credentials": svc.SubfinderConfigured,
	}
	if results != nil {
		out["asset_counts"] = results.AssetCounts
	}
	return out, nil
}

func reconCoreStage(name string) bool {
	switch name {
	case "subdomain", "brute", "resolve", "port", "fingerprint", "http", "tls",
		"san_resolve", "san_port", "san_http":
		return true
	default:
		return false
	}
}

func reconStageHint(stage, errText string) string {
	if errText == "" {
		return ""
	}
	lower := strings.ToLower(errText)
	switch {
	case strings.Contains(lower, "capability not available"):
		return "optional capability is disabled; core recon results are unaffected"
	case strings.Contains(lower, "deadline") || strings.Contains(lower, "timeout"):
		return "stage timed out; inspect source health, resolver configuration and rate limits"
	case strings.Contains(lower, "no valid ipv4") || strings.Contains(lower, "dns"):
		return "check resolver configuration and whether the target still resolves"
	case stage == "fuzz":
		return "optional stage needs attention; install/configure it only if directory fuzzing is required"
	default:
		return "results may be incomplete; inspect the failed jobs and source health"
	}
}

func reconSubdomainStats(ctx context.Context, svc *service.Services, projectID, scanID string) (map[string]int, error) {
	types := []asset.Type{asset.TypeDomain, asset.TypeSubdomain}
	total, err := svc.Queries.CountAssets(ctx, asset.AssetQuery{ProjectID: projectID, ScanID: scanID, Types: types})
	if err != nil {
		return nil, err
	}
	resolved, err := svc.Queries.CountAssets(ctx, asset.AssetQuery{ProjectID: projectID, ScanID: scanID, Types: types, Source: "resolve"})
	if err != nil {
		return nil, err
	}
	candidates := total - resolved
	if candidates < 0 {
		candidates = 0
	}
	return map[string]int{"total": total, "resolved": resolved, "candidates": candidates}, nil
}

func reconBatchResults(ctx context.Context, svc *service.Services, runID, view string, limit int) (map[string]any, error) {
	if svc.Batches == nil {
		return nil, errors.New("batch support is not configured")
	}
	viewData, err := svc.Batches.Get(ctx, runID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	view = strings.ToLower(strings.TrimSpace(view))
	if view == "" {
		view = "summary"
	}
	agg, _ := svc.Batches.Results(ctx, runID)
	out := map[string]any{
		"run_id": viewData.Batch.ID, "batch_id": viewData.Batch.ID,
		"project_id": viewData.Batch.ProjectID, "status": viewData.Batch.Status,
		"target_count": viewData.Batch.TargetCount, "view": view,
		"scan_count": len(viewData.Scans),
	}
	scans := make([]map[string]any, 0, len(viewData.Scans))
	for _, sc := range viewData.Scans {
		scans = append(scans, map[string]any{"scan_id": sc.ID, "status": sc.Status, "error": sc.Error})
	}
	out["scans"] = scans
	if agg != nil {
		out["asset_counts"] = agg.AssetCounts
	}
	switch view {
	case "summary":
		if targets, err := svc.Intel.HighValueTargets(ctx, viewData.Batch.ProjectID, 10); err == nil {
			out["high_value_targets"] = targets
		}
		if findings, err := svc.Intel.ListFindings(ctx, intel.FindingsQuery{ProjectID: viewData.Batch.ProjectID, Limit: 10}); err == nil {
			out["findings"] = findings
		}
		out["hint"] = "use view=web|subdomains|network|vulns|high_value|endpoints for details, or asset_profile(target) for one host"
		return out, nil
	case "high_value":
		targets, err := svc.Intel.HighValueTargets(ctx, viewData.Batch.ProjectID, limit)
		if err != nil {
			return nil, err
		}
		out["targets"] = targets
		return out, nil
	case "vulns":
		var findings []any
		for _, sc := range viewData.Scans {
			fs, err := svc.Intel.ListFindings(ctx, intel.FindingsQuery{ProjectID: viewData.Batch.ProjectID, ScanID: sc.ID, Limit: limit})
			if err != nil {
				continue
			}
			for _, f := range fs {
				findings = append(findings, f)
				if len(findings) >= limit {
					break
				}
			}
			if len(findings) >= limit {
				break
			}
		}
		out["findings"] = findings
		return out, nil
	case "endpoints":
		page, err := svc.Queries.ListEndpointsPage(ctx, model.EndpointQuery{ProjectID: viewData.Batch.ProjectID, Limit: limit})
		if err != nil {
			return nil, err
		}
		out["endpoints"] = page
		out["scope"] = "project"
		return out, nil
	}
	var types []asset.Type
	switch view {
	case "web":
		types = []asset.Type{asset.TypeWebApp, asset.TypeURL}
	case "subdomains":
		types = []asset.Type{asset.TypeDomain, asset.TypeSubdomain}
	case "network":
		types = []asset.Type{asset.TypeIP, asset.TypePort, asset.TypeService}
	default:
		return nil, fmt.Errorf("unknown view %q: want summary|web|subdomains|network|vulns|high_value|endpoints", view)
	}
	var items []any
	for _, sc := range viewData.Scans {
		batchItems, err := reconAssetsCompact(ctx, svc, viewData.Batch.ProjectID, sc.ID, types, limit)
		if err != nil {
			continue
		}
		for _, item := range batchItems {
			items = append(items, item)
			if len(items) >= limit {
				break
			}
		}
		if len(items) >= limit {
			break
		}
	}
	out["items"] = items
	return out, nil
}

func reconResults(ctx context.Context, svc *service.Services, runID, view string, limit int) (map[string]any, error) {
	if strings.TrimSpace(runID) == "" {
		return nil, errors.New("run_id is required")
	}
	if isBatchRun(runID) {
		return reconBatchResults(ctx, svc, runID, view, limit)
	}
	detail, err := svc.Scans.Get(ctx, runID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	view = strings.ToLower(strings.TrimSpace(view))
	if view == "" {
		view = "summary"
	}
	out := map[string]any{"run_id": detail.ID, "project_id": detail.ProjectID, "status": detail.Status, "view": view}
	if sum, err := svc.Scans.Summary(ctx, runID); err == nil {
		out["asset_counts"] = sum.AssetCounts
	}
	if stats, err := reconSubdomainStats(ctx, svc, detail.ProjectID, detail.ID); err == nil {
		out["subdomain_stats"] = stats
	}
	switch view {
	case "summary":
		if targets, err := svc.Intel.HighValueTargets(ctx, detail.ProjectID, 10); err == nil {
			out["high_value_targets"] = targets
		}
		if items, err := reconAssetsCompact(ctx, svc, detail.ProjectID, detail.ID, []asset.Type{asset.TypeWebApp}, 20); err == nil {
			out["webapps"] = items
		}
		if findings, err := svc.Intel.ListFindings(ctx, intel.FindingsQuery{ProjectID: detail.ProjectID, ScanID: detail.ID, Limit: 10}); err == nil {
			out["findings"] = findings
		}
		out["hint"] = "use view=web|subdomains|network|vulns|high_value|endpoints for details, or asset_profile(target) for one host"
		return out, nil
	case "vulns":
		findings, err := svc.Intel.ListFindings(ctx, intel.FindingsQuery{ProjectID: detail.ProjectID, ScanID: detail.ID, Limit: limit})
		if err != nil {
			return nil, err
		}
		out["findings"] = findings
		return out, nil
	case "high_value":
		targets, err := svc.Intel.HighValueTargets(ctx, detail.ProjectID, limit)
		if err != nil {
			return nil, err
		}
		out["targets"] = targets
		return out, nil
	case "endpoints":
		page, err := svc.Queries.ListEndpointsPage(ctx, model.EndpointQuery{ProjectID: detail.ProjectID, Limit: limit})
		if err != nil {
			return nil, err
		}
		out["endpoints"] = page
		return out, nil
	case "web":
		return reconAssetResult(ctx, svc, out, detail, []asset.Type{asset.TypeWebApp, asset.TypeURL}, limit)
	case "subdomains":
		return reconAssetResult(ctx, svc, out, detail, []asset.Type{asset.TypeDomain, asset.TypeSubdomain}, limit)
	case "network":
		return reconAssetResult(ctx, svc, out, detail, []asset.Type{asset.TypeIP, asset.TypePort, asset.TypeService}, limit)
	default:
		return nil, fmt.Errorf("unknown view %q: want summary|web|subdomains|network|vulns|high_value|endpoints", view)
	}
}

func reconAssetResult(ctx context.Context, svc *service.Services, out map[string]any, detail *scan.ScanDetail, types []asset.Type, limit int) (map[string]any, error) {
	items, err := reconAssetsCompact(ctx, svc, detail.ProjectID, detail.ID, types, limit)
	if err != nil {
		return nil, err
	}
	out["items"] = items
	return out, nil
}

func reconAssetsCompact(ctx context.Context, svc *service.Services, projectID, scanID string, types []asset.Type, limit int) ([]any, error) {
	items := make([]any, 0, limit)
	seen := map[string]bool{}
	for _, typ := range types {
		page, err := svc.Queries.ListAssetsPage(ctx, asset.AssetQuery{ProjectID: projectID, ScanID: scanID, Types: []asset.Type{typ}, Limit: limit})
		if err != nil {
			return nil, err
		}
		for _, a := range maskMCPAssets(ctx, page.Items) {
			if seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			items = append(items, compactAsset(a))
			if len(items) >= limit {
				return items, nil
			}
		}
	}
	return items, nil
}

func reconProfileProject(ctx context.Context, svc *service.Services, projectID, runID string) (string, error) {
	if strings.TrimSpace(projectID) != "" {
		return svc.Projects.ResolveID(ctx, projectID)
	}
	if strings.TrimSpace(runID) != "" {
		if isBatchRun(runID) {
			if svc.Batches == nil {
				return "", errors.New("batch support is not configured")
			}
			view, err := svc.Batches.Get(ctx, runID)
			if err != nil {
				return "", err
			}
			return view.Batch.ProjectID, nil
		}
		detail, err := svc.Scans.Get(ctx, runID)
		if err != nil {
			return "", err
		}
		return detail.ProjectID, nil
	}
	// No explicit context: a single-project installation is unambiguous;
	// otherwise use the newest run's project, matching ARL's "latest task"
	// ergonomics without guessing across historical projects.
	projects, err := svc.Projects.List(ctx)
	if err != nil {
		return "", err
	}
	if len(projects) == 1 {
		return projects[0].ID, nil
	}
	scans, err := svc.Scans.List(ctx, model.ScanQuery{Limit: 1})
	if err == nil && len(scans) > 0 {
		return scans[0].ProjectID, nil
	}
	return "", errors.New("project context is ambiguous: pass run_id or project_id")
}

func reconAssetProfile(ctx context.Context, svc *service.Services, projectID, raw string, limit int) (any, error) {
	if raw == "" {
		return nil, errors.New("target is required")
	}
	if strings.Contains(raw, "://") {
		card, err := svc.Intel.TargetCard(ctx, projectID, raw, limit)
		if err == nil && card != nil {
			card.Secrets = maskMCPAssets(ctx, card.Secrets)
		}
		return card, err
	}
	host := strings.TrimSuffix(strings.TrimSpace(raw), ".")
	if ip := net.ParseIP(host); ip != nil {
		return svc.Profiles.IPProfile(ctx, projectID, host, limit)
	}
	if strings.Contains(host, "/") {
		return svc.Profiles.CIDRProfile(ctx, projectID, host, limit)
	}
	return svc.Profiles.DomainProfile(ctx, projectID, host, limit)
}
