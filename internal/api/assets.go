package api

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func (r *Router) listAssets(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 200, 1, 1000)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000000)
	if !ok {
		return
	}
	since, ok := checkedTimeQuery(c, "since")
	if !ok {
		return
	}
	lastSeenSince, ok := checkedTimeQuery(c, "last_seen_since")
	if !ok {
		return
	}
	q := asset.AssetQuery{
		ProjectID:         c.Query("project_id"),
		Search:            c.Query("search"),
		Tag:               c.Query("tag"),
		ScanID:            c.Query("scan_id"),
		Source:            c.Query("source"),
		Severity:          c.Query("severity"),
		IncludeSuppressed: c.Query("include_suppressed") == "1" || c.Query("include_suppressed") == "true",
		Since:             since,
		LastSeenSince:     lastSeenSince,
		Attrs:             map[string]string{},
		Limit:             limit,
		Offset:            offset,
	}
	for _, id := range strings.Split(c.Query("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			q.IDs = append(q.IDs, id)
		}
	}
	for key, values := range c.Request.URL.Query() {
		if !strings.HasPrefix(key, "attr_") || len(values) == 0 {
			continue
		}
		name := strings.TrimPrefix(key, "attr_")
		if asset.AttrFilterAllowed(name) && strings.TrimSpace(values[0]) != "" {
			q.Attrs[name] = strings.TrimSpace(values[0])
		}
	}
	if rawStatus := c.Query("status_code"); rawStatus != "" {
		for _, raw := range strings.Split(rawStatus, ",") {
			code, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil || code < 100 || code > 599 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "status_code must contain HTTP status codes between 100 and 599"})
				return
			}
			q.StatusCodes = append(q.StatusCodes, code)
		}
	}
	if raw := c.Query("auth_required"); raw != "" {
		v, valid := parseBoolQuery(raw)
		if !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "auth_required must be true/false or 1/0"})
			return
		}
		q.AuthRequired = &v
	}
	// Resolve project_id: the frontend may pass a public seq number (e.g.
	// "1") or the full UUID (proj_xxx). The storage layer expects the UUID,
	// so resolve the seq form via the project service (dual addressing, same
	// as scans).
	if q.ProjectID != "" {
		if pid, err := r.svc.Projects.ResolveID(c.Request.Context(), q.ProjectID); err == nil && pid != "" {
			q.ProjectID = pid
		}
	}
	// Comma-separated types (e.g. type=url,webapp,service) — the project
	// detail tabs fetch one merged, paginated list per tab.
	if t := c.Query("type"); t != "" {
		for _, part := range strings.Split(t, ",") {
			part = strings.TrimSpace(part)
			if part == "" || !asset.Type(part).Valid() {
				c.JSON(http.StatusBadRequest, gin.H{"error": "unknown asset type " + part})
				return
			}
			q.Types = append(q.Types, asset.Type(part))
		}
	}
	// with_total=1: paginated envelope {items, total} for server-driven UI
	// paging; the default stays a bare array (existing consumers).
	if c.Query("with_total") == "1" {
		total, err := r.svc.Queries.CountAssets(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		assets, err := r.svc.Queries.ListAssets(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		if secretHidden(c) {
			assets = asset.MaskedAssets(assets)
		}
		if assets == nil {
			assets = []*asset.Asset{}
		}
		c.JSON(http.StatusOK, gin.H{"items": assets, "total": total, "offset": q.Offset, "limit": q.Limit})
		return
	}
	assets, err := r.svc.Queries.ListAssets(c.Request.Context(), q)
	if err == nil && secretHidden(c) {
		assets = asset.MaskedAssets(assets)
	}
	response(c, assets, err, http.StatusOK)
}

func (r *Router) assetTypeCounts(c *gin.Context) {
	pid := c.Query("project_id")
	if pid != "" {
		if resolved, err := r.svc.Projects.ResolveID(c.Request.Context(), pid); err == nil && resolved != "" {
			pid = resolved
		}
	}
	q := asset.AssetQuery{
		ProjectID:         pid,
		ScanID:            c.Query("scan_id"),
		Source:            c.Query("source"),
		IncludeSuppressed: c.Query("include_suppressed") == "1",
	}
	counts, err := r.svc.Queries.CountAssetsByTypeQuery(c.Request.Context(), q)
	response(c, counts, err, http.StatusOK)
}

func (r *Router) getAsset(c *gin.Context) {
	a, err := r.svc.Queries.GetAsset(c.Request.Context(), c.Param("id"))
	if err == nil && secretHidden(c) {
		a = asset.MaskedAsset(a)
	}
	response(c, a, err, http.StatusOK)
}

// getAssetContent handles GET /assets/:id/content — the raw evidence body
// addressed by the asset's attrs.body_hash (secret/sensitive findings).
//
// Two response modes:
//   - default: JSON {content_type, encoding, body} for UTF-8 text only;
//   - ?download=1: the raw bytes as an attachment (never inline), so an
//     HTML/JS evidence body cannot execute in the console origin.
//
// Viewers are refused: bodies routinely carry credentials, sessions or PII.
// The asset lookup pins the content to an existing asset id; an optional
// project_id query adds explicit project isolation (a mismatch is a 404 so
// cross-project existence is not observable).
func (r *Router) getAssetContent(c *gin.Context) {
	if r.svc.Findings == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "content store not configured"})
		return
	}
	if !watchableBodyVisible(c) {
		return
	}
	a, err := r.svc.Queries.GetAsset(c.Request.Context(), c.Param("id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if a == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "asset not found"})
		return
	}
	if raw := strings.TrimSpace(c.Query("project_id")); raw != "" {
		projectID := raw
		if resolved, rerr := r.svc.Projects.ResolveID(c.Request.Context(), raw); rerr == nil && resolved != "" {
			projectID = resolved
		}
		if a.ProjectID != projectID {
			c.JSON(http.StatusNotFound, gin.H{"error": "asset not found"})
			return
		}
	}
	hash, _ := a.Attrs["body_hash"].(string)
	hash = strings.TrimSpace(hash)
	if hash == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "asset content not found"})
		return
	}
	blob, err := r.svc.Findings.GetContentBlob(c.Request.Context(), hash)
	if err != nil {
		response(c, nil, mapFindingError(err), http.StatusOK)
		return
	}
	if blob == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "asset content not found"})
		return
	}
	// Never let an evidence body be sniffed or rendered inline: HTML/JS must
	// not execute in the console origin, even when the stored content type
	// claims text/html.
	c.Header("X-Content-Type-Options", "nosniff")
	if raw := strings.ToLower(strings.TrimSpace(c.Query("download"))); raw == "1" || raw == "true" {
		// The hash is hex; strip quote/CR/LF defensively anyway so a
		// tampered blob cannot inject a header.
		filename := "asset-" + strings.Map(func(r rune) rune {
			switch r {
			case '"', '\\', '\r', '\n':
				return -1
			}
			return r
		}, hash)
		c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
		c.Data(http.StatusOK, "application/octet-stream", blob.Body)
		return
	}
	if !utf8.Valid(blob.Body) {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": "asset content is not valid UTF-8 text; use ?download=1 for raw bytes"})
		return
	}
	contentType := strings.TrimSpace(blob.ContentType)
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	c.JSON(http.StatusOK, gin.H{
		"content_type": contentType,
		"encoding":     "utf-8",
		"body":         string(blob.Body),
	})
}

func (r *Router) getAssetGraph(c *gin.Context) {
	g, err := r.svc.Queries.GetAssetGraph(c.Request.Context(), c.Param("id"))
	if err == nil && g != nil && secretHidden(c) {
		ng := *g
		ng.Asset = asset.MaskedAsset(g.Asset)
		ng.Peers = asset.MaskedAssets(g.Peers)
		g = &ng
	}
	response(c, g, err, http.StatusOK)
}

func (r *Router) resolvePID(c *gin.Context) string {
	pid := c.Query("project_id")
	if pid == "" {
		return ""
	}
	if resolved, err := r.svc.Projects.ResolveID(c.Request.Context(), pid); err == nil && resolved != "" {
		return resolved
	}
	return pid
}

func (r *Router) listEndpoints(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 200, 1, 1000)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000000)
	if !ok {
		return
	}
	q := model.EndpointQuery{
		ProjectID:  r.resolvePID(c),
		Method:     c.Query("method"),
		Search:     c.Query("search"),
		Source:     c.Query("source"),
		Host:       c.Query("host"),
		Path:       c.Query("path"),
		Param:      c.Query("param"),
		Confidence: c.Query("confidence"),
		Limit:      limit,
		Offset:     offset,
	}
	if sc := c.Query("status"); sc != "" {
		n, err := strconv.Atoi(sc)
		if err != nil || n < 100 || n > 599 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "status must be an HTTP status code between 100 and 599"})
			return
		}
		q.StatusCode = n
	}
	if ar := c.Query("auth_required"); ar != "" {
		v, valid := parseBoolQuery(ar)
		if !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "auth_required must be true/false or 1/0"})
			return
		}
		q.AuthRequired = &v
	}
	if c.Query("with_total") == "1" {
		total, err := r.svc.Queries.CountEndpoints(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		endpoints, err := r.svc.Queries.ListEndpoints(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		if endpoints == nil {
			endpoints = []*model.Endpoint{}
		}
		c.JSON(http.StatusOK, gin.H{"items": endpoints, "total": total, "offset": q.Offset, "limit": q.Limit})
		return
	}
	endpoints, err := r.svc.Queries.ListEndpoints(c.Request.Context(), q)
	response(c, endpoints, err, http.StatusOK)
}

func (r *Router) getEndpoint(c *gin.Context) {
	e, err := r.svc.Queries.GetEndpoint(c.Request.Context(), c.Param("id"))
	response(c, e, err, http.StatusOK)
}

func (r *Router) listURLs(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 500, 1, 1000)
	if !ok {
		return
	}
	urls, err := r.svc.Queries.ListURLs(c.Request.Context(), r.resolvePID(c), limit)
	response(c, urls, err, http.StatusOK)
}

func (r *Router) listAPIs(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 500, 1, 1000)
	if !ok {
		return
	}
	apis, err := r.svc.Queries.ListAPIs(c.Request.Context(), r.resolvePID(c), limit)
	response(c, apis, err, http.StatusOK)
}

func (r *Router) webappAPIs(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 500, 1, 1000)
	if !ok {
		return
	}
	apis, err := r.svc.Queries.WebAppAPIs(c.Request.Context(), r.resolvePID(c), c.Query("origin"), limit)
	response(c, apis, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Profiles
// ---------------------------------------------------------------------------
