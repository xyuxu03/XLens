package extract

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

// Secret is one secret candidate mined from a fetched body (JS/HTML): the
// kind names the rule that matched, Value is the raw match (never redacted —
// triage needs it), From is the asset URL it was mined from and Context the
// surrounding line snippet.
type Secret struct {
	Kind    string `json:"kind"`
	Value   string `json:"value"`
	From    string `json:"from,omitempty"`
	Context string `json:"context,omitempty"`
	// Confidence/Risk annotate noise level without deleting the candidate:
	// high = well-known secret format, medium = plausible, low = almost
	// certainly noise (JS fragment, placeholder, or publishable key).
	Confidence string `json:"confidence,omitempty"`
	Risk       string `json:"risk,omitempty"`
}

// secretRule pairs a rule name with a high-precision regex. Rules favor
// precision over recall: a leaked AWS key looks like AKIA[0-9A-Z]{16}, a
// random base64 blob does not. \x60 is a backtick (template literals).
type secretRule struct {
	kind string
	re   *regexp.Regexp
}

var secretRules = []secretRule{
	{"aws-access-key-id", regexp.MustCompile(`\b(AKIA[0-9A-Z]{16})\b`)},
	{"aws-secret-access-key", regexp.MustCompile(`(?i)\baws.{0,30}?(?:secret|sk).{0,20}?["'']([A-Za-z0-9/+=]{40})["'']`)},
	{"google-api-key", regexp.MustCompile(`\b(AIza[0-9A-Za-z_\-]{35})\b`)},
	{"github-token", regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{36,255})\b`)},
	{"gitlab-token", regexp.MustCompile(`\b(glpat-[A-Za-z0-9_\-]{20,255})\b`)},
	{"slack-token", regexp.MustCompile(`\b(xox[abposr]-[A-Za-z0-9\-]{10,250})\b`)},
	{"stripe-key", regexp.MustCompile(`\b([sp]k_live_[A-Za-z0-9]{20,255})\b`)},
	{"twilio-api-key", regexp.MustCompile(`\b(SK[0-9a-fA-F]{32})\b`)},
	{"sendgrid-key", regexp.MustCompile(`\b(SG\.[A-Za-z0-9_\-]{16,64}\.[A-Za-z0-9_\-]{16,64})\b`)},
	{"private-key-block", regexp.MustCompile(`(-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP |ENCRYPTED )?PRIVATE KEY(?: BLOCK)?-----)`)},
	{"jwt", regexp.MustCompile(`\b(eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,})\b`)},
	{"jdbc-url", regexp.MustCompile(`["' ](jdbc:(?:mysql|postgres(?:ql)?|oracle|sqlserver|mariadb)://[^\s"'<>]{10,255})["' ]`)},
	{"db-connection-string", regexp.MustCompile(`["' ]((?:mysql|postgres(?:ql)?|mongodb(?:\+srv)?|redis|amqp)://[^\s"'<>:]+:[^\s"'@<>]+@[^\s"'<>]{3,255})["' ]`)},
	{"internal-url", regexp.MustCompile(`["' ](https?://(?:10\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}|192\.168\.[0-9]{1,3}\.[0-9]{1,3}|172\.(?:1[6-9]|2[0-9]|3[01])\.[0-9]{1,3}\.[0-9]{1,3})(?::[0-9]{1,5})?(?:/[^\s"'<>]{0,255})?)["' ]`)},
	{"aliyun-access-key-id", regexp.MustCompile(`\b(LTAI[A-Za-z0-9]{12,20})\b`)},
	{"tencent-cloud-key", regexp.MustCompile(`(?i)\b(?:secret)?(?:id|key)\s*[:=]\s*["'']?(AKID[A-Za-z0-9]{32,40})["'']?`)},
	{"generic-secret", regexp.MustCompile(`(?i)\b(?:api[_-]?key|apikey|secret[_-]?key|access[_-]?token|auth[_-]?token|client[_-]?secret|password|passwd|pwd)\b["'']?\s*[:=]\s*["'']([^\s"'']{12,255})["'']`)},
	{"bearer-token", regexp.MustCompile(`(?i)\b(bearer\s+[A-Za-z0-9_\-.=]{24,255})\b`)},
}

// maxSecretContext caps the context snippet around a match.
const maxSecretContext = 180

// mineSecrets extracts secret candidates from a fetched body, deduplicated
// by (kind, value).
func mineSecrets(src, fromURL string) []Secret {
	type key struct{ kind, value string }
	seen := map[key]bool{}
	var out []Secret
	for _, rule := range secretRules {
		for _, m := range rule.re.FindAllStringSubmatchIndex(src, -1) {
			groups := make([]string, len(m)/2)
			for i := range groups {
				if m[i*2] >= 0 {
					groups[i] = src[m[i*2]:m[i*2+1]]
				}
			}
			value := strings.TrimSpace(groups[len(groups)-1])
			if value == "" {
				continue
			}
			k := key{rule.kind, value}
			if seen[k] {
				continue
			}
			seen[k] = true
			lo, hi := m[0], m[1]
			ctxLo := lo - 40
			if ctxLo < 0 {
				ctxLo = 0
			}
			ctxHi := hi + 40
			if ctxHi > len(src) {
				ctxHi = len(src)
			}
			snippet := strings.TrimSpace(strings.ReplaceAll(src[ctxLo:ctxHi], "\n", " "))
			if len(snippet) > maxSecretContext {
				snippet = snippet[:maxSecretContext]
			}
			confidence, risk := scoreSecret(rule.kind, value)
			out = append(out, Secret{Kind: rule.kind, Value: value, From: fromURL, Context: snippet, Confidence: confidence, Risk: risk})
		}
	}
	return out
}

// RunSecrets fetches the JavaScript assets among the crawl records (one GET
// per JS asset, same fetch helper as the JS endpoint extractor) and mines
// secrets from their bodies.
func RunSecrets(ctx context.Context, client *http.Client, req Request) []Secret {
	seen := map[string]bool{}
	var out []Secret
	for _, r := range req.Records {
		if ctx.Err() != nil {
			break
		}
		if r.URL == "" {
			continue
		}
		for _, src := range r.InlineJS {
			out = append(out, mineSecrets(src, r.URL)...)
		}
		if !isJSAsset(r.URL) || seen[r.URL] {
			continue
		}
		seen[r.URL] = true
		body, _, ok := fetch(ctx, client, r.URL)
		if !ok {
			continue
		}
		out = append(out, mineSecrets(string(body), r.URL)...)
	}
	return out
}
