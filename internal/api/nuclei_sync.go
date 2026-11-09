package api

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const nucleiCommunityArchiveURL = "https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip"

var nucleiSyncMutex sync.Mutex

// syncNucleiTemplates downloads the official community archive into the managed
// root and reuses the upload path's confinement, atomic writes and hot refresh.
func (r *Router) syncNucleiTemplates(c *gin.Context) {
	root := r.svc.VulnTemplateRoot
	if root == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "template root is not configured"})
		return
	}
	if !nucleiSyncMutex.TryLock() {
		c.JSON(http.StatusConflict, gin.H{"error": "a community template sync is already running"})
		return
	}
	defer nucleiSyncMutex.Unlock()
	if err := os.MkdirAll(root, 0o755); err != nil {
		ruleMutationError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nucleiCommunityArchiveURL, nil)
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	req.Header.Set("User-Agent", "XLens-template-sync")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		ruleMutationError(c, fmt.Errorf("community archive returned %s", resp.Status))
		return
	}
	tmp, err := os.CreateTemp(root, ".community-sync-*.zip")
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	written, copyErr := io.Copy(tmp, io.LimitReader(resp.Body, 256<<20+1))
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil {
		ruleMutationError(c, fmt.Errorf("download community archive failed"))
		return
	}
	if written > 256<<20 {
		ruleMutationError(c, fmt.Errorf("community archive exceeds 256MB"))
		return
	}
	archive, err := zip.OpenReader(tmpPath)
	if err != nil {
		ruleMutationError(c, fmt.Errorf("invalid community zip archive"))
		return
	}
	defer func() { _ = archive.Close() }()
	extracted, err := extractZipTemplates(&archive.Reader, root)
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	items, err := r.refreshNucleiRuntime()
	active := 0
	for _, item := range items {
		if item.Enabled {
			active++
		}
	}
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	r.recordAudit(c, "nuclei_templates_synchronized", "nuclei_templates", "community", fmt.Sprintf("files=%d", extracted))
	c.JSON(http.StatusOK, gin.H{"extracted": extracted, "total": active, "source": "projectdiscovery/nuclei-templates"})
}
