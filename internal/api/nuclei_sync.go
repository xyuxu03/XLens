package api

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/netx"
)

// nucleiCommunitySources are tried in order until one yields a valid archive.
// Order rationale (mainland-China servers usually cannot reach GitHub at all):
//  1. transparent proxies of the official archive — byte-identical to upstream
//     and fresh, but the proxy operator must be trusted (templates are code
//     that the scanner executes against user targets);
//  2. the Gitee republish — native CN CDN but lags upstream by months and is
//     republished by a third party (the kenyons mirror was rejected for being
//     ~2 years stale as of 2026-11);
//  3. the canonical GitHub archive — authoritative, kept last because it costs
//     a dial timeout on CN servers before falling through anyway.
//
// Deployments that distrust all of the above can pin an intranet mirror via
// the request body's source_url.
type nucleiCommunityCandidate struct {
	name string
	url  string
}

var nucleiCommunitySources = []nucleiCommunityCandidate{
	{name: "ghfast.top 国内镜像", url: "https://ghfast.top/https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip"},
	{name: "gh-proxy.com 国内镜像", url: "https://gh-proxy.com/https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip"},
	{name: "gitee.com/HAYPO 国内镜像，滞后约数月", url: "https://gitee.com/HAYPO/nuclei-templates/repository/archive/master.zip"},
	{name: "github.com/projectdiscovery 官方", url: "https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip"},
}

type nucleiSyncStatus struct {
	Status     string     `json:"status"`
	Running    bool       `json:"running"`
	Extracted  int        `json:"extracted"`
	Total      int        `json:"total"`
	Source     string     `json:"source,omitempty"`
	Error      string     `json:"error,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

var nucleiSyncMutex sync.Mutex
var newNucleiSyncHTTPClient = func() (*http.Client, error) {
	return netx.GuardedClient(&http.Client{Timeout: 10 * time.Minute}, "", netx.PublicOnlyRules())
}
var nucleiSyncJob = struct {
	sync.Mutex
	status nucleiSyncStatus
}{status: nucleiSyncStatus{Status: "idle"}}

func currentNucleiSyncStatus() nucleiSyncStatus {
	nucleiSyncJob.Lock()
	defer nucleiSyncJob.Unlock()
	return nucleiSyncJob.status
}

func (r *Router) getNucleiSyncStatus(c *gin.Context) {
	c.JSON(http.StatusOK, currentNucleiSyncStatus())
}

// validateSyncSourceURL guards the operator-provided mirror URL the same way
// the AI base_url is guarded: http(s) only, no userinfo, no literal private
// targets (hostname resolution is left to the fetching client by precedent).
func validateSyncSourceURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("source_url must be an http(s) URL without userinfo")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil &&
		(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()) {
		return "", fmt.Errorf("source_url must not target a private or reserved address")
	}
	return raw, nil
}

// syncNucleiTemplates starts one independent background download. The POST
// response only acknowledges the job; source/download failures are reported by
// GET /rules/nuclei/sync instead of turning a long polling request into a 500.
// Optional JSON body {"source_url": "https://…/nuclei-templates.zip"} pins a
// single source (e.g. an intranet mirror); otherwise built-in candidates are
// tried in trust order and the first working one wins.
func (r *Router) syncNucleiTemplates(c *gin.Context) {
	root := r.svc.VulnTemplateRoot
	if root == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "template root is not configured"})
		return
	}
	var body struct {
		SourceURL string `json:"source_url"`
	}
	_ = c.ShouldBindJSON(&body) // an empty body is fine — fall through to built-ins

	sources := append([]nucleiCommunityCandidate(nil), nucleiCommunitySources...)
	if strings.TrimSpace(body.SourceURL) != "" {
		custom, err := validateSyncSourceURL(body.SourceURL)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		sources = []nucleiCommunityCandidate{{name: "自定义源", url: custom}}
	}
	if !nucleiSyncMutex.TryLock() {
		c.JSON(http.StatusAccepted, currentNucleiSyncStatus())
		return
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		nucleiSyncMutex.Unlock()
		ruleMutationError(c, err)
		return
	}
	now := time.Now().UTC()
	nucleiSyncJob.Lock()
	nucleiSyncJob.status = nucleiSyncStatus{Status: "running", Running: true, StartedAt: &now}
	nucleiSyncJob.Unlock()
	entry := nucleiSyncAuditEntry(c)
	r.goBackground("nuclei template sync", func(ctx context.Context) {
		r.runNucleiSync(ctx, root, sources, entry)
	})
	c.JSON(http.StatusAccepted, currentNucleiSyncStatus())
}

func nucleiSyncAuditEntry(c *gin.Context) audit.Entry {
	entry := audit.Entry{
		Actor: "local", ActorKind: audit.KindSystem,
		Action: "nuclei_templates_synchronized", ObjectType: "nuclei_templates", ObjectID: "community",
		IP: c.ClientIP(),
	}
	if p := principalOf(c); p != nil {
		entry.Actor, entry.ActorKind = p.Username, audit.KindUser
		if p.IsAgent {
			entry.ActorKind = audit.KindAgent
		}
	}
	return entry
}

// runNucleiSync deliberately uses a background context: route changes,
// refreshes, browser aborts and proxy disconnects cannot cancel the download.
func (r *Router) runNucleiSync(parent context.Context, root string, sources []nucleiCommunityCandidate, auditEntry audit.Entry) {
	defer nucleiSyncMutex.Unlock()
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()
	status := nucleiSyncStatus{Status: "failed", StartedAt: currentNucleiSyncStatus().StartedAt}
	defer func() {
		finished := time.Now().UTC()
		status.FinishedAt = &finished
		nucleiSyncJob.Lock()
		nucleiSyncJob.status = status
		nucleiSyncJob.Unlock()
	}()

	var failures []string
	for _, src := range sources {
		extracted, active, err := r.downloadCommunityArchive(ctx, src.url, root)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", src.name, err))
			continue
		}
		status.Status = "completed"
		status.Extracted, status.Total, status.Source = extracted, active, src.name
		auditEntry.Detail = fmt.Sprintf("source=%s files=%d", src.name, extracted)
		r.svc.Audit.RecordEntry(&auditEntry)
		return
	}
	status.Error = fmt.Sprintf("all community sources failed — %s", strings.Join(failures, "; "))
}

// downloadCommunityArchive fetches one archive candidate and extracts it into
// root through the same confined, atomic path used by manual uploads.
func (r *Router) downloadCommunityArchive(ctx context.Context, archiveURL, root string) (int, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, archiveURL, nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("User-Agent", "XLens-template-sync")
	client, err := newNucleiSyncHTTPClient()
	if err != nil {
		return 0, 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("archive returned %s", resp.Status)
	}
	tmp, err := os.CreateTemp(root, ".community-sync-*.zip")
	if err != nil {
		return 0, 0, err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	written, copyErr := io.Copy(tmp, io.LimitReader(resp.Body, 256<<20+1))
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil {
		return 0, 0, fmt.Errorf("download community archive failed")
	}
	if written > 256<<20 {
		return 0, 0, fmt.Errorf("community archive exceeds 256MB")
	}
	archive, err := zip.OpenReader(tmpPath)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid community zip archive")
	}
	defer func() { _ = archive.Close() }()
	extracted, err := extractZipTemplates(&archive.Reader, root)
	if err != nil {
		return 0, 0, err
	}
	items, err := r.refreshNucleiRuntime()
	if err != nil {
		return 0, 0, err
	}
	active := 0
	for _, item := range items {
		if item.Enabled {
			active++
		}
	}
	return extracted, active, nil
}
