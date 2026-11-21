package service

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/service/intel"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// Post-scan AI JS enrichment. After a scan completes it collects the run's
// JavaScript (direct .js URLs, or <script src> harvested from live web roots),
// fetches it bounded and same-origin, runs the AI JS->API analyzer per origin,
// and writes validated endpoint candidates as assets (source=agent). It is a
// no-op when AI is disabled or the scan produced no JS — AI failure never
// affects the scan itself.
const (
	aiJSMaxURLs          = 40
	aiJSMaxSites         = 20
	aiJSMaxBody          = 512 << 10
	aiJSFetchTimeout     = 20 * time.Second
	aiJSFetchConcurrency = 8
	aiJSFetchUserAgent   = "XLens-JS-Enrichment"
)

type AIScanJS struct {
	queries *intel.QueryService
	scans   *scan.ScanService
	ai      *ai.Service
	log     *slog.Logger
	client  *http.Client
}

func NewAIScanJS(q *intel.QueryService, sc *scan.ScanService, a *ai.Service, log *slog.Logger) *AIScanJS {
	if log == nil {
		log = slog.Default()
	}
	// The post-scan JS enrichment fetches URLs discovered during the scan.
	// Those URLs are scan output, not operator-trusted input, so they must
	// go through the same SSRF boundary as every first-party HTTP client:
	// a compromised page could otherwise point the fetcher at the metadata
	// service or an internal address. GuardedClient validates every
	// resolved IP and every redirect against PublicOnlyRules.
	guarded, err := netx.GuardedClient(&http.Client{Timeout: aiJSFetchTimeout}, "", netx.PublicOnlyRules())
	if err != nil {
		log.Warn("ai scan js: guarded client failed; enrichment disabled", "err", err)
	}
	return &AIScanJS{
		queries: q, scans: sc, ai: a, log: log,
		client: guarded,
	}
}

// Run performs one best-effort AI JS enrichment for a completed scan.
func (c *AIScanJS) Run(ctx context.Context, scanID string) {
	if c.ai == nil || c.queries == nil || c.scans == nil || c.client == nil {
		return
	}
	cfg, err := c.ai.Config(ctx)
	if err != nil || !cfg.Enabled {
		return
	}
	detail, err := c.scans.Get(ctx, scanID)
	if err != nil || detail == nil || detail.Scan == nil {
		return
	}
	projectID := detail.ProjectID
	assets, err := c.queries.ListAssets(ctx, asset.AssetQuery{
		ScanID: scanID, Types: []asset.Type{asset.TypeURL, asset.TypeWebApp},
	})
	if err != nil {
		return
	}
	urls := jsCandidateURLs(assets)
	if len(urls) == 0 {
		urls = c.harvestScriptURLs(ctx, assets)
	}
	if len(urls) == 0 {
		return
	}
	if len(urls) > aiJSMaxURLs {
		urls = urls[:aiJSMaxURLs]
	}

	byOrigin := groupByOrigin(urls)
	keys := make([]string, 0, len(byOrigin))
	for k := range byOrigin {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	written := 0
	for _, origin := range keys {
		sources := c.fetchSources(ctx, byOrigin[origin])
		if len(sources) == 0 {
			continue
		}
		res, err := c.ai.AnalyzeJSEndpoints(ctx, ai.JSAPIAnalyzeRequest{
			ProjectID: projectID, ScanID: scanID, BaseOrigin: origin, Sources: sources,
		})
		if err != nil {
			c.log.Warn("ai js analyze failed", "origin", origin, "err", err)
			continue
		}
		written += res.Written
		c.log.Info("ai js analyze done", "origin", origin, "candidates", len(res.Endpoints),
			"written", res.Written, "cache_hit", res.Run.CacheHit, "model_calls", res.Run.ModelCalls)
	}
	if written > 0 {
		c.log.Info("ai js enrichment complete", "scan", scanID, "endpoints_written", written)
	}
}

// jsCandidateURLs returns the deduped JS URLs among URL/webapp assets: a .js
// path, or a javascript content type.
func jsCandidateURLs(assets []*asset.Asset) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range assets {
		if a == nil {
			continue
		}
		v := strings.TrimSpace(a.Value)
		if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
			continue
		}
		if !isJSURL(v) && !assetIsJS(a) {
			continue
		}
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func isJSURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.HasSuffix(strings.ToLower(u.Path), ".js")
}

func assetIsJS(a *asset.Asset) bool {
	if a.Attrs == nil {
		return false
	}
	ct, _ := a.Attrs["content_type"].(string)
	return strings.Contains(strings.ToLower(ct), "javascript")
}

// webRoots extracts distinct scheme://host[:port] origins from web assets.
func webRoots(assets []*asset.Asset) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range assets {
		if a == nil || a.Type != asset.TypeWebApp {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(a.Value))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		origin := u.Scheme + "://" + u.Host
		if seen[origin] {
			continue
		}
		seen[origin] = true
		out = append(out, origin)
	}
	sort.Strings(out)
	return out
}

// harvestScriptURLs fetches live web roots and extracts same-origin
// <script src> references, which is how most SPA JS becomes reachable.
func (c *AIScanJS) harvestScriptURLs(ctx context.Context, assets []*asset.Asset) []string {
	roots := webRoots(assets)
	if len(roots) > aiJSMaxSites {
		roots = roots[:aiJSMaxSites]
	}
	seen := map[string]bool{}
	var out []string
	for _, root := range roots {
		html, err := c.fetch(ctx, root)
		if err != nil {
			continue
		}
		for _, s := range scriptSrcURLs(html, root) {
			if seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// scriptSrcURLs resolves <script src> references against base and keeps only
// same-origin http(s) URLs.
func scriptSrcURLs(html, base string) []string {
	baseURL, err := url.Parse(base)
	if err != nil || baseURL.Host == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range scriptSrcRe.FindAllStringSubmatch(html, -1) {
		ref := strings.TrimSpace(m[1])
		if ref == "" || strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "javascript:") {
			continue
		}
		u, err := baseURL.Parse(ref)
		if err != nil {
			continue
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			continue
		}
		if u.Host != baseURL.Host {
			continue
		}
		if seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		out = append(out, u.String())
	}
	return out
}

func groupByOrigin(urls []string) map[string][]string {
	out := map[string][]string{}
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		key := u.Scheme + "://" + u.Host
		out[key] = append(out[key], raw)
	}
	return out
}

func (c *AIScanJS) fetchSources(ctx context.Context, urls []string) []ai.JSSource {
	return fetchJSSources(ctx, c.client, urls)
}

// fetch is a bounded GET: hard timeout via the client, capped body.
func (c *AIScanJS) fetch(ctx context.Context, raw string) (string, error) {
	return fetchBounded(ctx, c.client, raw)
}

// fetchJSSources downloads the given URLs concurrently (bounded by
// aiJSFetchConcurrency) and returns the successfully fetched JS bodies.
func fetchJSSources(ctx context.Context, client *http.Client, urls []string) []ai.JSSource {
	sem := make(chan struct{}, aiJSFetchConcurrency)
	results := make([]ai.JSSource, len(urls))
	var wg sync.WaitGroup
	for i, u := range urls {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			body, err := fetchBounded(ctx, client, u)
			if err != nil || strings.TrimSpace(body) == "" {
				return
			}
			results[i] = ai.JSSource{URL: u, Content: body}
		}(i, u)
	}
	wg.Wait()
	out := make([]ai.JSSource, 0, len(results))
	for _, s := range results {
		if s.Content != "" {
			out = append(out, s)
		}
	}
	return out
}

// fetchBounded is a bounded GET: hard timeout via the client, capped body.
func fetchBounded(ctx context.Context, client *http.Client, raw string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", aiJSFetchUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, aiJSMaxBody))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

var scriptSrcRe = regexp.MustCompile(`(?i)<script[^>]+src\s*=\s*["'` + "`" + `]([^"'` + "`" + `]+)["'` + "`" + `]`)
