package api

import (
	"bytes"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/export"
)

// ---------------------------------------------------------------------------
// Asset export (moved off the read endpoints on purpose: downloading a
// spreadsheet is a read, but a heavy one — bounded, streamed and audited
// here instead of growing listAssets).
// ---------------------------------------------------------------------------

// exportHardLimits mirrors the service caps for the transport layer.
const (
	exportDefaultLimit = export.DefaultLimit
	exportMaxLimit     = export.MaxLimit
)

// exportAssets handles GET /assets/export: a synchronous, bounded, streamed
// download of the current asset query as CSV, JSON or XLSX. There is no
// async job: one request, one response, page-by-page, behind hard caps.
//
// All validation (format / fields / attr whitelist / limit) happens before
// the first byte is written, so bad requests get proper status codes. A
// failure AFTER streaming started can only be logged — the body ends
// without a success footer so no consumer mistakes a partial download for a
// complete one.
func (r *Router) exportAssets(c *gin.Context) {
	format, err := export.ParseFormat(c.Query("format"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	fields, err := export.ParseFields(c.Query("fields"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	attrFields, err := export.ParseAttrFields(c.Query("attr_fields"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	limit, err := export.ValidateLimit(c.Query("limit"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if format == export.FormatXLSX && limit > export.MaxXLSXRows {
		// The XLSX ceiling is tighter than the generic row budget; the
		// effective cap is applied by the writer — surface it in the audit
		// detail instead of rejecting an otherwise valid csv-scale request.
		limit = export.MaxXLSXRows
	}

	// include_secrets: plaintext secret values are an explicit,
	// system_admin-only privilege. Everyone else (viewer, admin, agent,
	// local unauth mode) gets the platform-masked form.
	revealRequested := parseBoolishTrue(c.Query("include_secrets"))
	if revealRequested {
		p := principalOf(c)
		if p == nil || !p.CanManageUsers() {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "system_admin role required for plaintext secret export"})
			return
		}
	}

	q, ok := r.exportQueryFromRequest(c)
	if !ok {
		return
	}

	src := export.Source(r.svc.Queries)
	if err := export.Preflight(c.Request.Context(), src, q); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}

	opts := export.Options{
		Format:        format,
		Fields:        fields,
		AttrFields:    attrFields,
		Limit:         limit,
		RevealSecrets: revealRequested,
	}

	filename := "xlens-assets-" + time.Now().UTC().Format("20060102-150405") + "." + string(format)
	contentType := map[export.Format]string{
		export.FormatCSV:  "text/csv; charset=utf-8",
		export.FormatJSON: "application/json; charset=utf-8",
		export.FormatXLSX: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	}[format]

	// XLSX serializes in memory first (bounded by the row/cell caps), so
	// its errors also surface before the headers.
	if format == export.FormatXLSX {
		var buf bytes.Buffer
		stats, xerr := export.Write(c.Request.Context(), src, q, opts, &buf)
		if xerr != nil {
			slog.Error("asset export failed", "format", format, "project", q.ProjectID, "rows", stats.Rows, "err", xerr)
			r.recordExportAudit(c, opts, q, stats, false)
			response(c, nil, xerr, http.StatusOK)
			return
		}
		r.recordExportAudit(c, opts, q, stats, true)
		c.Header("Content-Type", contentType)
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
		c.Data(http.StatusOK, contentType, buf.Bytes())
		return
	}

	c.Header("Content-Type", contentType)
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	stats, werr := export.Write(c.Request.Context(), src, q, opts, c.Writer)
	if werr != nil {
		// Body started streaming: the status code is committed, so this can
		// only be logged. The chunked body ends here (no closing bracket
		// for JSON, no footer for CSV) — consumers see an incomplete
		// document, never a fake success.
		slog.Error("asset export aborted mid-stream",
			"format", format, "project", q.ProjectID, "rows", stats.Rows, "err", werr)
		r.recordExportAudit(c, opts, q, stats, false)
		c.Abort()
		return
	}
	r.recordExportAudit(c, opts, q, stats, true)
}

// recordExportAudit writes one audit record per export. The action name for
// the plaintext-secret privilege is distinct and greppable; the detail
// carries format/fields/attr selection/limit/rows/project but never any
// exported content.
func (r *Router) recordExportAudit(c *gin.Context, opts export.Options, q asset.AssetQuery, stats export.Stats, complete bool) {
	action := "assets_exported"
	if opts.RevealSecrets {
		action = "assets_exported_plaintext_secrets" //nolint:gosec // action name, not a credential
	}
	secrets := "masked"
	if opts.RevealSecrets {
		secrets = "plaintext"
	}
	state := "complete"
	if !complete {
		state = "aborted"
	}
	detail := strings.Join([]string{
		"format=" + string(opts.Format),
		"fields=" + strings.Join(opts.Fields, ","),
		"attr_fields=" + strings.Join(opts.AttrFields, ","),
		"limit=" + strconv.Itoa(opts.Limit),
		"rows=" + strconv.Itoa(stats.Rows),
		"project=" + nonEmpty(q.ProjectID, "-"),
		"scan=" + nonEmpty(q.ScanID, "-"),
		"secrets=" + secrets,
		"state=" + state,
	}, " ")
	r.recordAudit(c, action, "assets", "export", detail)
}

func nonEmpty(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func parseBoolishTrue(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// exportQueryFromRequest mirrors the listAssets filter parsing (same param
// names, same validation error style) and resolves the public project/scan
// addressing forms to the internal UUIDs.
func (r *Router) exportQueryFromRequest(c *gin.Context) (asset.AssetQuery, bool) {
	q := asset.AssetQuery{
		ProjectID:         c.Query("project_id"),
		Search:            c.Query("search"),
		Tag:               c.Query("tag"),
		ScanID:            c.Query("scan_id"),
		Source:            c.Query("source"),
		Severity:          c.Query("severity"),
		IncludeSuppressed: c.Query("include_suppressed") == "1" || c.Query("include_suppressed") == "true",
		Attrs:             map[string]string{},
	}
	// Asset types: "type=url,webapp" (the listAssets shape) and "types=…"
	// (the export-era alias) are both honored.
	for _, paramName := range []string{"type", "types"} {
		if raw := c.Query(paramName); raw != "" {
			for _, part := range strings.Split(raw, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				if !asset.Type(part).Valid() {
					c.JSON(http.StatusBadRequest, gin.H{"error": "unknown asset type " + part})
					return asset.AssetQuery{}, false
				}
				q.Types = append(q.Types, asset.Type(part))
			}
		}
	}
	// Attribute filters use the public allow-list exactly like listAssets;
	// keys outside it are ignored there and are ignored here too.
	for key, values := range c.Request.URL.Query() {
		if !strings.HasPrefix(key, "attr_") || len(values) == 0 || key == "attr_fields" {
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
				return asset.AssetQuery{}, false
			}
			q.StatusCodes = append(q.StatusCodes, code)
		}
	}
	if q.ProjectID != "" {
		if pid, err := r.svc.Projects.ResolveID(c.Request.Context(), q.ProjectID); err == nil && pid != "" {
			q.ProjectID = pid
		}
	}
	if q.ScanID != "" && r.svc.Scans != nil {
		if sid, err := r.svc.Scans.ResolveID(c.Request.Context(), q.ScanID); err == nil && sid != "" {
			q.ScanID = sid
		}
	}
	return q, true
}
