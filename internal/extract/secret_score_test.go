package extract

import "testing"

func TestScoreSecret(t *testing.T) {
	cases := []struct {
		name, kind, value, wantConf, wantRisk string
	}{
		{"aws", "aws-access-key-id", "AKIAIOSFODNN7EXAMPLE", "high", "high"},
		{"github", "github-token", "ghp_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "high", "high"},
		{"stripe publishable", "stripe-key", "pk_live_ABCDEFGHIJKLMNOPQRSTUV", "low", "low"},
		{"stripe secret", "stripe-key", "sk_live_ABCDEFGHIJKLMNOPQRSTUV", "high", "high"},
		{"placeholder", "generic-secret", "adminpassword", "low", "low"},
		{"js fragment", "generic-secret", "),$?Re.createElement(", "low", "low"},
		{"plausible", "generic-secret", "aB3xYz9KqLm2QwEr", "medium", "medium"},
		{"empty", "generic-secret", "", "low", "low"},
		{"jwt", "jwt", "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.abc.def", "medium", "medium"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conf, risk := scoreSecret(tc.kind, tc.value)
			if conf != tc.wantConf || risk != tc.wantRisk {
				t.Fatalf("got (%s,%s), want (%s,%s)", conf, risk, tc.wantConf, tc.wantRisk)
			}
		})
	}
}
