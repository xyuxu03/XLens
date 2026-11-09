package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

func (r *Router) falsePositiveReady(c *gin.Context) bool {
	if r.svc.FalsePositives == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "false-positive store not configured"})
		return false
	}
	return true
}

func (r *Router) listFalsePositives(c *gin.Context) {
	if !r.falsePositiveReady(c) {
		return
	}
	items, err := r.svc.FalsePositives.List(c.Request.Context(), c.Query("search"), intQuery(c, "offset", 0), intQuery(c, "limit", 50))
	response(c, items, err, http.StatusOK)
}

func (r *Router) createFalsePositive(c *gin.Context) {
	if !r.falsePositiveReady(c) {
		return
	}
	var rule model.FalsePositive
	if !bind(c, &rule) {
		return
	}
	if err := r.svc.FalsePositives.Create(c.Request.Context(), &rule); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "false_positive_created", "finding_suppression", rule.ID, rule.TemplateID)
	response(c, rule, nil, http.StatusCreated)
}

func (r *Router) updateFalsePositive(c *gin.Context) {
	if !r.falsePositiveReady(c) {
		return
	}
	var rule model.FalsePositive
	if !bind(c, &rule) {
		return
	}
	if err := r.svc.FalsePositives.Update(c.Request.Context(), c.Param("id"), &rule); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "false_positive_updated", "finding_suppression", c.Param("id"), rule.TemplateID)
	response(c, rule, nil, http.StatusOK)
}

func (r *Router) deleteFalsePositive(c *gin.Context) {
	if !r.falsePositiveReady(c) {
		return
	}
	if err := r.svc.FalsePositives.Delete(c.Request.Context(), c.Param("id")); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "false_positive_deleted", "finding_suppression", c.Param("id"), "")
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
