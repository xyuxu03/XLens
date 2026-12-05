package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func testServices(store *storage.Store) *service.Services {
	return service.New(store, store, store, nil, nil, nil, nil)
}

func testAudit(store *storage.Store) *platform.AuditService {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return platform.NewAuditService(store, log)
}

func callRequest(name, arguments string) *sdkmcp.CallToolRequest {
	return &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{
		Name: name, Arguments: json.RawMessage(arguments),
	}}
}

func callAudits(t *testing.T, store *storage.Store) []*audit.Entry {
	t.Helper()
	entries, err := store.ListAudit(context.Background(), audit.Query{Action: audit.ActionMCPToolCall})
	require.NoError(t, err)
	return entries
}

func decodeCallDetail(t *testing.T, entry *audit.Entry) audit.ToolCallDetail {
	t.Helper()
	var detail audit.ToolCallDetail
	require.NoError(t, json.Unmarshal([]byte(entry.Detail), &detail))
	return detail
}

func TestCatalogMatchesRegisteredTools(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	server := NewServerWithPolicy(testServices(storagetest.Open(t)), "test", nil)
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close() //nolint:errcheck

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "catalog-test", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close() //nolint:errcheck
	registered, err := clientSession.ListTools(ctx, nil)
	require.NoError(t, err)

	catalog := Catalog()
	require.Len(t, registered.Tools, len(catalog))
	byName := make(map[string]*sdkmcp.Tool, len(registered.Tools))
	for _, tool := range registered.Tools {
		_, duplicate := byName[tool.Name]
		require.False(t, duplicate, "duplicate registered tool %s", tool.Name)
		byName[tool.Name] = tool
	}
	require.Len(t, byName, len(catalog))
	for _, descriptor := range catalog {
		registeredTool, ok := byName[descriptor.Name]
		require.True(t, ok, "catalog tool %s is not registered", descriptor.Name)
		require.Equal(t, descriptor.Description, registeredTool.Description)
		require.NotNil(t, registeredTool.Annotations)
		require.Equal(t, descriptor.ReadOnly, registeredTool.Annotations.ReadOnlyHint)
		require.NotEqual(t, descriptor.ReadOnly, descriptor.Mutating)
	}

	// Callers cannot mutate the canonical catalog through the returned slice.
	catalog[0].Name = "drift"
	require.NotEqual(t, "drift", Catalog()[0].Name)
}

func TestDeleteProjectRequiresExplicitAuthorization(t *testing.T) {
	descriptor, ok := LookupTool("delete_project")
	require.True(t, ok)
	require.False(t, descriptor.DefaultEnabled, "delete_project must be disabled by default")

	next := func(context.Context, string, sdkmcp.Request) (sdkmcp.Result, error) {
		return &sdkmcp.CallToolResult{}, nil
	}

	t.Run("default policy denies", func(t *testing.T) {
		policy := NewPolicyWithStore(nil, nil)
		called := false
		handler := policy.Middleware()(func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			called = true
			return next(ctx, method, req)
		})
		_, err := handler(context.Background(), "tools/call", callRequest("delete_project", `{"id":"proj-1"}`))
		require.ErrorIs(t, err, ErrToolDisabled)
		require.False(t, called)
	})

	t.Run("explicit allowed tools permits after enablement", func(t *testing.T) {
		ctx := context.Background()
		policy := NewPolicyWithStore(nil, nil)
		require.NoError(t, policy.SetToolEnabled(ctx, "delete_project", true))
		principalCtx := auth.WithMCPPrincipal(ctx, &auth.Principal{
			Kind: user.RoleAdmin, AllowedTools: []string{"delete_project"},
		})
		called := false
		handler := policy.Middleware()(func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			called = true
			return next(ctx, method, req)
		})
		_, err := handler(principalCtx, "tools/call", callRequest("delete_project", `{"id":"proj-1"}`))
		require.NoError(t, err)
		require.True(t, called)
	})
}

func TestPolicyConfigPersistsAcrossInstances(t *testing.T) {
	ctx := context.Background()
	store := storagetest.Open(t)
	policy := NewPolicy(testServices(store))
	require.True(t, policy.Persistent())

	initial, err := policy.Config(ctx)
	require.NoError(t, err)
	require.True(t, initial.Enabled)
	require.Len(t, initial.Tools, len(Catalog()))

	require.NoError(t, policy.SetEnabled(ctx, false))
	require.NoError(t, policy.SetToolEnabled(ctx, "create_project", false))
	require.ErrorIs(t, policy.SetToolEnabled(ctx, "not_a_tool", false), ErrUnknownTool)

	restored := NewPolicy(testServices(store))
	cfg, err := restored.Config(ctx)
	require.NoError(t, err)
	require.False(t, cfg.Enabled)
	for _, tool := range cfg.Tools {
		if tool.Name == "create_project" {
			require.False(t, tool.Enabled)
			return
		}
	}
	t.Fatal("create_project missing from policy config")
}

func TestMiddlewareViewerPolicyAndSafeAudit(t *testing.T) {
	ctx := context.Background()
	store := storagetest.Open(t)
	policy := NewPolicyWithStore(store, testAudit(store))
	viewerCtx := auth.WithMCPPrincipal(audit.WithActor(WithTransport(ctx, TransportHTTP), "viewer", audit.KindUser), &auth.Principal{
		Kind: user.RoleViewer, Username: "viewer",
	})
	called := 0
	next := func(context.Context, string, sdkmcp.Request) (sdkmcp.Result, error) {
		called++
		return &sdkmcp.CallToolResult{StructuredContent: map[string]string{"result": "secret-result"}}, nil
	}
	handler := policy.Middleware()(next)

	const arguments = `{"project_id":"proj_safe","auth":{"headers":{"Authorization":"Bearer super-secret"},"cookies":"session=secret-cookie"}}`
	_, err := handler(viewerCtx, "tools/call", callRequest("create_project", arguments))
	require.ErrorIs(t, err, ErrViewerReadOnly)
	require.Zero(t, called, "viewer write must not reach the handler")

	entries := callAudits(t, store)
	require.Len(t, entries, 1)
	entry := entries[0]
	require.Equal(t, "viewer", entry.Actor)
	require.Equal(t, audit.KindUser, entry.ActorKind)
	require.Equal(t, audit.ActionMCPToolCall, entry.Action)
	require.Equal(t, "mcp_tool", entry.ObjectType)
	require.Equal(t, "create_project", entry.ObjectID)
	detail := decodeCallDetail(t, entry)
	require.Equal(t, audit.OutcomeDenied, detail.Outcome)
	require.Equal(t, "viewer_read_only", detail.Reason)
	require.Equal(t, TransportHTTP, detail.Transport)
	require.GreaterOrEqual(t, detail.DurationMS, int64(0))
	require.Equal(t, "proj_safe", detail.ProjectID)
	require.Len(t, detail.ParamsSHA256, 64)
	for _, forbidden := range []string{"super-secret", "secret-cookie", "Authorization", "secret-result"} {
		require.NotContains(t, entry.Detail, forbidden)
	}

	// The same viewer can execute a read-only catalogued tool unchanged.
	result, err := handler(viewerCtx, "tools/call", callRequest("list_projects", `{}`))
	require.NoError(t, err)
	require.False(t, result.(*sdkmcp.CallToolResult).IsError)
	require.Equal(t, 1, called)
}

func TestMiddlewareEnablementAndOutcomes(t *testing.T) {
	t.Run("global disabled", func(t *testing.T) {
		store := storagetest.Open(t)
		policy := NewPolicyWithStore(store, testAudit(store))
		require.NoError(t, policy.SetEnabled(context.Background(), false))
		called := false
		handler := policy.Middleware()(func(context.Context, string, sdkmcp.Request) (sdkmcp.Result, error) {
			called = true
			return &sdkmcp.CallToolResult{}, nil
		})
		_, err := handler(context.Background(), "tools/call", callRequest("list_projects", `{}`))
		require.ErrorIs(t, err, ErrMCPDisabled)
		require.False(t, called)
		entries := callAudits(t, store)
		require.Len(t, entries, 1)
		detail := decodeCallDetail(t, entries[0])
		require.Equal(t, audit.OutcomeDenied, detail.Outcome)
		require.Equal(t, "global_disabled", detail.Reason)

		// Non-tool MCP methods are not intercepted or audited.
		called = false
		_, err = handler(context.Background(), "tools/list", callRequest("list_projects", `{}`))
		require.NoError(t, err)
		require.True(t, called)
		require.Len(t, callAudits(t, store), 1)
	})

	t.Run("tool disabled", func(t *testing.T) {
		store := storagetest.Open(t)
		policy := NewPolicyWithStore(store, testAudit(store))
		require.NoError(t, policy.SetToolEnabled(context.Background(), "list_projects", false))
		called := false
		handler := policy.Middleware()(func(context.Context, string, sdkmcp.Request) (sdkmcp.Result, error) {
			called = true
			return &sdkmcp.CallToolResult{}, nil
		})
		_, err := handler(context.Background(), "tools/call", callRequest("list_projects", `{}`))
		require.ErrorIs(t, err, ErrToolDisabled)
		require.False(t, called)
		entries := callAudits(t, store)
		require.Len(t, entries, 1)
		detail := decodeCallDetail(t, entries[0])
		require.Equal(t, audit.OutcomeDenied, detail.Outcome)
		require.Equal(t, "tool_disabled", detail.Reason)
	})

	t.Run("success and execution errors", func(t *testing.T) {
		for _, test := range []struct {
			name    string
			next    sdkmcp.MethodHandler
			outcome string
		}{
			{name: "success", outcome: audit.OutcomeSuccess, next: func(context.Context, string, sdkmcp.Request) (sdkmcp.Result, error) {
				return &sdkmcp.CallToolResult{}, nil
			}},
			{name: "tool result error", outcome: audit.OutcomeError, next: func(context.Context, string, sdkmcp.Request) (sdkmcp.Result, error) {
				return &sdkmcp.CallToolResult{IsError: true}, nil
			}},
			{name: "protocol error", outcome: audit.OutcomeError, next: func(context.Context, string, sdkmcp.Request) (sdkmcp.Result, error) {
				return nil, errors.New("sensitive execution error")
			}},
		} {
			t.Run(test.name, func(t *testing.T) {
				store := storagetest.Open(t)
				policy := NewPolicyWithStore(store, testAudit(store))
				handler := policy.Middleware()(test.next)
				_, _ = handler(context.Background(), "tools/call", callRequest("list_projects", `{}`))
				entries := callAudits(t, store)
				require.Len(t, entries, 1)
				detail := decodeCallDetail(t, entries[0])
				require.Equal(t, test.outcome, detail.Outcome)
				require.GreaterOrEqual(t, detail.DurationMS, int64(0))
				require.False(t, strings.Contains(entries[0].Detail, "sensitive execution error"))
			})
		}
	})

	t.Run("ordinary local mutation remains enabled", func(t *testing.T) {
		policy := NewPolicyWithStore(nil, nil)
		called := false
		handler := policy.Middleware()(func(context.Context, string, sdkmcp.Request) (sdkmcp.Result, error) {
			called = true
			return &sdkmcp.CallToolResult{}, nil
		})
		_, err := handler(context.Background(), "tools/call", callRequest("create_project", `{}`))
		require.NoError(t, err)
		require.True(t, called)
	})
}

func TestHTTPMiddlewareViewerAndTransport(t *testing.T) {
	store := storagetest.Open(t)
	services := testServices(store)
	policy := NewPolicy(services)
	mcpHandler := HTTPHandlerWithPolicy(services, "test", policy)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithMCPPrincipal(r.Context(), &auth.Principal{Kind: user.RoleViewer, Username: "viewer"})
		ctx = audit.WithActor(ctx, "viewer", audit.KindUser)
		mcpHandler.ServeHTTP(w, r.WithContext(ctx))
	})
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "http-policy-test", Version: "test"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{Endpoint: httpServer.URL}, nil)
	require.NoError(t, err)
	defer session.Close() //nolint:errcheck

	result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "list_projects", Arguments: map[string]any{}})
	require.NoError(t, err)
	require.False(t, result.IsError)
	_, err = session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "create_project", Arguments: map[string]any{
		"name": "must-not-be-created", "auth": map[string]any{"cookies": "session=do-not-audit"},
	}})
	require.Error(t, err)
	require.Contains(t, err.Error(), ErrViewerReadOnly.Error())
	projects, listErr := services.Projects.List(context.Background())
	require.NoError(t, listErr)
	require.Empty(t, projects, "denied viewer write must not create a project")

	entries := callAudits(t, store)
	require.Len(t, entries, 2)
	seen := make(map[string]audit.ToolCallDetail, 2)
	for _, entry := range entries {
		detail := decodeCallDetail(t, entry)
		seen[entry.ObjectID] = detail
		require.Equal(t, "viewer", entry.Actor)
		require.Equal(t, TransportHTTP, detail.Transport)
		require.NotEmpty(t, detail.SessionID)
		require.NotContains(t, entry.Detail, "do-not-audit")
	}
	require.Equal(t, audit.OutcomeSuccess, seen["list_projects"].Outcome)
	require.Equal(t, audit.OutcomeDenied, seen["create_project"].Outcome)
	require.Equal(t, "viewer_read_only", seen["create_project"].Reason)
}
