package api

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/enrich/icp"
	"github.com/xyuxu/xlens/internal/service/platform"
)

// queryICP looks up MIIT ICP filings for a domain. It is intentionally a
// single-value lookup: the official registry is rate-limited, so bulk use
// should go through the cache and be spaced by the caller.
func (r *Router) queryICP(c *gin.Context) {
	if r.svc.ICPLookup == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "ICP lookup is disabled"})
		return
	}
	keyword := strings.TrimSpace(c.Query("domain"))
	if keyword == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "domain is required"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 150*time.Second)
	defer cancel()
	res, err := r.svc.ICPLookup.Query(ctx, keyword)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, res)
	case errors.Is(err, icp.ErrBlocked):
		cooldown := r.svc.ICPLookup.Cooldown()
		if cooldown > 0 {
			c.Header("Retry-After", strconv.Itoa(int(cooldown.Seconds())+1))
		}
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error":               "工信部接口限流或拦截，请稍后再试",
			"detail":              err.Error(),
			"retry_after_seconds": int(cooldown.Seconds()),
		})
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		c.JSON(http.StatusGatewayTimeout, gin.H{"error": "ICP 查询超时", "detail": err.Error()})
	default:
		c.JSON(http.StatusBadGateway, gin.H{"error": "ICP 查询失败", "detail": err.Error()})
	}
}

// ---------------------------------------------------------------------------
// Asynchronous ICP tasks (console "ICP 备案" page)
// ---------------------------------------------------------------------------

func (r *Router) icpTasksConfigured(c *gin.Context) bool {
	if r.svc.ICP == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "ICP task support is disabled"})
		return false
	}
	return true
}

func (r *Router) createICPTask(c *gin.Context) {
	if !r.icpTasksConfigured(c) {
		return
	}
	var req platform.CreateICPTaskRequest
	if !bind(c, &req) {
		return
	}
	if req.ProjectID == "" {
		req.ProjectID = r.resolvePID(c)
	}
	t, err := r.svc.ICP.Create(c.Request.Context(), req)
	response(c, t, err, http.StatusCreated)
}

func (r *Router) listICPTasks(c *gin.Context) {
	if !r.icpTasksConfigured(c) {
		return
	}
	limit, ok := boundedIntQuery(c, "limit", 50, 1, 200)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000000)
	if !ok {
		return
	}
	status := c.Query("status")
	switch icp.TaskStatus(status) {
	case "", icp.TaskPending, icp.TaskRunning, icp.TaskCompleted, icp.TaskFailed, icp.TaskStopped:
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown ICP task status " + status})
		return
	}
	q := icp.TaskQuery{
		ProjectID: r.resolvePID(c),
		Status:    status,
		Query:     c.Query("q"),
		Limit:     limit,
		Offset:    offset,
	}
	out, err := r.svc.ICP.List(c.Request.Context(), q)
	response(c, out, err, http.StatusOK)
}

func (r *Router) getICPTask(c *gin.Context) {
	if !r.icpTasksConfigured(c) {
		return
	}
	t, err := r.svc.ICP.Get(c.Request.Context(), c.Param("id"))
	response(c, t, err, http.StatusOK)
}

func (r *Router) stopICPTask(c *gin.Context) {
	if !r.icpTasksConfigured(c) {
		return
	}
	t, err := r.svc.ICP.Stop(c.Request.Context(), c.Param("id"))
	response(c, t, err, http.StatusOK)
}

func (r *Router) retryICPTask(c *gin.Context) {
	if !r.icpTasksConfigured(c) {
		return
	}
	t, err := r.svc.ICP.Retry(c.Request.Context(), c.Param("id"))
	response(c, t, err, http.StatusOK)
}

func (r *Router) deleteICPTask(c *gin.Context) {
	if !r.icpTasksConfigured(c) {
		return
	}
	response(c, nil, r.svc.ICP.Delete(c.Request.Context(), c.Param("id")), http.StatusNoContent)
}

func (r *Router) batchICPTasks(c *gin.Context) {
	if !r.icpTasksConfigured(c) {
		return
	}
	var req struct {
		Action string   `json:"action"`
		IDs    []string `json:"ids"`
	}
	if !bind(c, &req) {
		return
	}
	res, err := r.svc.ICP.Batch(c.Request.Context(), req.Action, req.IDs)
	response(c, res, err, http.StatusOK)
}

func (r *Router) batchExportICPTasks(c *gin.Context) {
	if !r.icpTasksConfigured(c) {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if !bind(c, &req) {
		return
	}
	tasks, err := r.svc.ICP.ExportTasks(c.Request.Context(), req.IDs)
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	var buf strings.Builder
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	writeICPCSVRow(w, []string{"查询内容", "类型", "域名/名称", "包名", "版本", "网站名称", "备案主体", "主体性质", "主备案号", "服务备案号", "内容类型", "审核时间", "限制访问"})
	for _, t := range tasks {
		for _, rec := range t.Records {
			name := rec.Domain
			if name == "" {
				name = rec.ServiceName
			}
			if name == "" {
				name = rec.AppName
			}
			writeICPCSVRow(w, []string{t.Query, icpTypeLabel(t.QueryType), name, rec.PackageName, rec.Version, rec.ServiceName, rec.UnitName, rec.NatureName,
				rec.MainLicence, rec.ServiceLicence, rec.ContentTypeName, rec.UpdateRecordTime, rec.LimitAccess})
		}
	}
	w.Flush()
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="icp-tasks.csv"`)
	c.String(http.StatusOK, buf.String())
}

func (r *Router) exportICPTask(c *gin.Context) {
	if !r.icpTasksConfigured(c) {
		return
	}
	t, err := r.svc.ICP.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if strings.EqualFold(c.Query("format"), "json") {
		c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="icp-%d.json"`, t.Seq))
		c.JSON(http.StatusOK, t.Records)
		return
	}
	var buf strings.Builder
	buf.WriteString("\ufeff") // BOM so Excel opens UTF-8 CSV correctly
	w := csv.NewWriter(&buf)
	writeICPCSVRow(w, []string{"类型", "域名/名称", "包名", "版本", "网站名称", "备案主体", "主体性质", "主备案号", "服务备案号", "内容类型", "审核时间", "限制访问"})
	for _, rec := range t.Records {
		name := rec.Domain
		if name == "" {
			name = rec.ServiceName
		}
		if name == "" {
			name = rec.AppName
		}
		writeICPCSVRow(w, []string{icpTypeLabel(t.QueryType), name, rec.PackageName, rec.Version, rec.ServiceName, rec.UnitName, rec.NatureName,
			rec.MainLicence, rec.ServiceLicence, rec.ContentTypeName, rec.UpdateRecordTime, rec.LimitAccess})
	}
	w.Flush()
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="icp-%d.csv"`, t.Seq))
	c.String(http.StatusOK, buf.String())
}

func writeICPCSVRow(w *csv.Writer, row []string) {
	safe := make([]string, len(row))
	for i, cell := range row {
		safe[i] = neutralizeCSVFormula(cell)
	}
	_ = w.Write(safe)
}

// neutralizeCSVFormula prevents spreadsheet evaluation even when a dangerous
// prefix is hidden behind whitespace, control characters or a BOM.
func neutralizeCSVFormula(cell string) string {
	for _, r := range cell {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff' {
			continue
		}
		switch r {
		case '=', '+', '-', '@':
			return "'" + cell
		default:
			return cell
		}
	}
	return cell
}

func icpTypeLabel(t string) string {
	switch t {
	case "app":
		return "APP"
	case "mapp":
		return "小程序"
	case "kapp":
		return "快应用"
	default:
		return "网站"
	}
}
