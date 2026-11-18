package main_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// TestMCPClientFullLoop runs an in-process MCP client against the
// streamable-HTTP transport served by the full in-process runtime (embedded
// SQLite). Covers the focused 21-tool surface: 建项目 → 发现 → 等待 → 情报查询
// (资产/端点/画像/目标卡) → 取消。
func TestMCPClientFullLoop(t *testing.T) {
	rt := newRuntime(t, "", mcpScanExecs())

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "xlens-it-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: rt.srv.URL + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer session.Close() //nolint:errcheck

	call := func(name string, args map[string]any) any {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		require.NoError(t, err, "tool %s", name)
		require.False(t, res.IsError, "tool %s errored: %s", name, contentText(res))
		var out any
		require.NoError(t, json.Unmarshal([]byte(contentText(res)), &out), "tool %s", name)
		return out
	}

	// 1. create_project.
	proj := obj(call("create_project", map[string]any{
		"name": "mcp-it", "scope_domains": []string{"example.com", "example.net"},
	}))
	projectID, _ := proj["id"].(string)
	require.NotEmpty(t, projectID)

	// 2. Meta tools: strategies / capabilities / pipelines.
	require.NotEmpty(t, call("list_strategies", map[string]any{}))
	caps := obj(call("list_capabilities", map[string]any{}))
	require.Contains(t, caps, "vuln_configured", "readiness flags exposed")
	require.Contains(t, caps, "subfinder_providers_configured")
	require.NotEmpty(t, call("list_pipelines", map[string]any{}))

	// 3. discover_assets on the subdomain strategy (the one-button entry).
	disc := obj(call("discover_assets", map[string]any{
		"project_id": projectID, "strategy": "subdomain", "targets": []string{"mcp.example.com"}, "preset": "normal",
	}))
	scanMap, _ := disc["scan"].(map[string]any)
	require.NotNil(t, scanMap, "discover_assets returns the scan handle")
	scanID, _ := scanMap["id"].(string)
	require.NotEmpty(t, scanID)

	done := obj(call("wait_scan", map[string]any{"scan_id": scanID, "timeout_sec": 15}))
	inner := obj(done["scan"])
	require.Equal(t, "completed", inner["status"])
	require.NotContains(t, done, "timed_out")
	// wait_scan carries the per-type yield alongside the run state.
	require.Contains(t, done, "asset_counts", "wait_scan returns asset_counts")
	counts, _ := done["asset_counts"].(map[string]any)
	require.Greater(t, toFloat(counts["subdomain"]), 0.0, "discovery yield present in wait_scan")
	overview := obj(call("get_asset_overview", map[string]any{"project_id": projectID}))
	require.Greater(t, toFloat(overview["total"]), 0.0)

	// 4. search_assets: by type, and by producing scan.
	byType := obj(call("search_assets", map[string]any{"project_id": projectID, "type": "subdomain"}))
	require.NotEmpty(t, byType["items"], "compact subdomain values")
	require.Greater(t, toFloat(byType["total"]), 0.0)
	byScan := obj(call("search_assets", map[string]any{"scan_id": scanID}))
	require.NotEmpty(t, byScan["items"], "scan-scoped asset query")
	verbose := obj(call("search_assets", map[string]any{"project_id": projectID, "type": "subdomain", "verbose": true}))
	fullItems, _ := verbose["items"].([]any)
	require.NotEmpty(t, fullItems, "verbose records")
	require.Contains(t, obj(fullItems[0]), "id", "verbose record keeps full fields")

	// 5. get_profile (unified) + get_asset_graph + search_endpoints.
	profile := obj(call("get_profile", map[string]any{"project_id": projectID, "kind": "domain", "subject": "example.com"}))
	subList, ok := profile["subdomains"].([]any)
	require.True(t, ok && len(subList) > 0, "compact profile groups are value arrays")
	ep := obj(call("search_endpoints", map[string]any{"project_id": projectID}))
	require.Contains(t, ep, "total", "search_endpoints envelope")

	// 6. Intel tools: findings / target card / high-value targets.
	findings := obj(call("list_findings", map[string]any{"project_id": projectID}))
	require.Contains(t, findings, "findings", "findings envelope present")
	card := obj(call("get_target_card", map[string]any{"project_id": projectID, "target": "mcp.example.com"}))
	require.Contains(t, card, "target", "target card returned for a bare host")
	require.Contains(t, card, "value_score")
	hv := obj(call("list_high_value_targets", map[string]any{"project_id": projectID}))
	require.Contains(t, hv, "targets", "high-value targets envelope")

	// 7. list_scans + cancel on a nonexistent scan errors cleanly.
	scansList := obj(call("list_scans", map[string]any{"project_id": projectID}))
	require.NotEmpty(t, scansList["scans"])
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "cancel_scan", Arguments: map[string]any{"scan_id": "scan_does-not-exist"}})
	require.NoError(t, err)
	require.True(t, res.IsError, "cancel on a nonexistent scan must be a tool error")
}

// TestMCPListToolsReturnObjects is the regression guard for the MCP wire
// contract: every list/meta tool's structuredContent must be a JSON object —
// the MCP spec requires a record, and strict clients (opencode) reject a bare
// array with "expected record, received array".
func TestMCPListToolsReturnObjects(t *testing.T) {
	rt := newRuntime(t, "", mcpScanExecs())

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "xlens-shape", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: rt.srv.URL + "/mcp"}, nil)
	require.NoError(t, err)
	defer session.Close() //nolint:errcheck

	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "create_project", Arguments: map[string]any{
		"name": "shape-it", "scope_domains": []string{"example.com"},
	}})
	require.NoError(t, err)
	require.False(t, res.IsError)
	res2, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "create_project", Arguments: map[string]any{
		"name": "shape-it-2",
	}})
	require.NoError(t, err)
	projectID := ""
	if m, ok := res2.StructuredContent.(map[string]any); ok {
		projectID, _ = m["id"].(string)
	}

	listish := []string{
		"list_projects", "list_scans", "list_strategies",
		"list_pipelines", "list_capabilities",
		"list_findings", "list_high_value_targets",
		"search_assets", "search_endpoints", "get_asset_overview",
	}
	args := map[string]map[string]any{
		"list_findings":           {"project_id": projectID},
		"list_high_value_targets": {"project_id": projectID},
		"search_assets":           {"project_id": projectID},
		"search_endpoints":        {"project_id": projectID},
		"get_asset_overview":      {"project_id": projectID},
	}
	for _, name := range listish {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args[name]})
		require.NoError(t, err, name)
		require.False(t, res.IsError, "tool %s errored", name)
		_, isObj := res.StructuredContent.(map[string]any)
		require.True(t, isObj, "tool %s structuredContent must be an object, got %T", name, res.StructuredContent)
	}
}

// TestMCPToolCount guards the intentional tool surface: six AI-first recon
// task tools plus the lower-level power-user tools. New management or
// overlapping wrappers do not belong here; push them to REST.
func TestMCPToolCount(t *testing.T) {
	rt := newRuntime(t, "", mcpScanExecs())

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "xlens-count", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: rt.srv.URL + "/mcp"}, nil)
	require.NoError(t, err)
	defer session.Close() //nolint:errcheck

	tools, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	names := make([]string, 0, len(tools.Tools))
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	want := []string{
		"recon_start", "recon_wait", "recon_status", "recon_results", "asset_profile", "recon_stop",
		"create_project", "list_projects", "delete_project",
		"discover_assets", "create_scan", "capability_run", "get_scan", "list_scans", "cancel_scan",
		"wait_scan", "search_assets", "get_asset_overview", "get_asset_graph", "get_profile", "search_endpoints", "search_ai_candidates",
		"probe_js_api",
		"get_target_card", "list_findings", "list_high_value_targets", "lookup_icp", "search_github_leaks", "search_cve",
		"list_intel_monitors", "run_intel_monitor", "intel_monitor_results",
		"list_strategies", "list_capabilities", "list_pipelines", "list_proxies",
	}
	require.ElementsMatch(t, want, names, "MCP surface must stay at the six AI-first tools plus the lower-level power-user tools")
}

func TestMCPCapabilityRun(t *testing.T) {
	rt := newRuntime(t, "", mcpScanExecs())
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "xlens-capability-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: rt.srv.URL + "/mcp"}, nil)
	require.NoError(t, err)
	defer session.Close() //nolint:errcheck
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		require.NoError(t, err, name)
		require.False(t, res.IsError, "tool %s errored: %s", name, contentText(res))
		out, ok := res.StructuredContent.(map[string]any)
		require.True(t, ok)
		return out
	}
	started := call("capability_run", map[string]any{
		"capability": "resolve", "targets": []string{"example.com"}, "rate": "normal",
	})
	runID, _ := started["run_id"].(string)
	require.NotEmpty(t, runID)
	require.Equal(t, "resolve", started["capability"])
	require.NotEmpty(t, started["project_id"])
	waited := call("recon_wait", map[string]any{"run_id": runID, "timeout_seconds": 10})
	require.Equal(t, true, waited["terminal"])
	results := call("recon_results", map[string]any{"run_id": runID, "view": "subdomains"})
	require.Equal(t, runID, results["run_id"])
}

// TestMCPReconAIFirstFlow verifies the six-tool recon surface end to end:
// target-only start → wait → aggregated results → one-target profile. No
// project, strategy or pipeline knowledge is required from the agent.
func TestMCPReconAIFirstFlow(t *testing.T) {
	execs := mcpScanExecs()
	execs["http_probe"] = exec.HTTP(&capability.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{}))
	rt := newRuntime(t, "", execs)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "xlens-recon-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: rt.srv.URL + "/mcp"}, nil)
	require.NoError(t, err)
	defer session.Close() //nolint:errcheck

	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		require.NoError(t, err, name)
		require.False(t, res.IsError, "tool %s errored: %s", name, contentText(res))
		out, ok := res.StructuredContent.(map[string]any)
		require.True(t, ok, "tool %s must return an object, got %T", name, res.StructuredContent)
		return out
	}

	started := call("recon_start", map[string]any{
		"targets": []string{"example.com"}, "mode": "quick", "rate": "normal",
	})
	runID, _ := started["run_id"].(string)
	require.NotEmpty(t, runID)
	require.NotEmpty(t, started["project_id"])
	require.Equal(t, "web", started["strategy"], "quick uses the web chain without brute")
	require.Equal(t, "normal", started["rate"])

	status := call("recon_status", map[string]any{"run_id": runID})
	require.Equal(t, runID, status["run_id"])
	require.Contains(t, status, "asset_counts")

	waited := call("recon_wait", map[string]any{"run_id": runID, "timeout_seconds": 10})
	require.Contains(t, waited, "core_done")

	results := call("recon_results", map[string]any{"run_id": runID, "view": "summary"})
	require.Equal(t, "summary", results["view"])
	require.Contains(t, results, "asset_counts")
	require.Contains(t, results, "high_value_targets")

	profile := call("asset_profile", map[string]any{"run_id": runID, "target": "example.com"})
	require.NotNil(t, profile)
}

// TestMCPCoreSurfaceOnlySix guards the default AI-first endpoint: it exposes
// exactly the six recon task tools, while /mcp keeps the power-user surface.
func TestMCPCoreSurfaceOnlySix(t *testing.T) {
	rt := newRuntime(t, "", mcpScanExecs())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "xlens-core-count", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: rt.srv.URL + "/mcp/core"}, nil)
	require.NoError(t, err)
	defer session.Close() //nolint:errcheck
	tools, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	names := make([]string, 0, len(tools.Tools))
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	require.ElementsMatch(t, []string{
		"recon_start", "recon_wait", "recon_status", "recon_results", "asset_profile", "recon_stop",
	}, names)
}

func mcpScanExecs() map[string]model.Executor {
	return map[string]model.Executor{
		"subdomain": exec.Subdomain(&capability.FakeSubdomainEnumerator{
			Results: []capability.Subdomain{{Host: "mcp.example.com", Source: "fake"}},
		}, exec.SubdomainQuery(policy.ExecutionPolicy{}, policy.SubdomainOptions{})),
		"generate": exec.Generate(&capability.FakeGenerator{
			Candidates: []string{"brute.mcp.example.com"},
		}, exec.GeneratorQuery(policy.ExecutionPolicy{}, policy.BruteforceOptions{})),
		"resolve": exec.Resolve(&capability.FakeResolver{
			Results: map[string]capability.ResolveResult{
				"mcp.example.com": {IPs: []string{"203.0.113.20"}},
			},
		}, exec.ResolveQuery(policy.ExecutionPolicy{}, policy.DNSOptions{})),
		// tls_inspect is in the subdomain strategy chain; the fake emits nothing.
		"tls_inspect": exec.TLS(&capability.FakeTLSInspector{}, exec.TLSQuery(policy.ExecutionPolicy{}, policy.TLSOptions{})),
		"asn_resolve": exec.ASN(fakeASNResolver{}),
	}
}

type fakeASNResolver struct{}

func (fakeASNResolver) ResolveIP(ctx context.Context, ip string) (*capability.ASNRecord, error) {
	return &capability.ASNRecord{ASN: 64512, Prefixes: []string{"203.0.113.0/24"}}, nil
}

func (fakeASNResolver) ResolveASN(ctx context.Context, asn uint32) (*capability.ASNRecord, error) {
	return &capability.ASNRecord{ASN: asn, Prefixes: []string{"203.0.113.0/26"}}, nil
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func toFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	}
	return 0
}

func contentText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	return ""
}

// TestMCPHTTPAuth verifies the /mcp route enforces the same Bearer token
// as REST when one is configured (M5: 同端口、同鉴权).
func TestMCPHTTPAuth(t *testing.T) {
	rt := newRuntime(t, "secret-token", mcpScanExecs())

	req, err := http.NewRequest(http.MethodPost, rt.srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := rt.srv.Client().Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	req.Header.Set("Authorization", "Bearer secret-token")
	resp, err = rt.srv.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.NotEqual(t, http.StatusUnauthorized, resp.StatusCode, "valid token must pass the gate")
}
