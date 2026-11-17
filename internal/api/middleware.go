package api

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/user"
)

func (r *Router) auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		// No credentials configured at all (token empty, accounts off):
		// permissive mode for local/dev runs.
		if r.token == "" && r.authSvc == nil {
			c.Request = c.Request.WithContext(audit.WithActor(c.Request.Context(), "local", audit.KindSystem))
			c.Next()
			return
		}
		h := c.GetHeader("Authorization")
		var principal *auth.Principal
		switch {
		case r.token != "" && subtle.ConstantTimeCompare([]byte(h), []byte("Bearer "+r.token)) == 1:
			principal = &auth.Principal{Kind: user.RoleAdmin, IsAgent: true, Username: "agent"}
		case r.authSvc != nil && strings.HasPrefix(h, "Bearer "):
			p, err := r.authSvc.VerifyAccessContext(c.Request.Context(), strings.TrimPrefix(h, "Bearer "))
			if err != nil {
				c.Header("WWW-Authenticate", "Bearer")
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
			principal = p
		default:
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		// Viewer role: read-only.
		if principal.Kind == user.RoleViewer && c.Request.Method != http.MethodGet &&
			c.Request.Method != http.MethodHead && c.Request.Method != http.MethodOptions {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "viewer role is read-only"})
			return
		}
		c.Set(principalKey, principal)
		// Propagate the principal to service-level audit records (批次 5):
		// scope/egress/delete writes read the actor back from the context.
		kind := audit.KindUser
		if principal.IsAgent {
			kind = audit.KindAgent
		}
		c.Request = c.Request.WithContext(audit.WithActor(c.Request.Context(), principal.Username, kind))
		c.Next()
	}
}

func (r *Router) recordAudit(c *gin.Context, action, objectType, objectID, detail string) {
	e := &audit.Entry{
		Action: action, ObjectType: objectType, ObjectID: objectID,
		Detail: detail, IP: c.ClientIP(),
	}
	if p := principalOf(c); p != nil {
		e.Actor, e.ActorKind = p.Username, audit.KindUser
		if p.IsAgent {
			e.ActorKind = audit.KindAgent
		}
	} else {
		e.Actor, e.ActorKind = "local", audit.KindSystem
	}
	r.svc.Audit.RecordEntry(e)
}

func (r *Router) recordAuditAs(c *gin.Context, actor, action, objectType, objectID, detail string) {
	r.svc.Audit.RecordEntry(&audit.Entry{
		Actor: actor, ActorKind: audit.KindUser,
		Action: action, ObjectType: objectType, ObjectID: objectID,
		Detail: detail, IP: c.ClientIP(),
	})
}

func principalOf(c *gin.Context) *auth.Principal {
	p, _ := c.Get(principalKey)
	pr, _ := p.(*auth.Principal)
	return pr
}

func secretHidden(c *gin.Context) bool {
	p := principalOf(c)
	return p != nil && p.Kind == user.RoleViewer
}

func requireSystemAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := principalOf(c)
		if p == nil || !p.CanManageUsers() {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "system_admin role required"})
			return
		}
		c.Next()
	}
}

// ---------------------------------------------------------------------------
// Auth / users
// ---------------------------------------------------------------------------
