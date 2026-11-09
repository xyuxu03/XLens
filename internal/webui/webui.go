// Package webui embeds the Vue console build (web/dist) and serves it as a
// same-origin SPA. The dist tree is produced by `make release-web` (pnpm
// build with an empty VITE_SERVICE_BASE_URL) and copied here before the Go
// build; a committed `.placeholder` marker keeps `make build` compiling
// without the frontend — `/` then serves a 501 notice (ADR 0007).
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed all:dist
var distFS embed.FS

// Placeholder reports whether the embedded tree lacks a real frontend build
// (fresh clone carries only the committed `.placeholder` marker; the release
// pipeline copies web/dist here and restores the marker for git hygiene).
func Placeholder() bool {
	index, err := distFS.ReadFile("dist/index.html")
	return err != nil || strings.Contains(string(index), "not-built")
}

// ServeIndex serves the SPA shell for an HTML navigation that shares a path
// with a protocol endpoint (notably /mcp).
func ServeIndex(c *gin.Context) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		c.String(http.StatusNotImplemented, "frontend not embedded; run `make release`")
		return
	}
	index, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		c.String(http.StatusNotImplemented, "frontend not embedded; run `make release`")
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", index)
}

// Mount serves the SPA on the engine root: exact files from the embedded
// tree, index.html for everything else (hash-route SPA), 404 JSON for API
// prefixes so backend 404s keep their shape.
func Mount(r *gin.Engine) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return
	}
	fileServer := http.FileServer(http.FS(sub))
	index, indexErr := fs.ReadFile(sub, "index.html")

	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/mcp") || strings.HasPrefix(p, "/health") {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		// exact asset hit
		name := strings.TrimPrefix(path.Clean(p), "/")
		if name != "" && name != "." {
			if f, err := sub.Open(name); err == nil {
				info, statErr := f.Stat()
				_ = f.Close()
				if statErr == nil && !info.IsDir() {
					// vite emits content-hashed filenames under /assets:
					// safe to cache forever.
					if strings.HasPrefix(p, "/assets/") {
						c.Header("Cache-Control", "public, max-age=31536000, immutable")
					}
					fileServer.ServeHTTP(c.Writer, c.Request)
					return
				}
			}
		}
		// SPA fallback
		if indexErr == nil {
			c.Header("Cache-Control", "no-cache")
			c.Data(http.StatusOK, "text/html; charset=utf-8", index)
			return
		}
		c.String(http.StatusNotImplemented, "frontend not embedded; run `make release`")
	})
}
