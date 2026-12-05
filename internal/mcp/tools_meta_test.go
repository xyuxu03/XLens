package mcp

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestListCapabilitiesConcurrentVulnRefresh is the MCP-side regression for
// the nuclei-runtime data race: the capabilities tool reads
// VulnConfigured/VulnTemplateDirs through the same Services accessors the
// REST refresh path writes, so concurrent template refreshes and tool calls
// must be race-free under -race.
func TestListCapabilitiesConcurrentVulnRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	svc := testServices(storagetest.Open(t))
	svc.VulnTemplateDirs = []string{"rules/nuclei"}

	server := NewServerWithPolicy(svc, "test", nil)
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer func() { _ = serverSession.Close() }()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "race-test", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer func() { _ = clientSession.Close() }()

	// Writer goroutine: the primitive ops behind every template refresh
	// (upload/sync/enable-disable).
	refreshDone := make(chan struct{})
	go func() {
		defer close(refreshDone)
		for i := 0; i < 50; i++ {
			svc.SetVulnConfigured(i%2 == 0)
			svc.EnsureVulnTemplateDir("rules/nuclei")
			svc.EnsureVulnTemplateDir("custom-rules")
		}
	}()

	var calls sync.WaitGroup
	var failed atomic.Bool
	for i := 0; i < 3; i++ {
		calls.Add(1)
		go func() {
			defer calls.Done()
			for j := 0; j < 10; j++ {
				res, err := clientSession.CallTool(ctx, &sdkmcp.CallToolParams{Name: "list_capabilities", Arguments: map[string]any{}})
				if err != nil || res.IsError {
					failed.Store(true)
					return
				}
			}
		}()
	}
	calls.Wait()
	<-refreshDone
	require.False(t, failed.Load(), "concurrent list_capabilities calls failed")

	// Duplicate-root guard: the refreshed runtime lists each dir once.
	_, dirs := svc.VulnRuntime()
	require.Equal(t, []string{"rules/nuclei", "custom-rules"}, dirs)
}
