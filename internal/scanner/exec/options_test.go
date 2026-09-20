package exec

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/policy"
)

func TestQueryBuilders(t *testing.T) {
	e := policy.ExecutionPolicy{Concurrency: 200, PPS: 5000, Timeout: 5 * time.Second}

	rq := ResolveQuery(e, policy.DNSOptions{Resolvers: []string{"1.1.1.1"}, Types: []string{"A"}, DropWildcard: true})
	require.Equal(t, 200, rq.Concurrency)
	require.Equal(t, 5*time.Second, rq.Timeout)
	require.True(t, rq.DropWildcard)
	require.Equal(t, []string{"1.1.1.1"}, rq.Resolvers)

	pq := PortQuery(e, policy.PortOptions{Ports: "22,80,443", Mode: "syn"})
	require.Equal(t, 5000, pq.Rate)
	require.Equal(t, "22,80,443", pq.Ports)
	require.Equal(t, "syn", pq.Mode)

	hq := HTTPQuery(e, policy.HTTPOptions{TechDetect: true, FollowRedirects: true})
	require.Equal(t, 200, hq.Threads)
	require.True(t, hq.TechDetect)

	tq := TLSQuery(e, policy.TLSOptions{SNI: "a.example.com"})
	require.Equal(t, 200, tq.Concurrency)
	require.Equal(t, "a.example.com", tq.SNI)

	sq := SubdomainQuery(e, policy.SubdomainOptions{Sources: []string{"crtsh"}})
	require.Equal(t, []string{"crtsh"}, sq.Sources)
	require.Equal(t, 5*time.Second, sq.Timeout)
}
