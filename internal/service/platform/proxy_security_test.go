package platform_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestProxyCredentialsAreRedactedFromAudit(t *testing.T) {
	st := storagetest.Open(t)
	audit := platform.NewAuditService(st, servicetest.QuietLog())
	proxies := platform.NewProxyService(st, st, st, servicetest.QuietLog()).WithAudit(audit)
	proxy, err := proxies.Create(t.Context(), platform.CreateProxyRequest{
		Name: "corp", URL: "http://PROXY-USER-SENTINEL:PROXY-PASS-SENTINEL@proxy.example:8080/path?token=PROXY-QUERY-SENTINEL",
	})
	require.NoError(t, err)
	entries, err := audit.List(t.Context(), platform.AuditQueryRequest{ObjectID: proxy.ID})
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	for _, entry := range entries {
		require.NotContains(t, entry.Detail, "PROXY-USER-SENTINEL")
		require.NotContains(t, entry.Detail, "PROXY-PASS-SENTINEL")
		require.NotContains(t, entry.Detail, "PROXY-QUERY-SENTINEL")
	}
}

func TestRedactProxyURL(t *testing.T) {
	got := platform.RedactProxyURL("http://user:pass@proxy.example:8080/path?token=secret&region=cn")
	require.Equal(t, "http://proxy.example:8080/path?region=cn&token=%2A%2A%2A%2A%2A%2A", got)
}
