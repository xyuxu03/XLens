package asset

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeDomain(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"Example.COM.", "example.com"},
		{"scanme.sh", "scanme.sh"},
		{"  www.ScanMe.SH  ", "www.scanme.sh"},
		{"xn--fiqs8s.xn--55qx5d", "xn--fiqs8s.xn--55qx5d"},
	}
	for _, c := range cases {
		got, err := Normalize(TypeDomain, c.raw)
		require.NoError(t, err, c.raw)
		require.Equal(t, c.want, got)
	}
	bad := []string{"", "localhost", "no dot", "-bad.example.com", "a..b"}
	for _, raw := range bad {
		_, err := Normalize(TypeDomain, raw)
		require.Error(t, err, raw)
		require.True(t, errors.Is(err, ErrInvalidValue))
	}
}

func TestNormalizeIPAndCIDR(t *testing.T) {
	ip, err := Normalize(TypeIP, " 8.8.8.8 ")
	require.NoError(t, err)
	require.Equal(t, "8.8.8.8", ip)

	ip, err = Normalize(TypeIP, "::ffff:8.8.8.8")
	require.NoError(t, err)
	require.Equal(t, "8.8.8.8", ip)

	ip, err = Normalize(TypeIP, "2001:DB8::1")
	require.NoError(t, err)
	require.Equal(t, "2001:db8::1", ip)

	_, err = Normalize(TypeIP, "abc")
	require.Error(t, err)

	cidr, err := Normalize(TypeCIDR, "10.0.0.5/24")
	require.NoError(t, err)
	require.Equal(t, "10.0.0.0/24", cidr)

	cidr, err = Normalize(TypeCIDR, "::ffff:192.168.1.1/120")
	require.NoError(t, err)
	require.Equal(t, "192.168.1.0/24", cidr)

	_, err = Normalize(TypeCIDR, "10.0.0.5/33")
	require.Error(t, err)
}

func TestNormalizePortAndService(t *testing.T) {
	p, err := Normalize(TypePort, "8.8.8.8/53/udp")
	require.NoError(t, err)
	require.Equal(t, "8.8.8.8/53/udp", p)

	p, err = Normalize(TypePort, "8.8.8.8/53")
	require.NoError(t, err)
	require.Equal(t, "8.8.8.8/53/tcp", p)

	for _, raw := range []string{"8.8.8.8/0", "8.8.8.8/99999", "abc/53", "8.8.8.8/53/sctp", "8.8.8.8"} {
		_, err := Normalize(TypePort, raw)
		require.Error(t, err, raw)
	}

	s, err := Normalize(TypeService, "10.0.0.1/443/HTTPS")
	require.NoError(t, err)
	require.Equal(t, "10.0.0.1/443/https", s)

	// Non-HTTP services identified by the service_fingerprint capability.
	s, err = Normalize(TypeService, "10.0.0.1/22/ssh")
	require.NoError(t, err)
	require.Equal(t, "10.0.0.1/22/ssh", s)
	s, err = Normalize(TypeService, "10.0.0.1/3306/mysql")
	require.NoError(t, err)
	require.Equal(t, "10.0.0.1/3306/mysql", s)
	s, err = Normalize(TypeService, "10.0.0.1/443/FTP")
	require.NoError(t, err)
	require.Equal(t, "10.0.0.1/443/ftp", s)
	_, err = Normalize(TypeService, "10.0.0.1/6379/redis-tls")
	require.NoError(t, err)

	for _, raw := range []string{
		"10.0.0.1/443/",
		"10.0.0.1/443/1ftp",  // must start with a letter
		"10.0.0.1/443/ftp x", // no spaces
		"10.0.0.1/443/" + strings.Repeat("a", 17),
	} {
		_, err := Normalize(TypeService, raw)
		require.Error(t, err, raw)
	}
}

func TestNormalizeURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"HTTP://Example.COM:80/a", "http://example.com/a"},
		{"https://x.com:443", "https://x.com/"},
		{"https://x.com/a#frag", "https://x.com/a"},
		{"http://[::1]:8080/x?b=2&a=1", "http://[::1]:8080/x?b=2&a=1"},
		{"https://xn--e1afmkfd.xn--p1ai/", "https://xn--e1afmkfd.xn--p1ai/"},
	}
	for _, c := range cases {
		got, err := Normalize(TypeURL, c.raw)
		require.NoError(t, err, c.raw)
		require.Equal(t, c.want, got)
	}
	for _, raw := range []string{"not a url", "/relative"} {
		_, err := Normalize(TypeURL, raw)
		require.Error(t, err, raw)
	}
	got, err := Normalize(TypeURL, "ftp://x.com/")
	require.NoError(t, err)
	require.Equal(t, "ftp://x.com/", got)
}

func TestNormalizeSimpleTypes(t *testing.T) {
	v, err := Normalize(TypeTechnology, " Nginx ")
	require.NoError(t, err)
	require.Equal(t, "nginx", v)

	v, err = Normalize(TypeCDN, "Cloudflare")
	require.NoError(t, err)
	require.Equal(t, "cloudflare", v)

	v, err = Normalize(TypeWAF, "ModSecurity")
	require.NoError(t, err)
	require.Equal(t, "modsecurity", v)

	_, err = Normalize(TypeTechnology, "")
	require.Error(t, err)
}

func TestNormalizeCertificate(t *testing.T) {
	fp := "a1b2c3d4e5f60718a1b2c3d4e5f60718a1b2c3d4e5f60718a1b2c3d4e5f60718"
	v, err := Normalize(TypeCertificate, fp)
	require.NoError(t, err)
	require.Equal(t, fp, v)

	v, err = Normalize(TypeCertificate, "A1B2C3D4E5F60718A1B2C3D4E5F60718A1B2C3D4E5F60718A1B2C3D4E5F60718")
	require.NoError(t, err)
	require.Equal(t, fp, v)

	for _, raw := range []string{"", "abc", "z1b2c3d4e5f60718293a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6"} {
		_, err := Normalize(TypeCertificate, raw)
		require.Error(t, err, raw)
	}
}

func TestNormalizeASN(t *testing.T) {
	v, err := Normalize(TypeASN, "as15169")
	require.NoError(t, err)
	require.Equal(t, "AS15169", v)

	v, err = Normalize(TypeASN, "15169")
	require.NoError(t, err)
	require.Equal(t, "AS15169", v)

	for _, raw := range []string{"", "0", "abc", "-1"} {
		_, err := Normalize(TypeASN, raw)
		require.Error(t, err, raw)
	}
}

func TestNormalizeVulnerabilityAndEndpoint(t *testing.T) {
	v, err := Normalize(TypeVulnerability, "CVE-2021-44228@ScanMe.SH")
	require.NoError(t, err)
	require.Equal(t, "cve-2021-44228@scanme.sh", v)

	_, err = Normalize(TypeVulnerability, "no-target")
	require.Error(t, err)

	v, err = Normalize(TypeEndpoint, "get https://X.com/path")
	require.NoError(t, err)
	require.Equal(t, "GET https://x.com/path", v)

	_, err = Normalize(TypeEndpoint, "notaurl")
	require.Error(t, err)
}

func TestNormalizeWebApp(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"https://Example.COM:443/path?q=1#frag", "https://example.com"},
		{"http://example.com:8080/a/b", "http://example.com:8080"},
		{"example.com", "http://example.com"},
		{"HTTPS://10.0.0.1:8443/x", "https://10.0.0.1:8443"},
		{"http://[2001:db8::1]:8080/p", "http://[2001:db8::1]:8080"},
	}
	for _, c := range cases {
		got, err := Normalize(TypeWebApp, c.raw)
		require.NoError(t, err, c.raw)
		require.Equal(t, c.want, got)
	}
	bad := []string{"", "ftp://example.com", "localhost", "http://"}
	for _, raw := range bad {
		_, err := Normalize(TypeWebApp, raw)
		require.Error(t, err, raw)
		require.True(t, errors.Is(err, ErrInvalidValue))
	}
}

func TestIDDeterministic(t *testing.T) {
	a := ID("p1", TypeSubdomain, "www.scanme.sh")
	b := ID("p1", TypeSubdomain, "www.scanme.sh")
	require.Equal(t, a, b)
	require.NotEqual(t, a, ID("p2", TypeSubdomain, "www.scanme.sh"))
	require.NotEqual(t, a, ID("p1", TypeDomain, "www.scanme.sh"))

	e1 := EdgeID("p1", "src", "dst", RelResolvesTo)
	e2 := EdgeID("p1", "src", "dst", RelResolvesTo)
	require.Equal(t, e1, e2)
	require.NotEqual(t, e1, EdgeID("p1", "src", "dst", RelCnamesTo))
}
