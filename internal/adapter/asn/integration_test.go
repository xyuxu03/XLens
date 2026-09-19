package asn_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/asn"
)

func TestIntegrationCymruResolve(t *testing.T) {
	if os.Getenv("XL_IT_NETWORK") == "" {
		t.Skip("set XL_IT_NETWORK=1 to run network integration tests")
	}
	adapter, err := asn.New(asn.Config{QueriesPerMinute: 600}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rec, err := adapter.ResolveIP(ctx, "8.8.8.8")
	require.NoError(t, err)
	require.EqualValues(t, 15169, rec.ASN)
	require.Equal(t, "US", rec.Country)
	require.NotEmpty(t, rec.Prefixes)

	org, err := adapter.ResolveASN(ctx, rec.ASN)
	require.NoError(t, err)
	require.NotEmpty(t, org.Org)
}
