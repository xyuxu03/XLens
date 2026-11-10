package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	scannerexec "github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/target"
)

// ScreenshotService captures existing web assets through the exact scope,
// egress, upstream proxy and authentication path used by normal scans.
type ScreenshotService struct {
	projects asset.ProjectStore
	assets   asset.QueryStore
	scans    *ScanService
	browser  capability.Screenshotter
	root     string
	sem      chan struct{}
}

func NewScreenshotService(projects asset.ProjectStore, assets asset.QueryStore, scans *ScanService, browser capability.Screenshotter, dataDir string) *ScreenshotService {
	return &ScreenshotService{projects: projects, assets: assets, scans: scans, browser: browser, root: filepath.Join(dataDir, "screenshots"), sem: make(chan struct{}, 2)}
}

type ScreenshotResult struct {
	AssetID   string    `json:"asset_id"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *ScreenshotService) Capture(ctx context.Context, projectRef, assetID string, fullPage bool) (*ScreenshotResult, error) {
	if s.browser == nil {
		return nil, errValidation("screenshot capability is not configured")
	}
	proj, err := resolveProjectRef(ctx, s.projects, projectRef)
	if err != nil {
		return nil, err
	}
	a, err := s.assets.GetAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if a.ProjectID != proj.ID {
		return nil, errNotFound("asset not found")
	}
	raw, ok := assetTarget(a)
	if !ok || raw == "" {
		return nil, errValidation("asset is not a web screenshot target")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	parsed, _ := target.Parse([]string{raw})
	if len(parsed) != 1 {
		return nil, errValidation("invalid screenshot target")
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
	png, err := s.browser.Screenshot(captureCtx, capability.ScreenshotQuery{
		Target: raw, Proxy: proxy, Headers: scannerexec.HeadersFromAuth(authFromProject(proj)),
		Timeout: 25 * time.Second, Idle: time.Second, FullPage: fullPage,
	})
	if err != nil {
		return nil, err
	}
	path, err := s.path(assetID)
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
			// Scope rejections and browser failures are per-asset; keep going.
			continue
		}
		captured++
	}
	return captured, nil
}

// Path returns an existing capture for an asset after validating that the
// asset still exists. It never accepts a client-provided filesystem path.
func (s *ScreenshotService) Path(ctx context.Context, assetID string) (string, error) {
	if _, err := s.assets.GetAsset(ctx, assetID); err != nil {
		return "", err
	}
	path, err := s.path(assetID)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err != nil {
		return "", errNotFound("screenshot not found")
	}
	return path, nil
}

func (s *ScreenshotService) path(assetID string) (string, error) {
	a, err := s.assets.GetAsset(context.Background(), assetID)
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
