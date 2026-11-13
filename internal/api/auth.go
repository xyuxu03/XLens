package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/user"
)

func (r *Router) authLogin(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		UserName string `json:"userName"`
		Password string `json:"password"`
	}
	if !bind(c, &req) {
		return
	}
	session, err := r.authSvc.Login(c.Request.Context(), req.UserName, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrNoUsers):
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		case errors.Is(err, auth.ErrUserDisabled):
			r.recordAuditAs(c, req.UserName, audit.ActionLoginFailed, "user", req.UserName, "disabled")
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		default:
			r.recordAuditAs(c, req.UserName, audit.ActionLoginFailed, "user", req.UserName, "invalid credentials")
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid username or password"})
		}
		return
	}
	r.recordAuditAs(c, req.UserName, audit.ActionLoginSuccess, "user", req.UserName, "")
	c.JSON(http.StatusOK, session)
}

func (r *Router) authRefresh(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !bind(c, &req) {
		return
	}
	session, err := r.authSvc.Refresh(c.Request.Context(), req.RefreshToken)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
		return
	}
	c.JSON(http.StatusOK, session)
}

func (r *Router) authRegister(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		UserName string `json:"userName"`
		Password string `json:"password"`
	}
	if !bind(c, &req) {
		return
	}
	session, err := r.authSvc.Register(c.Request.Context(), req.UserName, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrRegistrationClosed):
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		case errors.Is(err, user.ErrConflict):
			c.JSON(http.StatusConflict, gin.H{"error": "username already exists"})
		case auth.IsBadRequest(err):
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	r.recordAuditAs(c, req.UserName, audit.ActionRegistered, "user", req.UserName, "first boot setup")
	c.JSON(http.StatusOK, session)
}

func (r *Router) authSetupStatus(c *gin.Context) {
	if r.authSvc == nil {
		// Account system not enabled: nothing to set up.
		c.JSON(http.StatusOK, gin.H{"initialized": true})
		return
	}
	ok, err := r.authSvc.Initialized(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"initialized": ok})
}

func (r *Router) authUserInfo(c *gin.Context) {
	p := principalOf(c)
	if p == nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	c.JSON(http.StatusOK, r.authSvc.UserInfoFor(p))
}

func (r *Router) listUsers(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	users, err := r.authSvc.List(c.Request.Context())
	response(c, users, err, http.StatusOK)
}

func (r *Router) createUser(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if !bind(c, &req) {
		return
	}
	if req.Role == "" {
		req.Role = string(user.RoleViewer)
	}
	u, err := r.authSvc.CreateUser(c.Request.Context(), req.Username, req.Password, user.Role(req.Role))
	if err == nil {
		r.recordAudit(c, audit.ActionUserCreated, "user", u.ID, req.Username+" role="+req.Role)
	}
	response(c, u, err, http.StatusCreated)
}

func (r *Router) patchUser(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		Password *string `json:"password,omitempty"`
		Role     *string `json:"role,omitempty"`
		Disabled *bool   `json:"disabled,omitempty"`
	}
	if !bind(c, &req) {
		return
	}
	ctx := c.Request.Context()
	id := c.Param("id")
	switch {
	case req.Password != nil:
		err := r.authSvc.SetPassword(ctx, id, *req.Password)
		if err == nil {
			r.recordAudit(c, audit.ActionUserUpdated, "user", id, "password changed")
		}
		response(c, nil, err, http.StatusOK)
	case req.Role != nil:
		err := r.authSvc.SetRole(ctx, id, user.Role(*req.Role))
		if err == nil {
			r.recordAudit(c, audit.ActionUserUpdated, "user", id, "role="+*req.Role)
		}
		response(c, nil, err, http.StatusOK)
	case req.Disabled != nil:
		err := r.authSvc.SetDisabled(ctx, id, *req.Disabled)
		if err == nil {
			r.recordAudit(c, audit.ActionUserUpdated, "user", id, fmt.Sprintf("disabled=%v", *req.Disabled))
		}
		response(c, nil, err, http.StatusOK)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to update"})
	}
}

// ---------------------------------------------------------------------------
// MCP agent credentials
// ---------------------------------------------------------------------------
