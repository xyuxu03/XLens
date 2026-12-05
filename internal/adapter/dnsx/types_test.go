package dnsx

import (
	"context"
	"testing"
	"time"

	dnsxlib "github.com/projectdiscovery/dnsx/libs/dnsx"
	"github.com/projectdiscovery/retryabledns"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// TestDefaultQueryTypesIsAAndAAAA pins the resolver default: a query without
// explicit types asks for BOTH address families, so IPv6-only names still
// resolve. The bulk accelerator (bulkdns) already resolves A+AAAA, and the
// pool key must describe the same question set.
func TestDefaultQueryTypesIsAAndAAAA(t *testing.T) {
	require.Equal(t, []string{"A", "AAAA"}, defaultQueryTypes())
}

// TestPoolKeyMatchesDefaultedTypes guards the pool-key consistency: the key
// is always built from the DEFAULTED type list (Resolve never passes an
// omitted list straight through), so an implicit-default query and an
// explicit A+AAAA query share one pool entry, while any other explicit type
// set gets its own.
func TestPoolKeyMatchesDefaultedTypes(t *testing.T) {
	resolvers := []string{"192.0.2.53:53"}
	def := defaultQueryTypes()

	require.Equal(t, def, withDefaultTypes(nil))
	require.Equal(t,
		dnsPoolKey(resolvers, def, time.Second),
		dnsPoolKey(resolvers, withDefaultTypes(nil), time.Second),
		"omitted types must pool with the A+AAAA default")
	require.Equal(t,
		dnsPoolKey(resolvers, def, time.Second),
		dnsPoolKey(resolvers, []string{"A", "AAAA"}, time.Second))
	require.NotEqual(t,
		dnsPoolKey(resolvers, def, time.Second),
		dnsPoolKey(resolvers, []string{"AAAA", "A"}, time.Second),
		"the key is order-sensitive (existing behavior): a reordered list builds its own client")
	require.NotEqual(t,
		dnsPoolKey(resolvers, def, time.Second),
		dnsPoolKey(resolvers, []string{"A"}, time.Second),
		"a narrowed explicit query must not reuse the default client")
	require.NotEqual(t,
		dnsPoolKey(resolvers, def, time.Second),
		dnsPoolKey(resolvers, def, 2*time.Second))
}

// TestExplicitTypesArePreserved pins that explicit q.Types pass through
// verbatim: the adapter only fills the gap, it never rewrites a configured
// type list (PTR/CNAME/etc. behavior is unchanged).
func TestExplicitTypesArePreserved(t *testing.T) {
	for _, types := range [][]string{
		{"A"},
		{"AAAA"},
		{"PTR"},
		{"A", "AAAA"},
		{"CNAME", "A"},
	} {
		require.Equal(t, types, withDefaultTypes(types))
	}
	// Unknown type names still fail loudly at query time (existing behavior).
	_, err := toQuestionTypes([]string{"NOT_A_TYPE"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "bad question type")
}

func TestResolveAppliesDefaultWithoutError(t *testing.T) {
	ad, err := New(Config{Timeout: time.Second, Concurrency: 1}, nil)
	require.NoError(t, err)
	var queries []string
	ad.queryMultiple = func(_ *dnsxlib.DNSX, name string) (*retryabledns.DNSData, error) {
		queries = append(queries, name)
		return &retryabledns.DNSData{StatusCode: "NXDOMAIN"}, nil
	}
	err = ad.Resolve(context.Background(), capability.ResolveQuery{Names: []string{"one.example"}},
		func(capability.ResolveResult) error { return nil })
	require.NoError(t, err)
	require.Equal(t, []string{"one.example"}, queries, "the defaulted A+AAAA path executes the native resolve")
}

func TestResolveAppliesExplicitTypesWithoutError(t *testing.T) {
	ad, err := New(Config{Timeout: time.Second, Concurrency: 1}, nil)
	require.NoError(t, err)
	ad.queryMultiple = func(_ *dnsxlib.DNSX, _ string) (*retryabledns.DNSData, error) {
		return &retryabledns.DNSData{PTR: []string{"one.example"}}, nil
	}
	var got []capability.ResolveResult
	err = ad.Resolve(context.Background(), capability.ResolveQuery{
		Names: []string{"192.0.2.10"}, Types: []string{"PTR"},
	}, func(res capability.ResolveResult) error {
		got = append(got, res)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, []string{"one.example"}, got[0].PTRs)
}
