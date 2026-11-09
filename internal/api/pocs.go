package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/service"
)

func (r *Router) pocReady(c *gin.Context) bool {
	if r.svc.PoCs == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "PoC store not configured"})
		return false
	}
	return true
}

func (r *Router) listPoCPlugins(c *gin.Context) {
	if !r.pocReady(c) {
		return
	}
	items, err := r.svc.PoCs.List(c.Request.Context(), c.Query("search"))
	response(c, gin.H{"items": items, "total": len(items)}, err, http.StatusOK)
}

func (r *Router) createPoCPlugin(c *gin.Context) {
	if !r.pocReady(c) {
		return
	}
	var req struct {
		PluginName string `json:"plugin_name"`
		Content    string `json:"content"`
	}
	if !bind(c, &req) {
		return
	}
	name := strings.TrimSuffix(req.PluginName, ".py") + ".py"
	if err := r.svc.PoCs.Save(name, req.Content); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "poc_plugin_created", "poc_plugin", name, "")
	response(c, gin.H{"plugin_name": name, "saved": true}, nil, http.StatusCreated)
}

func (r *Router) pocPluginSource(c *gin.Context) {
	if !r.pocReady(c) {
		return
	}
	source, err := r.svc.PoCs.Source(c.Query("name"))
	response(c, gin.H{"name": c.Query("name"), "content": source}, err, http.StatusOK)
}

func (r *Router) savePoCPluginSource(c *gin.Context) {
	if !r.pocReady(c) {
		return
	}
	var req struct {
		PluginName string `json:"plugin_name"`
		Content    string `json:"content"`
	}
	if !bind(c, &req) {
		return
	}
	if err := r.svc.PoCs.Save(req.PluginName, req.Content); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "poc_plugin_updated", "poc_plugin", req.PluginName, "")
	response(c, gin.H{"saved": true}, nil, http.StatusOK)
}

func (r *Router) deletePoCPlugin(c *gin.Context) {
	if !r.pocReady(c) {
		return
	}
	n, err := r.svc.PoCs.Delete([]string{c.Query("name")})
	response(c, gin.H{"deleted": n}, err, http.StatusOK)
}

func (r *Router) deletePoCPlugins(c *gin.Context) {
	if !r.pocReady(c) {
		return
	}
	var req struct {
		Names []string `json:"names"`
	}
	if !bind(c, &req) {
		return
	}
	n, err := r.svc.PoCs.Delete(req.Names)
	response(c, gin.H{"deleted": n}, err, http.StatusOK)
}

func (r *Router) uploadPoCPlugin(c *gin.Context) {
	if !r.pocReady(c) {
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "multipart field 'file' is required"})
		return
	}
	if fh.Size > 512<<10 {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Python plugin exceeds 512KB"})
		return
	}
	file, err := fh.Open()
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, 512<<10))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if err := r.svc.PoCs.Save(fh.Filename, string(data)); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "poc_plugin_uploaded", "poc_plugin", fh.Filename, "")
	response(c, gin.H{"saved": true}, nil, http.StatusCreated)
}

func (r *Router) exportPoCPlugins(c *gin.Context) {
	if !r.pocReady(c) {
		return
	}
	var req struct {
		Names []string `json:"names"`
	}
	if !bind(c, &req) {
		return
	}
	if len(req.Names) == 0 || len(req.Names) > 500 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "select between 1 and 500 plugins"})
		return
	}
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", `attachment; filename="xlens-poc-plugins.zip"`)
	c.Header("X-Content-Type-Options", "nosniff")
	if err := r.svc.PoCs.Export(req.Names, c.Writer); err != nil {
		r.recordAudit(c, "poc_plugin_export_failed", "poc_plugin", "", fmt.Sprint(len(req.Names)))
	}
}

func (r *Router) downloadPoCTemplate(c *gin.Context) {
	c.Header("Content-Type", "text/x-python; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="poc_template.py"`)
	c.String(http.StatusOK, service.DefaultPythonPoCTemplate)
}

func (r *Router) syncPoCPlugins(c *gin.Context) {
	if !r.pocReady(c) {
		return
	}
	items, err := r.svc.PoCs.List(c.Request.Context(), "")
	response(c, gin.H{"synchronized": len(items)}, err, http.StatusOK)
}
