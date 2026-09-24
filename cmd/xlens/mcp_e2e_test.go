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
// streamable-HTTP transport served by the full in-process runtime (embedded SQLite) (M5 acceptance:
// 建项目 → estimate → 确认 → 扫描 → 查询 → 画像, development-plan M5).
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

	// 2. list_projects / meta tools.
	require.NotEmpty(t, call("list_projects", map[string]any{}))
	require.NotEmpty(t, call("list_pipelines", map[string]any{}))
	require.NotEmpty(t, call("list_policies", map[string]any{}))
	require.NotEmpty(t, call("list_capabilities", map[string]any{}))

	// 3. estimate_scan on an over-budget CIDR → requires confirmation.
	est := obj(call("estimate_scan", map[string]any{
		"project_id": projectID, "pipeline": "port_scan", "targets": []string{"10.0.0.0/8"},
	}))
	require.True(t, toBool(est["requires_confirmation"]))

	// 4. create_scan without confirm → estimate returned, no scan.
	denied := obj(call("create_scan", map[string]any{
		"project_id": projectID, "pipeline": "port_scan", "targets": []string{"10.0.0.0/8"},
	}))
	require.True(t, toBool(denied["requires_confirmation"]))
	require.Nil(t, denied["scan"])

	// 5. A small scan runs to completion through the real persistent queue.
	scan := obj(call("scan_domain", map[string]any{
		"project_id": projectID, "target": "mcp.example.com", "preset": "normal",
	}))
	scanMap, _ := scan["scan"].(map[string]any)
	require.NotNil(t, scanMap)
	scanID, _ := scanMap["id"].(string)
	require.NotEmpty(t, scanID)

	waitTerminal := func() map[string]any {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			got := obj(call("get_scan", map[string]any{"scan_id": scanID}))
			st, _ := got["status"].(string)
			switch st {
			case "completed":
				return got
			case "failed", "cancelled":
				t.Fatalf("scan terminal status %s: %v", st, got)
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("scan did not complete in time")
		return nil
	}
	done := waitTerminal()
	progress, _ := done["progress"].(map[string]any)
	require.Greater(t, toFloat(progress["findings"]), 0.0, "findings backfilled")

	// 6. Events (incremental) and results.
	evObj := obj(call("get_scan_events", map[string]any{"scan_id": scanID}))
	evList, ok := evObj["events"].([]any)
	require.True(t, ok && len(evList) > 0, "scan events")
	require.Contains(t, evObj, "last_seq", "events envelope carries last_seq")
	results := obj(call("get_scan_results", map[string]any{"scan_id": scanID, "limit": 50}))
	require.NotEmpty(t, results["items"], "paginated items")
	require.Greater(t, toFloat(results["total"]), 0.0, "total in the envelope")
	require.Contains(t, results, "has_more")

	// 7. Queries and profile (M5.1 envelope + compact defaults).
	assetsPage := obj(call("list_assets", map[string]any{
		"project_id": projectID, "type": "subdomain",
	}))
	asList, ok := assetsPage["items"].([]any)
	require.True(t, ok && len(asList) > 0, "compact subdomain values via list_assets")
	require.Greater(t, toFloat(assetsPage["total"]), 0.0, "list_assets envelope total")
	verbosePage := obj(call("list_assets", map[string]any{
		"project_id": projectID, "type": "subdomain", "verbose": true,
	}))
	fullItems, _ := verbosePage["items"].([]any)
	require.NotEmpty(t, fullItems, "verbose records")
	require.Contains(t, obj(fullItems[0]), "id", "verbose record keeps full fields")
	profile := obj(call("get_domain_profile", map[string]any{"project_id": projectID, "root": "example.com"}))
	subList, ok := profile["subdomains"].([]any)
	require.True(t, ok && len(subList) > 0, "compact profile groups are value arrays")

	// 7b. Discovery feed: incremental asset_discovered cursor paging.
	feed := obj(call("get_discovered_assets", map[string]any{"discovery_id": scanID}))
	feedItems, _ := feed["items"].([]any)
	require.NotEmpty(t, feedItems, "discovered-asset feed")
	require.Contains(t, feed, "last_seq")
	d2 := obj(call("get_discovered_assets", map[string]any{"discovery_id": scanID, "since_seq": toFloat(feed["last_seq"])}))
	feed2, _ := d2["items"].([]any)
	require.Empty(t, feed2, "since_seq cursor returns only new discoveries")

	// 8. Lifecycle on a terminal scan errors cleanly (tool error, not a
	// transport error).
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "resume_scan", Arguments: map[string]any{"scan_id": scanID},
	})
	require.NoError(t, err)
	require.True(t, res.IsError, "resume on completed scan must be a tool error")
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

	// One project so the list/lookup tools have data to return.
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "create_project", Arguments: map[string]any{
		"name": "shape-it", "scope_domains": []string{"example.com"},
	}})
	require.NoError(t, err)
	require.False(t, res.IsError)

	tools := []string{
		"list_projects", "list_scans", "list_discoveries", "list_strategies",
		"list_pipelines", "list_policies", "list_capabilities", "list_converters",
		"list_custom_pipelines", "list_schedules",
	}
	for _, name := range tools {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
		require.NoError(t, err, name)
		require.False(t, res.IsError, "tool %s errored", name)
		_, isObj := res.StructuredContent.(map[string]any)
		require.True(t, isObj, "tool %s structuredContent must be an object, got %T", name, res.StructuredContent)
	}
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

func toBool(v any) bool {
	b, _ := v.(bool)
	return b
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
