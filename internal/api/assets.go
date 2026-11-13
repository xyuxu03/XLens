package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func (r *Router) listAssets(c *gin.Context) {
	q := asset.AssetQuery{
		ProjectID:         c.Query("project_id"),
		Search:            c.Query("search"),
		Tag:               c.Query("tag"),
		ScanID:            c.Query("scan_id"),
		Source:            c.Query("source"),
		Severity:          c.Query("severity"),
		IncludeSuppressed: c.Query("include_suppressed") == "1" || c.Query("include_suppressed") == "true",
		Since:             timeQuery(c, "since"),
		LastSeenSince:     timeQuery(c, "last_seen_since"),
		Attrs:             map[string]string{},
		Limit:             intQuery(c, "limit", 200),
		Offset:            intQuery(c, "offset", 0),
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
	for _, raw := range strings.Split(c.Query("status_code"), ",") {
		if code, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && code >= 100 && code <= 599 {
			q.StatusCodes = append(q.StatusCodes, code)
		}
	}
	if raw := c.Query("auth_required"); raw != "" {
		v := raw == "1" || strings.EqualFold(raw, "true")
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
			if part = strings.TrimSpace(part); part != "" && asset.Type(part).Valid() {
				q.Types = append(q.Types, asset.Type(part))
			}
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
	q := model.EndpointQuery{
		ProjectID: r.resolvePID(c),
		Method:    c.Query("method"),
		Search:    c.Query("search"),
		Source:    c.Query("source"),
		Host:      c.Query("host"),
		Path:      c.Query("path"),
		Param:     c.Query("param"),
		Limit:     intQuery(c, "limit", 200),
		Offset:    intQuery(c, "offset", 0),
	}
	if sc := c.Query("status"); sc != "" {
		if n, err := strconv.Atoi(sc); err == nil {
			q.StatusCode = n
		}
	}
	if ar := c.Query("auth_required"); ar != "" {
		v := ar == "1" || ar == "true"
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
	urls, err := r.svc.Queries.ListURLs(c.Request.Context(), r.resolvePID(c), intQuery(c, "limit", 500))
	response(c, urls, err, http.StatusOK)
}

func (r *Router) listAPIs(c *gin.Context) {
	apis, err := r.svc.Queries.ListAPIs(c.Request.Context(), r.resolvePID(c), intQuery(c, "limit", 500))
	response(c, apis, err, http.StatusOK)
}

func (r *Router) webappAPIs(c *gin.Context) {
	apis, err := r.svc.Queries.WebAppAPIs(c.Request.Context(), r.resolvePID(c), c.Query("origin"), intQuery(c, "limit", 500))
	response(c, apis, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Profiles
// ---------------------------------------------------------------------------
