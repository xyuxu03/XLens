package cdn

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRuleValidateNormalizes(t *testing.T) {
	rule := Rule{
		Provider:      "  Example CDN  ",
		CIDRs:         []string{" 203.0.113.7/24 ", "2001:db8::1/32", "203.0.113.0/24"},
		CNAMESuffixes: []string{".CDN.Example.NET.", "cdn.example.net"},
		Enabled:       true,
	}
	require.NoError(t, rule.Validate())
	require.Equal(t, "Example CDN", rule.Provider)
	require.Equal(t, []string{"203.0.113.0/24", "2001:db8::/32"}, rule.CIDRs)
	require.Equal(t, []string{"cdn.example.net"}, rule.CNAMESuffixes)
}

func TestRuleValidateRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name string
		rule Rule
	}{
		{name: "provider", rule: Rule{CIDRs: []string{"203.0.113.0/24"}}},
		{name: "no criteria", rule: Rule{Provider: "test"}},
		{name: "empty cidr", rule: Rule{Provider: "test", CIDRs: []string{" "}}},
		{name: "bare ip is not cidr", rule: Rule{Provider: "test", CIDRs: []string{"203.0.113.1"}}},
		{name: "bad prefix length", rule: Rule{Provider: "test", CIDRs: []string{"203.0.113.0/33"}}},
		{name: "bad address", rule: Rule{Provider: "test", CIDRs: []string{"example.net/24"}}},
		{name: "empty suffix", rule: Rule{Provider: "test", CNAMESuffixes: []string{"."}}},
		{name: "empty label", rule: Rule{Provider: "test", CNAMESuffixes: []string{"cdn..example.net"}}},
		{name: "url is not suffix", rule: Rule{Provider: "test", CNAMESuffixes: []string{"https://cdn.example.net"}}},
		{name: "whitespace in suffix", rule: Rule{Provider: "test", CNAMESuffixes: []string{"cdn example.net"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Error(t, tt.rule.Validate())
		})
	}
}

func TestMatcherMatch(t *testing.T) {
	matcher := NewMatcher([]Rule{
		{Provider: "disabled", CIDRs: []string{"198.51.100.0/24"}, Enabled: false},
		{Provider: "Example Edge", CIDRs: []string{"203.0.113.0/24", "2001:db8::/32"}, Enabled: true},
		{Provider: "Example CNAME", CNAMESuffixes: []string{".CDN.Example.NET."}, Enabled: true},
	})

	provider, ok := matcher.Match([]string{"203.0.113.42"}, nil)
	require.True(t, ok)
	require.Equal(t, "Example Edge", provider)

	provider, ok = matcher.Match([]string{"[2001:db8::1234]"}, nil)
	require.True(t, ok)
	require.Equal(t, "Example Edge", provider)

	for _, name := range []string{"cdn.example.net", "WWW.CDN.EXAMPLE.NET.", "a.b.cdn.example.net"} {
		provider, ok = matcher.Match(nil, []string{name})
		require.True(t, ok, name)
		require.Equal(t, "Example CNAME", provider)
	}

	for _, tc := range []struct {
		ips    []string
		cnames []string
	}{
		{ips: []string{"203.0.114.1"}},
		{ips: []string{"198.51.100.1"}},
		{ips: []string{"not-an-ip", ""}},
		{cnames: []string{"notcdn.example.net"}},
		{cnames: []string{"cdn.example.net.evil.test"}},
	} {
		provider, ok = matcher.Match(tc.ips, tc.cnames)
		require.False(t, ok)
		require.Empty(t, provider)
	}
}

func TestMatcherSnapshotIsImmutable(t *testing.T) {
	rules := []Rule{{Provider: "before", CIDRs: []string{"203.0.113.0/24"}, Enabled: true}}
	matcher := NewMatcher(rules)
	rules[0].Provider = "after"
	rules[0].CIDRs[0] = "198.51.100.0/24"
	rules[0].Enabled = false

	provider, ok := matcher.Match([]string{"203.0.113.1"}, nil)
	require.True(t, ok)
	require.Equal(t, "before", provider)

	var nilMatcher *Matcher
	_, ok = nilMatcher.Match([]string{"203.0.113.1"}, nil)
	require.False(t, ok)
}
