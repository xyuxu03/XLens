package extract

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMineJSAbsoluteSameSitePolicy pins the absolute-reference recall boundary:
// the JS file's own host plus its registrable domain (eTLD+1) and subdomains
// are accepted; a different registrable domain, non-HTTP(S), userinfo, or an
// empty host is dropped.
func TestMineJSAbsoluteSameSitePolicy(t *testing.T) {
	cases := []struct {
		name  string
		jsURL string
		src   string
		want  string
	}{
		{
			name:  "exact origin",
			jsURL: "https://app.example.com/assets/app.js",
			src:   `fetch("https://app.example.com/api/orders")`,
			want:  "https://app.example.com/api/orders",
		},
		{
			name:  "api subdomain of main site",
			jsURL: "https://www.example.com/assets/app.js",
			src:   `fetch("https://api.example.com/v1/users?x=1")`,
			want:  "https://api.example.com/v1/users?x=1",
		},
		{
			name:  "apex to subdomain",
			jsURL: "https://example.com/assets/app.js",
			src:   `fetch("https://api.example.com/v1")`,
			want:  "https://api.example.com/v1",
		},
		{
			name:  "subdomain to apex",
			jsURL: "https://www.example.com/assets/app.js",
			src:   `fetch("https://example.com/v1")`,
			want:  "https://example.com/v1",
		},
		{
			name:  "different registrable domain",
			jsURL: "https://www.example.com/assets/app.js",
			src:   `fetch("https://evil.com/steal")`,
			want:  "",
		},
		{
			name:  "registrable suffix trick",
			jsURL: "https://example.com/assets/app.js",
			src:   `fetch("https://example.com.evil.com/steal")`,
			want:  "",
		},
		{
			name:  "public suffix co.uk same site",
			jsURL: "https://www.example.co.uk/assets/app.js",
			src:   `fetch("https://api.example.co.uk/v1")`,
			want:  "https://api.example.co.uk/v1",
		},
		{
			name:  "public suffix co.uk different site",
			jsURL: "https://www.example.co.uk/assets/app.js",
			src:   `fetch("https://api.example.com/v1")`,
			want:  "",
		},
		{
			name:  "case and trailing dot",
			jsURL: "https://www.example.com/assets/app.js",
			src:   `fetch("HTTPS://API.Example.COM./v1")`,
			want:  "https://api.example.com/v1",
		},
		{
			name:  "scheme and non-default port",
			jsURL: "https://www.example.com/assets/app.js",
			src:   `fetch("http://api.example.com:8080/v1")`,
			want:  "http://api.example.com:8080/v1",
		},
		{
			name:  "default port and fragment",
			jsURL: "https://www.example.com/assets/app.js",
			src:   `fetch("https://api.example.com:443/v1#section")`,
			want:  "https://api.example.com/v1",
		},
		{
			name:  "ipv4 exact",
			jsURL: "http://127.0.0.1/static/app.js",
			src:   `fetch("http://127.0.0.1:8080/api")`,
			want:  "http://127.0.0.1:8080/api",
		},
		{
			name:  "ipv4 different",
			jsURL: "http://127.0.0.1/static/app.js",
			src:   `fetch("http://127.0.0.2/api")`,
			want:  "",
		},
		{
			name:  "ipv6 exact",
			jsURL: "http://[::1]/static/app.js",
			src:   `fetch("http://[::1]:8080/api")`,
			want:  "http://[::1]:8080/api",
		},
		{
			name:  "ipv6 different",
			jsURL: "http://[::1]/static/app.js",
			src:   `fetch("http://[::2]/api")`,
			want:  "",
		},
		{
			name:  "localhost exact",
			jsURL: "http://localhost/app.js",
			src:   `fetch("http://localhost:8080/api")`,
			want:  "http://localhost:8080/api",
		},
		{
			name:  "localhost subdomain",
			jsURL: "http://localhost/app.js",
			src:   `fetch("http://api.localhost/api")`,
			want:  "",
		},
		{
			name:  "non http scheme",
			jsURL: "https://www.example.com/assets/app.js",
			src:   `fetch("ftp://api.example.com/x")`,
			want:  "",
		},
		{
			name:  "empty host",
			jsURL: "https://www.example.com/assets/app.js",
			src:   `fetch("https:///api")`,
			want:  "",
		},
		{
			name:  "userinfo never emitted",
			jsURL: "https://www.example.com/assets/app.js",
			src:   `fetch("https://user:pass@api.example.com/x")`,
			want:  "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidates := mineJS(tc.src, tc.jsURL)
			if tc.want == "" {
				require.Empty(t, candidates)
				return
			}
			require.Len(t, candidates, 1)
			require.Equal(t, "GET", candidates[0].Method)
			require.Equal(t, tc.want, candidates[0].URL)
		})
	}
}
