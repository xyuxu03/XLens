package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/service/platform"
)

func (r *Router) mcpConfig(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"enabled":       r.mcpTokens.Enabled(),
		"mcp_path":      "/mcp/core",
		"advanced_path": "/mcp",
		"token_store":   r.mcpTokens.Available(),
	})
}

func (r *Router) mcpSetConfig(c *gin.Context) {
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !bind(c, &req) {
		return
	}
	if req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled is required"})
		return
	}
	r.mcpTokens.SetEnabled(*req.Enabled)
	if r.mcpPolicy != nil {
		if err := r.mcpPolicy.SetEnabled(c.Request.Context(), *req.Enabled); err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
	}
	enabled := "enabled"
	if !*req.Enabled {
		enabled = "disabled"
	}
	r.recordAudit(c, audit.ActionMCPTokensToggled, "mcp", "config", "MCP service "+enabled)
	c.JSON(http.StatusOK, gin.H{"success": true, "enabled": *req.Enabled})
}

func (r *Router) mcpToolPolicy(c *gin.Context) {
	if r.mcpPolicy == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "MCP policy is not configured"})
		return
	}
	cfg, err := r.mcpPolicy.Config(c.Request.Context())
	response(c, cfg, err, http.StatusOK)
}

func (r *Router) mcpSetToolPolicy(c *gin.Context) {
	if r.mcpPolicy == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "MCP policy is not configured"})
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !bind(c, &req) {
		return
	}
	if req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled is required"})
		return
	}
	if err := r.mcpPolicy.SetEnabled(c.Request.Context(), *req.Enabled); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.mcpTokens.SetEnabled(*req.Enabled)
	r.recordAudit(c, audit.ActionMCPTokensToggled, "mcp", "policy", fmt.Sprintf("enabled=%v", *req.Enabled))
	r.mcpToolPolicy(c)
}

func (r *Router) mcpSetToolEnabled(c *gin.Context) {
	if r.mcpPolicy == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "MCP policy is not configured"})
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !bind(c, &req) {
		return
	}
	if req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled is required"})
		return
	}
	if err := r.mcpPolicy.SetToolEnabled(c.Request.Context(), c.Param("name"), *req.Enabled); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "mcp_tool_policy_updated", "mcp_tool", c.Param("name"), fmt.Sprintf("enabled=%v", *req.Enabled))
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (r *Router) mcpListTokens(c *gin.Context) {
	tokens, err := r.mcpTokens.List(c.Request.Context())
	response(c, tokens, err, http.StatusOK)
}

func (r *Router) mcpCreateToken(c *gin.Context) {
	var req struct {
		Name         string     `json:"name"`
		AllowedTools []string   `json:"allowed_tools"`
		ExpiresAt    *time.Time `json:"expires_at"`
	}
	if !bind(c, &req) {
		return
	}
	issued, err := r.mcpTokens.IssueWithOptions(c.Request.Context(), strings.TrimSpace(req.Name), auth.IssueOptions{
		AllowedTools: req.AllowedTools,
		ExpiresAt:    req.ExpiresAt,
	})
	if err != nil {
		mapError(c, err)
		return
	}
	r.recordAudit(c, audit.ActionMCPTokenIssued, "mcp_token", issued.ID, issued.Name)
	base := requestBase(c)
	url := base + "/mcp/core"
	c.JSON(http.StatusCreated, gin.H{
		"success":         true,
		"name":            issued.Name,
		"token":           issued.Plaintext,
		"url":             url,
		"opencode_config": opencodeSnippet(url, issued.Plaintext),
		"hint":            "Token 明文仅此一次可见，请立即保存；关闭后无法再次查看。",
	})
}

func (r *Router) mcpUpdateToken(c *gin.Context) {
	// Pointer fields distinguish "field absent from the request" (preserve
	// the stored value) from "field present and null/empty" (clear it).
	// Without this distinction, a PATCH that only sets allowed_tools would
	// silently re-enable a disabled token, clear its expiry, or drop its
	// tool allowlist — a privilege expansion (XL-P1 audit finding).
	var req struct {
		AllowedTools *[]string  `json:"allowed_tools"`
		ExpiresAt    *time.Time `json:"expires_at"`
		Disabled     *bool      `json:"disabled"`
	}
	if !bind(c, &req) {
		return
	}
	patch := auth.MCPTokenPolicyPatch{}
	if req.AllowedTools != nil {
		v := *req.AllowedTools
		patch.AllowedTools = &v
	}
	if req.ExpiresAt != nil {
		patch.ExpiresAt = req.ExpiresAt
	}
	if req.Disabled != nil {
		v := *req.Disabled
		patch.Disabled = &v
	}
	if err := r.mcpTokens.PatchPolicy(c.Request.Context(), c.Param("id"), patch); err != nil {
		mapError(c, err)
		return
	}
	detail := "policy_patched"
	if req.Disabled != nil {
		detail = fmt.Sprintf("disabled=%v", *req.Disabled)
	}
	r.recordAudit(c, "mcp_token_policy_updated", "mcp_token", c.Param("id"), detail)
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (r *Router) mcpDeleteToken(c *gin.Context) {
	if err := r.mcpTokens.Revoke(c.Request.Context(), c.Param("id")); err != nil {
		mapError(c, err)
		return
	}
	r.recordAudit(c, audit.ActionMCPTokenRevoked, "mcp_token", c.Param("id"), "")
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (r *Router) listAuditLogs(c *gin.Context) {
	q, err := platform.ParseAuditQuery(
		c.Query("action"), c.Query("actor"), c.Query("object_type"), c.Query("object_id"),
		c.Query("since"), c.Query("until"), c.Query("limit"), c.Query("offset"))
	if err != nil {
		mapError(c, err)
		return
	}
	if c.Query("with_total") == "1" {
		total, err := r.svc.Audit.Count(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		items, err := r.svc.Audit.List(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		if items == nil {
			items = []*audit.Entry{}
		}
		c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
		return
	}
	items, err := r.svc.Audit.List(c.Request.Context(), q)
	response(c, items, err, http.StatusOK)
}

func (r *Router) deleteAuditLogs(c *gin.Context) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if !bind(c, &req) {
		return
	}
	deleted, err := r.svc.Audit.Delete(c.Request.Context(), req.IDs)
	if err != nil {
		mapError(c, err)
		return
	}
	r.recordAudit(c, audit.ActionAuditLogsDeleted, "audit_log", "", fmt.Sprintf("deleted=%d", deleted))
	response(c, gin.H{"deleted": deleted}, nil, http.StatusOK)
}
