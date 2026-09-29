package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ---------------------------------------------------------------------------
// Intel service (recon-intelligence layer)
//
// Agents don't want to page through raw asset lists; they want the attack
// surface of ONE target, pre-aggregated and ranked. The IntelService answers
// the four questions an agent actually asks at triage time:
//
//	1. What is this target?            -> TargetCard
//	2. What's vulnerable here?         -> ListFindings (with next actions)
//	3. What should I hit first?        -> HighValueTargets
//	4. Show me endpoints that look X.  -> SearchEndpoints
//
// All four are read-only queries over the existing asset graph + endpoint
// table — no scanning, no new storage, just aggregation with reasoning
// signals (auth flags, severity ranking, curated next-action hints).
// ---------------------------------------------------------------------------

// IntelService aggregates the attack-surface picture for one target.
type IntelService struct {
	queries *QueryService
}

// NewIntelService builds the intel service over the query service.
func NewIntelService(queries *QueryService) *IntelService { return &IntelService{queries: queries} }

// TargetCard is the one-shot attack-surface aggregate for a host/origin:
// the webapp, its technologies, endpoints (with auth flags), findings
// (severity-ranked), secrets, and the TLS certificate — everything an agent
// needs to start exploitation without a second round of querying.
type TargetCard struct {
	Target       string             `json:"target"`        // normalized origin (scheme://host)
	WebApp       *asset.Asset       `json:"webapp,omitempty"`
	Technologies []string           `json:"technologies,omitempty"`
	AuthRequired bool               `json:"auth_required"` // observed 401/403/WWW-Authenticate anywhere on the origin
	Endpoints    []*model.Endpoint  `json:"endpoints"`
	Findings     []*Finding         `json:"findings"`
	Secrets      []*asset.Asset     `json:"secrets,omitempty"`
	Certificate  *asset.Asset       `json:"certificate,omitempty"`
	// ValueScore is a 0-100 exploitability heuristic (see scoreTarget).
	ValueScore int    `json:"value_score"`
	// NextActions are curated "what to try" hints derived from the findings
	// and the surface shape (see suggestActions).
	NextActions []string `json:"next_actions,omitempty"`
}

// TargetCard builds the aggregate for a target. The target may be a full URL,
// a bare host, or a bare domain — all normalize to a webapp origin; the card
// falls back to the raw host when no webapp asset exists yet.
func (s *IntelService) TargetCard(ctx context.Context, projectID, target string, limit int) (*TargetCard, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	origin := normalizeTargetOrigin(target)
	if origin == "" {
		return nil, fmt.Errorf("invalid target %q: want a host, domain or URL", target)
	}
	card := &TargetCard{Target: origin, Endpoints: []*model.Endpoint{}, Findings: []*Finding{}}

	// The webapp origin asset carries the response headers + tech edges.
	wa, err := s.queries.GetAsset(ctx, asset.ID(projectID, asset.TypeWebApp, origin))
	if err == nil && wa != nil {
		card.WebApp = wa
		if auth, ok := wa.Attrs["auth_required"].(bool); ok && auth {
			card.AuthRequired = true
		}
	}

	// Endpoints under this origin (with the new auth flags).
	eps, err := s.queries.ListEndpoints(ctx, model.EndpointQuery{ProjectID: projectID, Host: originHost(origin), Limit: limit * 4})
	if err != nil {
		return nil, err
	}
	for _, e := range eps {
		if endpointUnderOrigin(e, origin) {
			card.Endpoints = append(card.Endpoints, e)
			if e.AuthRequired {
				card.AuthRequired = true
			}
		}
	}

	// Related findings / secrets / tech / cert via the asset graph. We walk
	// the webapp's peers plus URL assets under the origin and collect the
	// has_vuln / leaks edges. When the webapp asset is missing (e.g. only a
	// bare host was scanned), we still surface host-level findings.
	card.Findings = s.collectFindingsForOrigin(ctx, projectID, origin, limit)
	card.Secrets = s.collectSecretsForOrigin(ctx, projectID, origin, limit)
	card.Certificate = s.collectCertForHost(ctx, projectID, originHost(origin))
	card.Technologies = s.collectTechForOrigin(ctx, projectID, origin)

	card.ValueScore = scoreTarget(card)
	card.NextActions = suggestActions(card)
	return card, nil
}

// Finding is a flattened, agent-facing vulnerability record: the nuclei
// template, severity, matched target, PoC curl, and a curated next action.
type Finding struct {
	TemplateID string   `json:"template_id"`
	Name       string   `json:"name"`
	Severity   string   `json:"severity"`
	Host       string   `json:"host"`        // url/host the template matched
	Tags       []string `json:"tags,omitempty"`
	CURL       string   `json:"curl,omitempty"`     // PoC reproducer
	Extracted  []string `json:"extracted,omitempty"` // template-extracted artifacts
	NextAction string   `json:"next_action"`        // curated "what to try" hint
}

// FindingsQuery filters the flattened finding list.
type FindingsQuery struct {
	ProjectID string
	Severity  string // critical|high|medium|low|info
	Tag       string
	Host      string // substring match on the matched target
	Limit     int
}

// ListFindings returns deduplicated, severity-ranked findings with curated
// next actions. Dedup key: template@host (the vulnerability asset value).
func (s *IntelService) ListFindings(ctx context.Context, q FindingsQuery) ([]*Finding, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	assets, err := s.queries.ListAssets(ctx, asset.AssetQuery{
		ProjectID: q.ProjectID,
		Types:     []asset.Type{asset.TypeVulnerability},
		Limit:     1000,
	})
	if err != nil {
		return nil, err
	}
	out := make([]*Finding, 0, len(assets))
	for _, a := range assets {
		f := findingFromAsset(a)
		if f == nil {
			continue
		}
		if q.Severity != "" && !strings.EqualFold(f.Severity, q.Severity) {
			continue
		}
		if q.Tag != "" && !hasFold(f.Tags, q.Tag) {
			continue
		}
		if q.Host != "" && !strings.Contains(strings.ToLower(f.Host), strings.ToLower(q.Host)) {
			continue
		}
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return severityRank(out[i].Severity) < severityRank(out[j].Severity) })
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// HighValueTarget is one row of the ranked target list.
type HighValueTarget struct {
	Origin       string   `json:"origin"`
	ValueScore   int      `json:"value_score"`
	AuthRequired bool     `json:"auth_required"`
	Findings     int      `json:"findings"`
	Secrets      int      `json:"secrets"`
	Endpoints    int      `json:"endpoints"`
	Technologies []string `json:"technologies,omitempty"`
	NextActions  []string `json:"next_actions,omitempty"`
}

// HighValueTargets ranks the webapps of a project by exploitability signals:
// admin-ish paths, auth requirements (bypass candidates), findings, secrets,
// and attack-surface size. The agent hits the top of this list first.
func (s *IntelService) HighValueTargets(ctx context.Context, projectID string, limit int) ([]*HighValueTarget, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	webapps, err := s.queries.ListAssets(ctx, asset.AssetQuery{
		ProjectID: projectID,
		Types:     []asset.Type{asset.TypeWebApp},
		Limit:     1000,
	})
	if err != nil {
		return nil, err
	}
	out := make([]*HighValueTarget, 0, len(webapps))
	for _, wa := range webapps {
		card, err := s.TargetCard(ctx, projectID, wa.Value, 50)
		if err != nil {
			continue
		}
		t := &HighValueTarget{
			Origin:       card.Target,
			ValueScore:   card.ValueScore,
			AuthRequired: card.AuthRequired,
			Findings:     len(card.Findings),
			Secrets:      len(card.Secrets),
			Endpoints:    len(card.Endpoints),
			Technologies: card.Technologies,
			NextActions:  card.NextActions,
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ValueScore > out[j].ValueScore })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// SearchEndpoints exposes the structured endpoint filter (stage-1 columns)
// as a single agent-facing query.
func (s *IntelService) SearchEndpoints(ctx context.Context, q model.EndpointQuery) (*Page[*model.Endpoint], error) {
	return s.queries.ListEndpointsPage(ctx, q)
}

// ---------------------------------------------------------------------------
// aggregation internals
// ---------------------------------------------------------------------------

// collectFindingsForOrigin gathers vulnerability assets whose matched target
// sits under the origin (or the origin itself).
func (s *IntelService) collectFindingsForOrigin(ctx context.Context, projectID, origin string, limit int) []*Finding {
	vulns, err := s.queries.ListAssets(ctx, asset.AssetQuery{
		ProjectID: projectID,
		Types:     []asset.Type{asset.TypeVulnerability},
		Limit:     1000,
	})
	if err != nil {
		return nil
	}
	host := originHost(origin)
	out := []*Finding{}
	for _, a := range vulns {
		f := findingFromAsset(a)
		if f == nil {
			continue
		}
		if strings.Contains(strings.ToLower(f.Host), strings.ToLower(host)) {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return severityRank(out[i].Severity) < severityRank(out[j].Severity) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// collectSecretsForOrigin gathers secret assets mined from this webapp (via
// the secret finding's `from` attr or the belongs_to edge target).
func (s *IntelService) collectSecretsForOrigin(ctx context.Context, projectID, origin string, limit int) []*asset.Asset {
	secrets, err := s.queries.ListAssets(ctx, asset.AssetQuery{
		ProjectID: projectID,
		Types:     []asset.Type{asset.TypeSecret},
		Limit:     1000,
	})
	if err != nil {
		return nil
	}
	out := []*asset.Asset{}
	for _, a := range secrets {
		if from, ok := a.Attrs["from"].(string); ok && from != "" && strings.HasPrefix(from, origin) {
			out = append(out, a)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// collectCertForHost returns the certificate asset issued_for this host, if any.
func (s *IntelService) collectCertForHost(ctx context.Context, projectID, host string) *asset.Asset {
	if host == "" {
		return nil
	}
	certs, err := s.queries.ListAssets(ctx, asset.AssetQuery{
		ProjectID: projectID,
		Types:     []asset.Type{asset.TypeCertificate},
		Search:    host,
		Limit:     20,
	})
	if err != nil || len(certs) == 0 {
		return nil
	}
	return certs[0]
}

// collectTechForOrigin returns the technology names used by this origin.
func (s *IntelService) collectTechForOrigin(ctx context.Context, projectID, origin string) []string {
	techs, err := s.queries.ListAssets(ctx, asset.AssetQuery{
		ProjectID: projectID,
		Types:     []asset.Type{asset.TypeTechnology},
		Limit:     200,
	})
	if err != nil {
		return nil
	}
	// Narrow to techs linked to the origin via the asset graph when the
	// webapp asset exists; otherwise fall back to all project techs (cheap
	// approximation — tech is project-level noise in the worst case).
	linked := map[string]bool{}
	if wa, err := s.queries.GetAsset(ctx, asset.ID(projectID, asset.TypeWebApp, origin)); err == nil && wa != nil {
		g, err := s.queries.GetAssetGraph(ctx, wa.ID)
		if err == nil {
			for _, p := range g.Peers {
				if p.Type == asset.TypeTechnology {
					linked[p.Value] = true
				}
			}
		}
	}
	var out []string
	for _, t := range techs {
		if len(linked) == 0 || linked[t.Value] {
			out = append(out, t.Value)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// reasoning signals
// ---------------------------------------------------------------------------

// findingFromAsset flattens a vulnerability asset into a Finding. The asset
// value is "template@host"; severity/tags/curl ride the attrs (reduce.Vuln).
func findingFromAsset(a *asset.Asset) *Finding {
	tpl, host, _ := strings.Cut(a.Value, "@")
	if tpl == "" || host == "" {
		return nil
	}
	f := &Finding{
		TemplateID: tpl,
		Name:       attrStr(a.Attrs, "name"),
		Severity:   attrStr(a.Attrs, "severity"),
		Host:       host,
		CURL:       attrStr(a.Attrs, "curl"),
	}
	if raw, ok := a.Attrs["tags"].([]any); ok {
		for _, t := range raw {
			if s, ok := t.(string); ok {
				f.Tags = append(f.Tags, s)
			}
		}
	}
	if raw, ok := a.Attrs["extracted"].([]any); ok {
		for _, t := range raw {
			if s, ok := t.(string); ok {
				f.Extracted = append(f.Extracted, s)
			}
		}
	}
	f.NextAction = nextActionFor(f)
	return f
}

// nextActionFor maps a finding's tags/template id to a curated next step so
// the agent knows what to try without domain-knowledge lookup.
func nextActionFor(f *Finding) string {
	tags := strings.ToLower(strings.Join(f.Tags, ",") + "," + f.TemplateID + "," + f.Name)
	switch {
	case containsAny(tags, "unauth", "unauthorized", "no-auth"):
		return "Verify unauthenticated access: replay the PoC curl as-is (no session) and confirm the protected resource is returned. Then enumerate sibling endpoints on the same origin."
	case containsAny(tags, "default-login", "default-password", "default-credential", "default-creds"):
		return "Try the default credentials shown in the finding against the login form; on success, enumerate the admin surface (get_target_card on the origin) for post-auth vulns."
	case containsAny(tags, "exposure", "infoleak", "info-leak", "sensitive", "config", "backup", ".git", ".env"):
		return "Download the exposed artifact and mine it for secrets (credentials, API keys, internal URLs); pivot to any referenced hosts. Feed new endpoints back via discover_assets."
	case containsAny(tags, "rce", "command-injection", "code-injection", "exec"):
		return "High-impact RCE: reproduce with the PoC curl, confirm command output, then escalate to a controlled OOB callback (oob_new_session) to prove server-side execution."
	case containsAny(tags, "sqli", "sql-injection"):
		return "Confirm the SQL injection with a time-based payload variant on the matched parameter; then enumerate the schema for credential tables."
	case containsAny(tags, "ssrf"):
		return "Confirm SSRF with an OOB callback (oob_new_session): point the vulnerable parameter at the interactsh URL and watch oob_get_interactions. Then probe the internal range (169.254.169.254, RFC1918)."
	case containsAny(tags, "xss"):
		return "Confirm the XSS payload renders in a headless context; if stored, look for an admin session to target (credential theft)."
	case containsAny(tags, "lfi", "path-traversal", "traversal", "file-read"):
		return "Read /etc/passwd or web.config to confirm; escalate to source/config files for credentials."
	case containsAny(tags, "cve"):
		return "CVE match: confirm the affected version from the response banner/body, then apply the public PoC (the finding's curl). Prioritize if severity is critical/high."
	case containsAny(tags, "debug", "actuator", "metrics", "trace"):
		return "Exposed debug/actuator surface: enumerate sibling actuator endpoints (/env, /heapdump, /mappings) — heapdump yields credentials."
	default:
		return "Validate the finding by replaying the PoC curl; then pivot with get_target_card on the origin to map the surrounding attack surface."
	}
}

// severityRank orders critical(0) < high(1) < medium(2) < low(3) < info(4).
func severityRank(s string) int {
	switch strings.ToLower(s) {
	case "critical":
		return 0
	case "high":
		return 1
	case "medium":
		return 2
	case "low":
		return 3
	case "info":
		return 4
	default:
		return 5
	}
}

// scoreTarget computes a 0-100 exploitability heuristic from the surface
// shape: findings dominate, then secrets, then auth surface (bypass targets),
// then attack-surface size (endpoints/tech breadth).
func scoreTarget(c *TargetCard) int {
	score := 0
	for _, f := range c.Findings {
		switch severityRank(f.Severity) {
		case 0:
			score += 40
		case 1:
			score += 25
		case 2:
			score += 12
		case 3:
			score += 4
		default:
			score += 1
		}
	}
	score += len(c.Secrets) * 15
	if c.AuthRequired {
		score += 10 // an auth-gated surface is worth bypass attempts
	}
	score += min(len(c.Endpoints), 20) // breadth, capped
	score += min(len(c.Technologies), 5)
	if score > 100 {
		score = 100
	}
	return score
}

// suggestActions derives the top next steps from the card's shape.
func suggestActions(c *TargetCard) []string {
	var out []string
	if len(c.Findings) > 0 {
		// lead with the highest-severity finding's action
		out = append(out, fmt.Sprintf("Verify %s (%s) on %s: %s",
			c.Findings[0].TemplateID, c.Findings[0].Severity, c.Findings[0].Host, c.Findings[0].NextAction))
	}
	if len(c.Secrets) > 0 {
		out = append(out, fmt.Sprintf("Mine %d leaked secret(s) from this origin for credentials/keys before touching auth'd areas.", len(c.Secrets)))
	}
	if c.AuthRequired {
		out = append(out, "Origin demands auth: look for default-login findings, or fuzz for auth-bypass on the gated endpoints (search_endpoints auth_required=true).")
	}
	if n := len(c.Endpoints); n > 0 {
		out = append(out, fmt.Sprintf("Review %d endpoint(s): focus on those with parameters (search_endpoints param=...) and POST methods.", n))
	}
	return out
}

// ---------------------------------------------------------------------------
// small helpers
// ---------------------------------------------------------------------------

// normalizeTargetOrigin reduces a host/domain/URL to a canonical origin
// (scheme://host[:port]). Bare hosts default to https; domains to http+https
// are collapsed to the https origin when the asset graph holds it.
func normalizeTargetOrigin(target string) string {
	t := strings.TrimSpace(target)
	if t == "" {
		return ""
	}
	if strings.Contains(t, "://") {
		if o, err := asset.NormalizeOrigin(t); err == nil {
			return o
		}
		return ""
	}
	// Bare host/domain: prefer https origin (the common live case); the card
	// assembly falls back to host-matching so either works.
	return "https://" + t
}

// originHost extracts host[:port] from an origin URL.
func originHost(origin string) string {
	t := strings.TrimPrefix(origin, "http://")
	t = strings.TrimPrefix(t, "https://")
	return strings.TrimRight(t, "/")
}

// endpointUnderOrigin reports whether an endpoint URL belongs to the origin.
func endpointUnderOrigin(e *model.Endpoint, origin string) bool {
	return e.URL == origin || strings.HasPrefix(e.URL, origin+"/") || strings.Contains(e.URL, "://"+originHost(origin))
}

func attrStr(attrs map[string]any, key string) string {
	if attrs == nil {
		return ""
	}
	if s, ok := attrs[key].(string); ok {
		return s
	}
	return ""
}

func hasFold(list []string, want string) bool {
	for _, v := range list {
		if strings.EqualFold(v, want) {
			return true
		}
	}
	return false
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
