// Package webui embeds the Vue console build (web/dist) and serves it as a
// same-origin SPA. The dist tree is produced by `make release-web` (pnpm
// build with an empty VITE_SERVICE_BASE_URL) and copied here before the Go
// build; a committed `.placeholder` marker keeps `make build` compiling
// without the frontend — `/` then serves a 501 notice (ADR 0007).
package webui

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed all:dist
var distFS embed.FS

const gzipMinBytes = 1024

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
	writeWebAsset(c, "index.html", index)
}

// Mount serves the SPA on the engine root: exact files from the embedded
// tree, index.html for everything else (hash-route SPA), 404 JSON for API
// prefixes so backend 404s keep their shape.
func Mount(r *gin.Engine) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return
	}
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
					data, readErr := fs.ReadFile(sub, name)
					if readErr == nil {
						writeWebAsset(c, name, data)
						return
					}
				}
			}
		}
		// SPA fallback
		if indexErr == nil {
			c.Header("Cache-Control", "no-cache")
			writeWebAsset(c, "index.html", index)
			return
		}
		c.String(http.StatusNotImplemented, "frontend not embedded; run `make release`")
	})
}

// writeWebAsset serves an embedded frontend file with gzip negotiation for
// compressible text assets. Hashed assets are immutable, so caching the
// compressed representation costs nothing on repeat visits; index.html stays
// no-cache so a new deployment is picked up immediately.
func writeWebAsset(c *gin.Context, name string, data []byte) {
	contentType := mime.TypeByExtension(path.Ext(name))
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	c.Header("Vary", "Accept-Encoding")
	gzipAccepted := strings.Contains(c.GetHeader("Accept-Encoding"), "gzip")
	if gzipAccepted && len(data) >= gzipMinBytes && compressible(contentType) && !isPlaceholder(data) {
		var buf bytes.Buffer
		zw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
		if err == nil {
			if _, writeErr := zw.Write(data); writeErr == nil && zw.Close() == nil {
				c.Header("Content-Encoding", "gzip")
				c.Data(http.StatusOK, contentType, buf.Bytes())
				return
			}
			_ = zw.Close()
		}
	}
	c.Data(http.StatusOK, contentType, data)
}

func compressible(contentType string) bool {
	contentType = strings.ToLower(contentType)
	for _, prefix := range []string{
		"text/", "application/javascript", "application/json",
		"application/xml", "image/svg+xml", "application/manifest+json",
	} {
		if strings.HasPrefix(contentType, prefix) {
			return true
		}
	}
	return false
}

func isPlaceholder(data []byte) bool {
	return bytes.Contains(data, []byte("not-built"))
}
