package extract

import "strings"

// Secret confidence levels. high = well-known secret format, medium =
// plausible but unverified, low = almost certainly noise. The goal is noise
// *reduction through metadata*, not silent deletion: downstream (console,
// MCP, manual triage) can filter by confidence instead of re-implementing
// regex heuristics.
const (
	SecretConfidenceHigh   = "high"
	SecretConfidenceMedium = "medium"
	SecretConfidenceLow    = "low"
)

// ScoreSecret annotates a candidate without dropping it. Exported so the
// sensitive-content engine (internal/capability/sensitive) applies the exact
// same confidence/risk ladder as the JS secret miner instead of growing a
// second, drifting heuristic.
func ScoreSecret(kind, value string) (confidence, risk string) {
	return scoreSecret(kind, value)
}

// scoreSecret annotates a candidate without dropping it.
func scoreSecret(kind, value string) (confidence, risk string) {
	lv := strings.ToLower(strings.TrimSpace(value))
	if lv == "" {
		return SecretConfidenceLow, "low"
	}
	// Stripe publishable keys are *designed* to ship in frontends.
	if strings.HasPrefix(lv, "pk_live_") || strings.HasPrefix(lv, "pk_test_") {
		return SecretConfidenceLow, "low"
	}
	if kind == "stripe-key" {
		return SecretConfidenceHigh, "high"
	}
	if highConfidenceSecretKinds[kind] {
		return SecretConfidenceHigh, "high"
	}
	if secretPlaceholders[lv] || looksLikeCode(value) {
		return SecretConfidenceLow, "low"
	}
	return SecretConfidenceMedium, "medium"
}

// highConfidenceSecretKinds are rule IDs whose format is itself strong
// evidence (a leaked AWS key looks like AKIA…, a random base64 blob does not).
var highConfidenceSecretKinds = map[string]bool{
	"aws-access-key-id": true, "aws-secret-access-key": true,
	"google-api-key": true, "github-token": true, "gitlab-token": true,
	"slack-token": true, "private-key-block": true,
	"aliyun-access-key-id": true, "tencent-cloud-key": true,
	"db-connection-string": true, "jdbc-url": true,
	"twilio-api-key": true, "sendgrid-key": true,
}

var secretPlaceholders = map[string]bool{
	"password": true, "adminpassword": true, "secret": true, "changeme": true,
	"your-api-key": true, "your_api_key": true, "your-api-secret": true,
	"xxx": true, "test": true, "demo": true, "example": true, "sample": true,
	"apikey": true, "api-key": true, "api_key": true, "null": true, "undefined": true,
	"yourtoken": true, "placeholder": true, "replace-me": true,
}

// looksLikeCode flags values that are clearly JS/HTML fragments rather than
// credentials: minified code snippets like `),$?Re.createElement(` are the
// dominant false positives in JS secret mining.
func looksLikeCode(v string) bool {
	for _, c := range []string{
		")", "(", ";", "{", "}", "=>",
		"function", "createElement", "document.", "window.", "prototype",
	} {
		if strings.Contains(v, c) {
			return true
		}
	}
	return false
}
