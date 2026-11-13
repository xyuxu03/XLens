package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// registerProjectTools registers the project lifecycle tools. Projects are
// the scope/egress container; agents create one per engagement.
func registerProjectTools(s *mcp.Server, svc *service.Services) {
	type createProjectIn struct {
		Name         string         `json:"name" jsonschema:"project name"`
		ScopeDomains []string       `json:"scope_domains,omitempty"`
		ScopeCIDRs   []string       `json:"scope_cidrs,omitempty"`
		EgressPolicy map[string]any `json:"egress_policy,omitempty" jsonschema:"egress policy: {deny_private: bool, deny_metadata: bool, proxy_id: '' (platform default) | 'direct' | a proxy pool entry id, allow_cidrs: [...], deny_cidrs: [...]} — see list_proxies for pool entries"`
		Auth         map[string]any `json:"auth,omitempty" jsonschema:"optional HTTP auth for behind-login assets: {headers: {Authorization: 'Bearer …'}, cookies: 'session=…; token=…'} — applied to http_probe/crawl/vuln_scan"`
	}
	mcp.AddTool(s, catalogTool("create_project"),
		func(ctx context.Context, req *mcp.CallToolRequest, in createProjectIn) (*mcp.CallToolResult, any, error) {
			p, err := svc.Projects.Create(ctx, project.CreateProjectRequest{
				Name: in.Name, ScopeDomains: in.ScopeDomains, ScopeCIDRs: in.ScopeCIDRs, EgressPolicy: in.EgressPolicy, Auth: in.Auth,
			})
			return toolOut(p, err)
		})

	type listProjectsIn struct{}
	mcp.AddTool(s, catalogTool("list_projects"),
		func(ctx context.Context, req *mcp.CallToolRequest, _ listProjectsIn) (*mcp.CallToolResult, any, error) {
			ps, err := svc.Projects.List(ctx)
			return toolOut(listOut("projects", ps), err)
		})

	type projectIDIn struct {
		ProjectID string `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
	}
	mcp.AddTool(s, catalogTool("delete_project"),
		func(ctx context.Context, req *mcp.CallToolRequest, in projectIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("deleted"), svc.Projects.Delete(ctx, in.ProjectID))
		})
}

// registerScanTools registers the scan-run tools. Every scan-producing tool
// funnels through ScanService.Create — the same planner→scheduler path as
// REST, no bypass (architecture §5.4 / §11).
//
// The two entry points are deliberately few and semantic:
//   - discover_assets: the one-button recon (targets + strategy); prefer this.
//   - create_scan: explicit pipeline (builtin or custom name) for power users.
func registerScanTools(s *mcp.Server, svc *service.Services) {
	scans := svc.Scans

	type discoverAssetsIn struct {
		ProjectID string                 `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Targets   []string               `json:"targets" jsonschema:"raw targets (domains, subdomains, IPs, CIDRs, ranges, URLs)"`
		Strategy  string                 `json:"strategy" jsonschema:"subdomain|web|network|full|tls|vuln"`
		Name      string                 `json:"name,omitempty"`
		Confirm   bool                   `json:"confirm,omitempty" jsonschema:"set true to confirm an over-budget expansion estimate"`
		Preset    string                 `json:"preset,omitempty" jsonschema:"stealth|normal|aggressive|custom"`
		Params    *rules.DiscoveryParams `json:"params,omitempty" jsonschema:"advanced: max_rounds, max_jobs_per_stage, tags (vuln: nuclei tags, default curated unauth/exposure), severities, no_brute, dast"`
	}
	mcp.AddTool(s, catalogTool("discover_assets"),
		func(ctx context.Context, req *mcp.CallToolRequest, in discoverAssetsIn) (*mcp.CallToolResult, any, error) {
			r := scan.CreateScanRequest{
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

	type createScanIn struct {
		ProjectID string          `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Targets   []string        `json:"targets" jsonschema:"raw targets (domains, subdomains, IPs, CIDRs, ranges, ASN, URLs)"`
		Pipeline  string          `json:"pipeline,omitempty" jsonschema:"builtin pipeline (dns|port_scan|http_probe|tls_inspect|crawl|vulnerability_scan|fuzz|service_scan|…) or a custom pipeline name"`
		Preset    string          `json:"preset,omitempty" jsonschema:"stealth|normal|aggressive|custom"`
		Name      string          `json:"name,omitempty"`
		Confirm   bool            `json:"confirm,omitempty" jsonschema:"set true to confirm an over-budget expansion estimate"`
		Override  json.RawMessage `json:"override,omitempty" jsonschema:"strict policy override; unknown fields are rejected"`
	}
	mcp.AddTool(s, catalogTool("create_scan"),
		func(ctx context.Context, req *mcp.CallToolRequest, in createScanIn) (*mcp.CallToolResult, any, error) {
			return toolOut(scans.Create(ctx, scan.CreateScanRequest{
				ProjectID: in.ProjectID, Name: in.Name, Targets: in.Targets,
				Pipeline: in.Pipeline, Preset: in.Preset, Override: in.Override, Confirm: in.Confirm,
			}))
		})

	type capabilityRunIn struct {
		Capability string          `json:"capability" jsonschema:"subdomain|resolve|port|web|tls|crawl|nuclei"`
		Targets    []string        `json:"targets" jsonschema:"domains, subdomains, IPs, CIDRs or URLs accepted by the selected capability"`
		ProjectID  string          `json:"project_id,omitempty" jsonschema:"optional existing project; omit to create/reuse an exact scoped project"`
		Rate       string          `json:"rate,omitempty" jsonschema:"slow|normal|fast; default normal"`
		Name       string          `json:"name,omitempty"`
		Override   json.RawMessage `json:"override,omitempty" jsonschema:"advanced strict policy override; unknown fields are rejected"`
		Confirm    bool            `json:"confirm,omitempty" jsonschema:"set true to confirm a large CIDR expansion estimate"`
	}
	mcp.AddTool(s, catalogTool("capability_run"),
		func(ctx context.Context, req *mcp.CallToolRequest, in capabilityRunIn) (*mcp.CallToolResult, any, error) {
			if len(in.Targets) == 0 {
				return toolOut(nil, errors.New("targets is required"))
			}
			capabilityName := strings.ToLower(strings.TrimSpace(in.Capability))
			pipelineName, err := capabilityPipeline(capabilityName)
			if err != nil {
				return toolOut(nil, err)
			}
			rate := in.Rate
			if rate == "" {
				rate = "normal"
			}
			preset, err := reconRate(rate)
			if err != nil {
				return toolOut(nil, err)
			}
			projectID := in.ProjectID
			createdProject := false
			if projectID == "" {
				projectID, createdProject, err = ensureReconProject(ctx, svc, in.Targets)
				if err != nil {
					return toolOut(nil, err)
				}
			}
			res, err := scans.Create(ctx, scan.CreateScanRequest{
				ProjectID: projectID, Name: in.Name, Targets: in.Targets,
				Pipeline: pipelineName, Preset: preset, Override: in.Override, Confirm: in.Confirm,
			})
			if err != nil {
				return toolOut(res, err)
			}
			out := map[string]any{
				"capability": capabilityName, "project_id": projectID, "rate": rate,
				"created_project": createdProject, "next": "call recon_wait(run_id) or recon_status(run_id)",
			}
			if res != nil && res.Scan != nil {
				out["run_id"] = res.Scan.ID
				out["scan_id"] = res.Scan.ID
				out["status"] = res.Scan.Status
			}
			return toolOut(out, nil)
		})

	type scanIDIn struct {
		ScanID string `json:"scan_id" jsonschema:"full id (scan_<uuid>) or its public seq number (e.g. \"1\")"`
	}
	mcp.AddTool(s, catalogTool("get_scan"),
		func(ctx context.Context, req *mcp.CallToolRequest, in scanIDIn) (*mcp.CallToolResult, any, error) {
			out, err := scanStatusOutput(ctx, scans, in.ScanID)
			return toolOut(out, err)
		})

	type waitScanIn struct {
		ScanID     string `json:"scan_id" jsonschema:"full id (scan_<uuid>) or its public seq number (e.g. \"1\")"`
		TimeoutSec int    `json:"timeout_sec,omitempty" jsonschema:"maximum seconds to wait (default 30, max 120); on timeout returns the latest state with timed_out=true"`
	}
	mcp.AddTool(s, catalogTool("wait_scan"),
		func(ctx context.Context, req *mcp.CallToolRequest, in waitScanIn) (*mcp.CallToolResult, any, error) {
			timeout := time.Duration(in.TimeoutSec) * time.Second
			if in.TimeoutSec <= 0 {
				timeout = 30 * time.Second
			}
			if timeout > 120*time.Second {
				timeout = 120 * time.Second
			}
			deadline := time.NewTimer(timeout)
			defer deadline.Stop()
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			for {
				out, err := scanStatusOutput(ctx, scans, in.ScanID)
				if err != nil {
					return toolOut(nil, err)
				}
				terminal := false
				switch sc := out["scan"].(type) {
				case *model.Scan:
					terminal = sc.Status.Terminal()
				case *scan.ScanDetail:
					terminal = sc.Status.Terminal()
				}
				if terminal {
					return toolOut(out, nil)
				}
				select {
				case <-ctx.Done():
					return toolOut(nil, ctx.Err())
				case <-deadline.C:
					out["timed_out"] = true
					return toolOut(out, nil)
				case <-ticker.C:
				}
			}
		})

	type listScansIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Status    string `json:"status,omitempty" jsonschema:"pending|running|pausing|paused|cancelling|completed|failed|cancelled"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, catalogTool("list_scans"),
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

	mcp.AddTool(s, catalogTool("cancel_scan"),
		func(ctx context.Context, req *mcp.CallToolRequest, in scanIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("cancelled"), scans.Cancel(ctx, in.ScanID))
		})
}

// ---------------------------------------------------------------------------
// shared helpers (used across the mcp package)
// ---------------------------------------------------------------------------

func capabilityPipeline(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "subdomain":
		return "subdomain_enum", nil
	case "resolve":
		return "dns", nil
	case "port":
		return "port_scan", nil
	case "web":
		return "http_probe", nil
	case "tls":
		return "tls_inspect", nil
	case "crawl":
		return "crawl", nil
	case "nuclei":
		return "vulnerability_scan", nil
	default:
		return "", fmt.Errorf("unknown capability %q: want subdomain|resolve|port|web|tls|crawl|nuclei", name)
	}
}

func scanStatusOutput(ctx context.Context, scans *scan.ScanService, id string) (map[string]any, error) {
	sc, err := scans.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"scan": sc}
	if sum, serr := scans.Summary(ctx, id); serr == nil && sum != nil {
		out["asset_counts"] = sum.AssetCounts
	}
	return out, nil
}

func statusOK(status string) map[string]string { return map[string]string{"status": status} }

// toolOut adapts (value, error) to the typed tool result contract: errors
// become tool errors (visible to the agent), values become structured
// content. ErrConfirmationRequired is NOT an error — it carries the estimate
// the agent needs to decide.
func toolOut(v any, err error) (*mcp.CallToolResult, any, error) {
	if err != nil && !errors.Is(err, scan.ErrConfirmationRequired) {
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
