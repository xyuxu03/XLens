package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/netx"
)

// TargetJSAnalyzer runs AI JS->API discovery for a single explicit target:
// the server fetches the site's same-origin JavaScript itself (direct .js
// URL, or <script src> harvested from the live HTML root), then feeds the
// analyzer. It shares the collection and persistence machinery with the
// post-scan AIScanJS enrichment — the only difference is the trigger: this
// path is invoked on demand from the console asset drawer, REST, or MCP,
// while AIScanJS runs automatically after a scan completes.
//
// Results land in ai_endpoint_candidate (source=agent), never directly in
// the canonical endpoint table — candidates are promoted only when a rule
// parser reproduces them, which keeps AI inference out of verified facts.
type TargetJSAnalyzer struct {
	aiSvc  *ai.Service
	log    *slog.Logger
	client *http.Client
}

func NewTargetJSAnalyzer(a *ai.Service, log *slog.Logger) *TargetJSAnalyzer {
	if log == nil {
		log = slog.Default()
	}
	// The analyzer fetches arbitrary operator-supplied URLs, so it must
	// go through the same SSRF boundary as every other first-party HTTP
	// client. PublicOnlyRules denies loopback/private/link-local/metadata
	// destinations; GuardedClient validates every resolved IP and every
	// redirect, so a public URL that redirects to 169.254.169.254 is
	// rejected. The plain http.Client previously used here bypassed all
	// of netx and could reach the metadata service (XL-P1 SSRF finding).
	guarded, err := netx.GuardedClient(&http.Client{Timeout: aiJSFetchTimeout}, "", netx.PublicOnlyRules())
	if err != nil {
		log.Warn("target js analyzer: guarded client failed, refusing to build an unguarded client", "err", err)
		return &TargetJSAnalyzer{aiSvc: a, log: log, client: nil}
	}
	return &TargetJSAnalyzer{
		aiSvc:  a,
		log:    log,
		client: guarded,
	}
}

// Analyze fetches the JS behind targetURL and runs one AI JS->API pass over
// the target's origin. Synchronous by design: the REST handler blocks until
// the model call finishes (bounded by the fetch budget plus the configured
// AI timeout). Repeat calls for unchanged JS are served from the insight
// cache, so accidental double-clicks are cheap.
func (t *TargetJSAnalyzer) Analyze(ctx context.Context, projectID, targetURL string) (*ai.JSAPIAnalyzeResult, error) {
	if t == nil || t.aiSvc == nil {
		return nil, fmt.Errorf("%w: ai service is not configured", ai.ErrDisabled)
	}
	if t.client == nil {
		return nil, fmt.Errorf("%w: js fetch client is not available (guarded client init failed)", ai.ErrInvalidInput)
	}
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project_id is required", ai.ErrInvalidInput)
	}
	target := strings.TrimSpace(targetURL)
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		target = "https://" + target
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("%w: invalid target url %q", ai.ErrInvalidInput, targetURL)
	}
	origin := parsed.Scheme + "://" + parsed.Host

	urls := t.collectJSURLs(ctx, target)
	if len(urls) > aiJSMaxURLs {
		urls = urls[:aiJSMaxURLs]
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("%w: no same-origin javascript found at %s", ai.ErrInvalidInput, target)
	}

	sources := fetchJSSources(ctx, t.client, urls)
	if len(sources) == 0 {
		return nil, fmt.Errorf("%w: fetching javascript from %s failed", ai.ErrInvalidInput, target)
	}
	t.log.Info("ai target js analyze start", "project", projectID, "target", target, "js_sources", len(sources))

	res, err := t.aiSvc.AnalyzeJSEndpoints(ctx, ai.JSAPIAnalyzeRequest{
		ProjectID:  projectID,
		BaseOrigin: origin,
		Sources:    sources,
	})
	if err != nil {
		t.log.Warn("ai target js analyze failed", "target", target, "err", err)
		return nil, err
	}
	t.log.Info("ai target js analyze done", "target", target,
		"candidates", len(res.Endpoints), "written", res.Written, "cache_hit", res.Run.CacheHit)
	return res, nil
}

// collectJSURLs gathers same-origin JS candidates for one target: the URL
// itself when it is a .js asset, plus every <script src> reachable from the
// live HTML root. Results are sorted for stable cache keys.
func (t *TargetJSAnalyzer) collectJSURLs(ctx context.Context, target string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(u string) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	if isJSURL(target) {
		add(target)
	}
	if html, err := fetchBounded(ctx, t.client, target); err == nil {
		for _, s := range scriptSrcURLs(html, target) {
			add(s)
		}
	}
	sort.Strings(out)
	return out
}
