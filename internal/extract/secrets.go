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

// SecretRuleSpec is the canonical, single-source definition of one built-in
// secret rule. The JS secret miner below and the standalone sensitive-content
// engine (internal/capability/sensitive) both compile from this list, so the
// console scanner and the JS mining path can never drift apart.
//
// Rules favor precision over recall: a leaked AWS key looks like
// AKIA[0-9A-Z]{16}, a random base64 blob does not. \x60 is a backtick
// (template literals).
type SecretRuleSpec struct {
	// ID is the stable rule identifier (== Secret.Kind).
	ID string
	// Name is the human-facing rule title.
	Name string
	// Pattern is the RE2 full expression. The secret value is taken from the
	// last non-empty capture group (mineSecrets semantics).
	Pattern string
	// Keywords are lowercase literals any match is guaranteed to contain.
	// The sensitive engine uses them for an Aho-Corasick prefilter; an empty
	// list means that rule always takes the full-scan path there.
	Keywords []string
	// Severity is the sensitive-engine default severity tier:
	// info|low|medium|high|critical.
	Severity string
	// Description is one short operator-facing sentence.
	Description string
}

// builtInSecretRuleSpecs is the single source of truth for the built-in
// secret rules. Order is preserved in both compiled consumers, so output
// ordering of mineSecrets is stable.
var builtInSecretRuleSpecs = []SecretRuleSpec{
	{
		ID:          "aws-access-key-id",
		Name:        "AWS Access Key ID",
		Pattern:     `\b(AKIA[0-9A-Z]{16})\b`,
		Keywords:    []string{"akia"},
		Severity:    "critical",
		Description: "AWS access key id (20-character AKIA-prefixed credential).",
	},
	{
		ID:          "aws-secret-access-key",
		Name:        "AWS Secret Access Key",
		Pattern:     `(?i)\baws.{0,30}?(?:secret|sk).{0,20}?["'']([A-Za-z0-9/+=]{40})["'']`,
		Keywords:    []string{"aws"},
		Severity:    "critical",
		Description: "40-character secret material assigned to an AWS credential nearby.",
	},
	{
		ID:          "google-api-key",
		Name:        "Google API Key",
		Pattern:     `\b(AIza[0-9A-Za-z_\-]{35})\b`,
		Keywords:    []string{"aiza"},
		Severity:    "high",
		Description: "Google Cloud API key (AIza-prefixed).",
	},
	{
		ID:          "github-token",
		Name:        "GitHub Token",
		Pattern:     `\b(gh[pousr]_[A-Za-z0-9]{36,255})\b`,
		Keywords:    []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_"},
		Severity:    "critical",
		Description: "GitHub personal access / OAuth / app token (gh?_ prefix).",
	},
	{
		ID:          "gitlab-token",
		Name:        "GitLab Token",
		Pattern:     `\b(glpat-[A-Za-z0-9_\-]{20,255})\b`,
		Keywords:    []string{"glpat-"},
		Severity:    "high",
		Description: "GitLab personal access token (glpat- prefix).",
	},
	{
		ID:          "slack-token",
		Name:        "Slack Token",
		Pattern:     `\b(xox[abposr]-[A-Za-z0-9\-]{10,250})\b`,
		Keywords:    []string{"xox"},
		Severity:    "high",
		Description: "Slack bot/user token (xox?- prefix).",
	},
	{
		ID:          "stripe-key",
		Name:        "Stripe Key",
		Pattern:     `\b([sp]k_live_[A-Za-z0-9]{20,255})\b`,
		Keywords:    []string{"sk_live_", "pk_live_"},
		Severity:    "high",
		Description: "Stripe live secret key (publishable keys score low confidence).",
	},
	{
		ID:          "twilio-api-key",
		Name:        "Twilio API Key",
		Pattern:     `\b(SK[0-9a-fA-F]{32})\b`,
		Keywords:    []string{"sk"},
		Severity:    "high",
		Description: "Twilio API key (SK + 32 hex characters).",
	},
	{
		ID:          "sendgrid-key",
		Name:        "SendGrid Key",
		Pattern:     `\b(SG\.[A-Za-z0-9_\-]{16,64}\.[A-Za-z0-9_\-]{16,64})\b`,
		Keywords:    []string{"sg."},
		Severity:    "high",
		Description: "SendGrid API key (SG.dot-separated segments).",
	},
	{
		ID:          "private-key-block",
		Name:        "Private Key Block",
		Pattern:     `(-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP |ENCRYPTED )?PRIVATE KEY(?: BLOCK)?-----)`,
		Keywords:    []string{"-----begin"},
		Severity:    "critical",
		Description: "PEM private key header (the body of the key follows).",
	},
	{
		ID:          "jwt",
		Name:        "JWT",
		Pattern:     `\b(eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,})\b`,
		Keywords:    []string{"eyj"},
		Severity:    "medium",
		Description: "Signed JWT — an often-valid session/identity token.",
	},
	{
		ID:          "jdbc-url",
		Name:        "JDBC URL",
		Pattern:     `["' ](jdbc:(?:mysql|postgres(?:ql)?|oracle|sqlserver|mariadb)://[^\s"'<>]{10,255})["' ]`,
		Keywords:    []string{"jdbc:"},
		Severity:    "high",
		Description: "JDBC connection URL, frequently embedding credentials.",
	},
	{
		ID:          "db-connection-string",
		Name:        "Database Connection String",
		Pattern:     `["' ]((?:mysql|postgres(?:ql)?|mongodb(?:\+srv)?|redis|amqp)://[^\s"'<>:]+:[^\s"'@<>]+@[^\s"'<>]{3,255})["' ]`,
		Keywords:    []string{"mysql://", "postgres", "mongodb", "redis://", "amqp"},
		Severity:    "critical",
		Description: "Database/message-broker DSN with inline user:password.",
	},
	{
		ID:          "internal-url",
		Name:        "Internal URL",
		Pattern:     `["' ](https?://(?:10\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}|192\.168\.[0-9]{1,3}\.[0-9]{1,3}|172\.(?:1[6-9]|2[0-9]|3[01])\.[0-9]{1,3}\.[0-9]{1,3})(?::[0-9]{1,5})?(?:/[^\s"'<>]{0,255})?)["' ]`,
		Keywords:    []string{"http://", "https://"},
		Severity:    "low",
		Description: "RFC1918 address referenced from public code (internal topography leak).",
	},
	{
		ID:          "aliyun-access-key-id",
		Name:        "Aliyun Access Key ID",
		Pattern:     `\b(LTAI[A-Za-z0-9]{12,20})\b`,
		Keywords:    []string{"ltai"},
		Severity:    "critical",
		Description: "Alibaba Cloud access key id (LTAI-prefixed).",
	},
	{
		ID:          "tencent-cloud-key",
		Name:        "Tencent Cloud Key",
		Pattern:     `(?i)\b(?:secret)?(?:id|key)\s*[:=]\s*["'']?(AKID[A-Za-z0-9]{32,40})["'']?`,
		Keywords:    []string{"akid"},
		Severity:    "critical",
		Description: "Tencent Cloud secret id (AKID-prefixed).",
	},
	{
		ID:      "generic-secret",
		Name:    "Generic Secret Assignment",
		Pattern: `(?i)\b(?:api[_-]?key|apikey|secret[_-]?key|access[_-]?token|auth[_-]?token|client[_-]?secret|password|passwd|pwd)\b["'']?\s*[:=]\s*["'']([^\s"'']{12,255})["'']`,
		Keywords: []string{
			"api_key", "api-key", "apikey", "secret_key", "secret-key",
			"access_token", "access-token", "auth_token", "auth-token",
			"client_secret", "client-secret", "password", "passwd", "pwd",
		},
		Severity:    "medium",
		Description: "A variable named like a credential assigned a long literal value.",
	},
	{
		ID:          "bearer-token",
		Name:        "Bearer Token",
		Pattern:     `(?i)\b(bearer\s+[A-Za-z0-9_\-.=]{24,255})\b`,
		Keywords:    []string{"bearer"},
		Severity:    "medium",
		Description: "HTTP Authorization bearer header value.",
	},
}

// BuiltInSecretRules returns the canonical built-in secret rule definitions.
// The returned slice is a copy; callers must treat the nested strings as
// immutable (the engine compiles once).
func BuiltInSecretRules() []SecretRuleSpec {
	out := make([]SecretRuleSpec, len(builtInSecretRuleSpecs))
	copy(out, builtInSecretRuleSpecs)
	return out
}

// secretRule pairs a rule name with a high-precision regex, compiled from
// the canonical spec list above.
type secretRule struct {
	kind string
	re   *regexp.Regexp
}

func compileSecretRules(specs []SecretRuleSpec) []secretRule {
	out := make([]secretRule, 0, len(specs))
	for _, spec := range specs {
		out = append(out, secretRule{kind: spec.ID, re: regexp.MustCompile(spec.Pattern)})
	}
	return out
}

// secretRules is the compiled form of BuiltInSecretRules() — single source,
// compiled once, same order.
var secretRules = compileSecretRules(builtInSecretRuleSpecs)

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
			confidence, risk := ScoreSecret(rule.kind, value)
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
	docs := documentIndex(documentsForRequest(ctx, client, req))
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
		doc, ok := docs[r.URL]
		if !ok {
			continue
		}
		out = append(out, mineSecrets(string(doc.Body), r.URL)...)
	}
	return out
}
