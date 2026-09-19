package asset

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func newTestScope(t *testing.T) *Scope {
	s, err := NewScope([]string{"ScanMe.SH", "example.com"}, []string{"192.168.0.0/16", "10.0.0.0/8"})
	require.NoError(t, err)
	return s
}

func TestScopeDomains(t *testing.T) {
	s := newTestScope(t)
	require.True(t, s.AllowsDomain("scanme.sh"))
	require.True(t, s.AllowsDomain("WWW.SCANME.SH."))
	require.True(t, s.AllowsDomain("deep.sub.scanme.sh"))
	require.False(t, s.AllowsDomain("notscanme.sh"))
	require.False(t, s.AllowsDomain("scanme.sh.evil.com"))
	require.False(t, s.AllowsDomain("other.org"))
}

func TestScopeIPs(t *testing.T) {
	s := newTestScope(t)
	require.True(t, s.Allows(TypeIP, "192.168.1.1"))
	require.True(t, s.Allows(TypeIP, "10.255.0.1"))
	require.False(t, s.Allows(TypeIP, "8.8.8.8"))
}

func TestScopeCIDR(t *testing.T) {
	s := newTestScope(t)
	require.True(t, s.Allows(TypeCIDR, "192.168.5.0/24"))
	require.False(t, s.Allows(TypeCIDR, "192.169.0.0/16"))
	require.False(t, s.Allows(TypeCIDR, "172.16.0.0/12"))
}

func TestScopePortServiceURL(t *testing.T) {
	s := newTestScope(t)
	require.True(t, s.Allows(TypePort, "192.168.1.1/443/tcp"))
	require.False(t, s.Allows(TypePort, "8.8.8.8/443/tcp"))
	require.True(t, s.Allows(TypeService, "10.1.2.3/80/http"))
	require.False(t, s.Allows(TypeService, "8.8.8.8/80/http"))

	require.True(t, s.Allows(TypeURL, "https://www.scanme.sh:8443/admin"))
	require.False(t, s.Allows(TypeURL, "https://other.org/"))
	require.True(t, s.Allows(TypeURL, "http://10.0.0.5:8080/"))
	require.False(t, s.Allows(TypeURL, "http://8.8.8.8/"))

	require.True(t, s.Allows(TypeEndpoint, "GET https://www.scanme.sh/a"))
	require.False(t, s.Allows(TypeEndpoint, "GET https://bad.org/a"))
}

func TestScopeDerivedTypesAllowed(t *testing.T) {
	s := newTestScope(t)
	require.True(t, s.Allows(TypeTechnology, "nginx"))
	require.True(t, s.Allows(TypeCertificate, "a1b2c3d4e5f60718a1b2c3d4e5f60718a1b2c3d4e5f60718a1b2c3d4e5f60718"))
	require.True(t, s.Allows(TypeASN, "AS15169"))
}

func TestNewScopeInvalid(t *testing.T) {
	_, err := NewScope([]string{"bad domain!"}, nil)
	require.Error(t, err)
	_, err = NewScope(nil, []string{"10.0.0.0/40"})
	require.Error(t, err)
}
