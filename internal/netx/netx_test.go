package netx

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		url  string
		want string // "" = ok
	}{
		{"", ""},
		{"http://127.0.0.1:7890", ""},
		{"http://user:pass@proxy.internal:3128", ""},
		{"https://proxy.example.com:8443", ""},
		{"socks5://127.0.0.1:1080", ""},
		{"socks5://user@127.0.0.1:1080", ""},
		{"ftp://x", `unsupported proxy scheme "ftp" (supported: http, https, socks5)`},
		{"http://", "proxy url has no host"},
		{"://", "parse proxy url"},
	}
	for _, c := range cases {
		err := Validate(c.url)
		if c.want == "" {
			require.NoError(t, err, "url %q", c.url)
		} else {
			require.ErrorContains(t, err, c.want, "url %q", c.url)
		}
	}
}

func TestTransport(t *testing.T) {
	// plain
	tr, err := Transport("")
	require.NoError(t, err)
	require.Nil(t, tr.Proxy)
	require.Nil(t, tr.DialContext)

	// http proxy
	u := "http://127.0.0.1:7890"
	tr, err = Transport(u)
	require.NoError(t, err)
	require.NotNil(t, tr.Proxy)
	req, _ := http.NewRequest(http.MethodGet, "http://target.example", nil)
	pu, err := tr.Proxy(req)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:7890", pu.Host)

	// socks5 proxy → dialer-backed transport
	tr, err = Transport("socks5://127.0.0.1:1080")
	require.NoError(t, err)
	require.Nil(t, tr.Proxy)
	require.NotNil(t, tr.DialContext)

	// invalid
	_, err = Transport("gopher://x")
	require.Error(t, err)
}

func TestDialer(t *testing.T) {
	// empty → the shared direct dialer
	d, err := Dialer("")
	require.NoError(t, err)
	require.NotNil(t, d)

	// socks5
	d, err = Dialer("socks5://127.0.0.1:1080")
	require.NoError(t, err)
	_ = d // not dialing anywhere in unit tests (real path covered by e2e)

	// http is transport-only
	_, err = Dialer("http://127.0.0.1:7890")
	require.ErrorContains(t, err, "requires socks5")

	_, err = Dialer("socks5://")
	require.Error(t, err)
}

func TestScheme(t *testing.T) {
	require.Equal(t, "", Scheme(""))
	require.Equal(t, "socks5", Scheme("SOCKS5://host:1080"))
	require.Equal(t, "http", Scheme("http://host"))
	require.Equal(t, "", Scheme("://bad"))
}

// compile-time: Transport stays a valid http.RoundTripper.
var _ http.RoundTripper = (*http.Transport)(nil)
