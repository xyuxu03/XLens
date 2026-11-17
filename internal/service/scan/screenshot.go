package scan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wappalyzergo "github.com/projectdiscovery/wappalyzergo"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	scannerexec "github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/target"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// ScreenshotService captures existing web assets through the exact scope,
// egress, upstream proxy and authentication path used by normal scans.
type ScreenshotService struct {
	projects asset.ProjectStore
	assets   asset.QueryStore
	writer   asset.Store
	scans    *ScanService
	browser  capability.Screenshotter
	root     string
	sem      chan struct{}
}

func NewScreenshotService(projects asset.ProjectStore, assets asset.QueryStore, writer asset.Store, scans *ScanService, browser capability.Screenshotter, dataDir string) *ScreenshotService {
	return &ScreenshotService{projects: projects, assets: assets, writer: writer, scans: scans, browser: browser, root: filepath.Join(dataDir, "screenshots"), sem: make(chan struct{}, 2)}
}

var (
	techOnce sync.Once
	techLib  *wappalyzergo.Wappalyze
)

// applyTechnologies runs Wappalyzer against the browser-rendered HTML. This
// closes the gap where a WAF returns a 403 shell to plain HTTP probes but the
// rendered page still reveals the real frontend stack.
func (s *ScreenshotService) applyTechnologies(ctx context.Context, projectID, raw, html string) {
	if s.writer == nil || strings.TrimSpace(html) == "" {
		return
	}
	techOnce.Do(func() {
		techLib, _ = wappalyzergo.New()
	})
	if techLib == nil {
		return
	}
	origin, err := asset.NormalizeOrigin(raw)
	if err != nil {
		return
	}
	webappID := asset.ID(projectID, asset.TypeWebApp, origin)
	now := time.Now().UTC()
	addTech := func(name string, attrs map[string]any) {
		value, err := asset.Normalize(asset.TypeTechnology, name)
		if err != nil || value == "" {
			return
		}
		a := &asset.Asset{
			ID: asset.ID(projectID, asset.TypeTechnology, value), ProjectID: projectID,
			Type: asset.TypeTechnology, Value: value, Source: "browser_tech", Attrs: attrs,
			FirstSeen: now, LastSeen: now,
		}
		if err := s.writer.UpsertAsset(ctx, a); err != nil {
			return
		}
		_ = s.writer.UpsertEdge(ctx, &asset.Edge{
			ID: asset.EdgeID(projectID, webappID, a.ID, asset.RelUsesTech), ProjectID: projectID,
			SrcID: webappID, DstID: a.ID, Relation: asset.RelUsesTech, FirstSeen: now, LastSeen: now,
		})
	}
	for name, info := range techLib.FingerprintWithInfo(nil, []byte(html)) {
		addTech(name, map[string]any{"description": info.Description, "website": info.Website, "cpe": info.CPE, "categories": info.Categories})
	}
}

type ScreenshotResult struct {
	AssetID   string    `json:"asset_id"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}

// DeleteProject removes only <root>/<projectID>. The ID comes from the
// already-resolved project row, but is still validated because this is a
// filesystem boundary. A project-directory symlink is rejected, never followed.
func (s *ScreenshotService) DeleteProject(ctx context.Context, projectID string) error {
	if !validScreenshotProjectID(projectID) || strings.TrimSpace(s.root) == "" {
		return fmt.Errorf("invalid screenshot project id %q", projectID)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := filepath.Abs(s.root)
	if err != nil {
		return err
	}
	path := filepath.Join(root, projectID)
	rel, err := filepath.Rel(root, path)
	if err != nil || rel != projectID {
		return fmt.Errorf("invalid screenshot project path")
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("screenshot project path is not a real directory")
	}
	return os.RemoveAll(path)
}

func validScreenshotProjectID(projectID string) bool {
	if len(projectID) <= len("proj_") || len(projectID) > 256 || !strings.HasPrefix(projectID, "proj_") {
		return false
	}
	for _, char := range strings.TrimPrefix(projectID, "proj_") {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '_' {
			continue
		}
		return false
	}
	return true
}

func (s *ScreenshotService) Capture(ctx context.Context, projectRef, assetID string, fullPage bool) (*ScreenshotResult, error) {
	if s.browser == nil {
		return nil, contract.Invalid("screenshot capability is not configured")
	}
	proj, err := contract.ResolveProjectRef(ctx, s.projects, projectRef)
	if err != nil {
		return nil, err
	}
	a, err := s.assets.GetAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if a.ProjectID != proj.ID {
		return nil, contract.NotFound("asset not found")
	}
	raw, ok := assetTarget(a)
	if !ok || raw == "" {
		return nil, contract.Invalid("asset is not a web screenshot target")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	parsed, _ := target.Parse([]string{raw})
	if len(parsed) != 1 {
		return nil, contract.Invalid("invalid screenshot target")
	}
	if err := enforceEntryScope(proj, parsed); err != nil {
		return nil, err
	}

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	upstream := ""
	if s.scans != nil {
		upstream = s.scans.proxyFor(ctx, proj)
	}
	proxy, release, err := scannerexec.GuardProxyURL(enforcementFor(proj), upstream)
	if err != nil {
		return nil, err
	}
	defer release()
	captureCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	png, html, err := s.browser.ScreenshotHTML(captureCtx, capability.ScreenshotQuery{
		Target: raw, Proxy: proxy, Headers: scannerexec.HeadersFromAuth(authFromProject(proj)),
		Timeout: 25 * time.Second, Idle: time.Second, FullPage: fullPage,
	})
	if err != nil {
		return nil, err
	}
	s.applyTechnologies(captureCtx, a.ProjectID, raw, html)
	path, err := s.path(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".screenshot-*.png")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if _, err := tmp.Write(png); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	return &ScreenshotResult{AssetID: assetID, URL: "/api/v1/screenshots/asset/" + url.PathEscape(assetID), CreatedAt: now}, nil
}

// CaptureScan screenshots up to limit distinct hosts discovered by a scan.
// It is best-effort: one unreachable site must not stop the rest, and hosts
// that already produced a capture are still re-captured (the operator sees
// the latest view). Intended to run once when a scan reaches a terminal state.
func (s *ScreenshotService) CaptureScan(ctx context.Context, scanID string, limit int) (int, error) {
	if s.browser == nil || s.assets == nil {
		return 0, nil
	}
	if limit <= 0 {
		limit = 12
	}
	candidates, err := s.assets.ListAssets(ctx, asset.AssetQuery{
		ScanID: scanID,
		Types:  []asset.Type{asset.TypeWebApp, asset.TypeURL},
		Limit:  200,
	})
	if err != nil {
		return 0, err
	}
	seen := make(map[string]struct{}, len(candidates))
	captured := 0
	failed := 0
	var lastErr error
	for _, a := range candidates {
		if captured >= limit {
			break
		}
		raw, ok := assetTarget(a)
		if !ok || raw == "" {
			continue
		}
		if !strings.Contains(raw, "://") {
			raw = "http://" + raw
		}
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" {
			continue
		}
		host := strings.ToLower(parsed.Hostname())
		if _, dup := seen[host]; dup {
			continue
		}
		seen[host] = struct{}{}
		if _, err := s.Capture(ctx, a.ProjectID, a.ID, false); err != nil {
			// Scope rejections and browser failures are per-asset; keep going,
			// but do not turn a completely failed batch into a false success.
			failed++
			lastErr = err
			continue
		}
		captured++
	}
	if captured == 0 && failed > 0 {
		return 0, fmt.Errorf("all %d screenshot attempts failed: %w", failed, lastErr)
	}
	return captured, nil
}

// CaptureTechnologies fetches representative crawled pages and runs Wappalyzer
// on the HTML. It complements the browser-rendered homepage pass: ARL's
// stat_finger covers many technologies that only appear on inner pages.
func (s *ScreenshotService) CaptureTechnologies(ctx context.Context, scanID string, limit int) (int, error) {
	if s.writer == nil || s.assets == nil {
		return 0, nil
	}
	if limit <= 0 {
		limit = 30
	}
	rows, err := s.assets.ListAssets(ctx, asset.AssetQuery{
		ScanID: scanID, Types: []asset.Type{asset.TypeURL, asset.TypeWebApp}, Limit: 1000,
	})
	if err != nil {
		return 0, err
	}
	perHost := map[string]int{}
	seen := map[string]struct{}{}
	count := 0
	for _, a := range rows {
		if count >= limit || ctx.Err() != nil {
			break
		}
		raw := strings.TrimSpace(a.Value)
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		if skipTechURL(u) {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if perHost[host] >= 6 {
			continue
		}
		if _, dup := seen[raw]; dup {
			continue
		}
		seen[raw] = struct{}{}
		perHost[host]++

		proj, err := s.projects.GetProject(ctx, a.ProjectID)
		if err != nil {
			continue
		}
		proxy := ""
		if s.scans != nil {
			proxy = s.scans.proxyFor(ctx, proj)
		}
		proxyURL, release, err := scannerexec.GuardProxyURL(enforcementFor(proj), proxy)
		if err != nil {
			continue
		}
		transport := &http.Transport{}
		if proxyURL != "" {
			if pu, err := url.Parse(proxyURL); err == nil {
				transport.Proxy = http.ProxyURL(pu)
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			release()
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36")
		for k, v := range scannerexec.HeadersFromAuth(authFromProject(proj)) {
			req.Header.Set(k, v)
		}
		resp, err := (&http.Client{Timeout: 15 * time.Second, Transport: transport}).Do(req)
		if err != nil {
			release()
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		release()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 || !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "html") {
			continue
		}
		s.applyTechnologies(ctx, a.ProjectID, raw, string(body))
		count++
	}
	return count, nil
}

func skipTechURL(u *url.URL) bool {
	path := strings.ToLower(u.Path)
	if strings.Contains(path, "/cdn-cgi/") || strings.Contains(path, "/api/") {
		return true
	}
	switch filepath.Ext(path) {
	case ".js", ".css", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".avif", ".ico", ".woff", ".woff2", ".ttf", ".map", ".mp4", ".pdf":
		return true
	}
	return false
}

// Path returns an existing capture for an asset after validating that the
// asset still exists. It never accepts a client-provided filesystem path.
func (s *ScreenshotService) Path(ctx context.Context, assetID string) (string, error) {
	if _, err := s.assets.GetAsset(ctx, assetID); err != nil {
		return "", err
	}
	path, err := s.path(ctx, assetID)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err != nil {
		return "", contract.NotFound("screenshot not found")
	}
	return path, nil
}

func (s *ScreenshotService) path(ctx context.Context, assetID string) (string, error) {
	a, err := s.assets.GetAsset(ctx, assetID)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(assetID))
	name := hex.EncodeToString(digest[:]) + ".png"
	root := filepath.Join(s.root, a.ProjectID)
	path := filepath.Join(root, name)
	cleanRoot := filepath.Clean(root)
	if !strings.HasPrefix(filepath.Clean(path), cleanRoot+string(os.PathSeparator)) {
		return "", fmt.Errorf("invalid screenshot path")
	}
	return path, nil
}
