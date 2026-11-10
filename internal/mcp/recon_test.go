package mcp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
)

func TestCompactAssetMarksSubdomainConfidence(t *testing.T) {
	require.Equal(t, "www.example.com [resolved]", compactAsset(&asset.Asset{Type: asset.TypeSubdomain, Value: "www.example.com", Source: "resolve"}))
	require.Equal(t, "old.example.com [candidate:waybackarchive]", compactAsset(&asset.Asset{Type: asset.TypeSubdomain, Value: "old.example.com", Source: "waybackarchive"}))
}

func TestCapabilityPipeline(t *testing.T) {
	for capability, want := range map[string]string{
		"subdomain": "subdomain_enum", "resolve": "dns", "port": "port_scan",
		"web": "http_probe", "tls": "tls_inspect", "crawl": "crawl", "nuclei": "vulnerability_scan",
	} {
		got, err := capabilityPipeline(capability)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	_, err := capabilityPipeline("everything")
	require.Error(t, err)
}

func TestReconCoreStagesIncludeBoundedSANExpansion(t *testing.T) {
	for _, name := range []string{"san_resolve", "san_port", "san_http"} {
		require.True(t, reconCoreStage(name), name)
	}
}

func TestReconModeAndRate(t *testing.T) {
	strategy, params, err := reconMode("quick")
	require.NoError(t, err)
	require.Equal(t, "web", strategy)
	require.NotNil(t, params)
	require.True(t, params.NoBrute, "quick skips the slow dictionary brute")

	strategy, params, err = reconMode("standard")
	require.NoError(t, err)
	require.Equal(t, "web", strategy)
	require.Nil(t, params)

	strategy, _, err = reconMode("deep")
	require.NoError(t, err)
	require.Equal(t, "full", strategy)

	_, _, err = reconMode("everything")
	require.Error(t, err)

	for input, want := range map[string]string{"slow": "stealth", "normal": "normal", "fast": "aggressive"} {
		got, err := reconRate(input)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	_, err = reconRate("ludicrous")
	require.Error(t, err)
}
