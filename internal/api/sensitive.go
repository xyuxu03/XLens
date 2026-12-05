package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	sens "github.com/xyuxu/xlens/internal/capability/sensitive"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/sensitive"
)

// ---------------------------------------------------------------------------
// Sensitive detection rules (/sensitive/rules)
//
// The console surface over sensitive.RuleService. Two scopes:
//
//   - project_id set: the per-project effective view — builtin catalog plus
//     global custom rules plus project custom rules, with this project's
//     enable/disable overrides applied. Writes are admin (the read-only
//     middleware already blocks viewers), project-scoped: projects mutate
//     only their own rules, never the global catalog.
//   - project_id empty: the global catalog. Writes (create/update/delete
//     and the global toggle) are system_admin only — the empty project_id
//     never bypasses the privilege gate.
//
// Builtins are read-only constants; they carry no global switch. Enabling or
// disabling a builtin (or global custom) for one project lands in the
// project's override table via the enable endpoint.
// ---------------------------------------------------------------------------

// sensitiveRulesReady answers the optional-service gate (501 like every other
// store-backed feature).
func (r *Router) sensitiveRulesReady(c *gin.Context) bool {
	if r.svc.SensitiveRules == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "sensitive rule store not configured"})
		return false
	}
	return true
}

// sensitiveRuleRequest is the create/update payload: an optional project_id
// selecting the scope plus the rule spec, flattened into the JSON body by
// the embedded-struct promotion of encoding/json (id, name, pattern,
// keywords, severity, value_group, description, enabled).
type sensitiveRuleRequest struct {
	ProjectID string `json:"project_id"`
	sens.RuleSpec
}

// resolveSensitiveScope maps the public project addressing form (seq or id)
// onto the internal id; empty stays empty = global scope.
func (r *Router) resolveSensitiveScope(c *gin.Context, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if p, err := r.svc.Projects.ResolveID(c.Request.Context(), raw); err == nil && p != "" {
		return p, nil
	}
	return raw, nil
}

// requireSystemAdminGate is the in-handler global-scope privilege check —
// the same contract requireSystemAdmin() enforces for the admin group.
// Local/permissive mode (no principal) is refused, so an empty project_id
// never sneaks a global write past authentication.
func requireSystemAdminGate(c *gin.Context) bool {
	if p := principalOf(c); p == nil || !p.CanManageUsers() {
		c.JSON(http.StatusForbidden, gin.H{"error": "system_admin role required"})
		return false
	}
	return true
}

// mapSensitiveError projects the service sentinels onto the transport error
// conventions (404/409/422 via mapError); unknown errors fall through to the
// generic 500. ErrGlobalRuleReadOnly is answered 403 by the handlers that can
// produce it (it needs a clean message, not the shared "forbidden" text).
func mapSensitiveError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sensitive.ErrRuleNotFound), errors.Is(err, sensitive.ErrOverrideNotFound):
		return contract.NotFound("sensitive rule not found")
	case errors.Is(err, sensitive.ErrRuleExists):
		return contract.Conflict("sensitive rule already exists")
	case errors.Is(err, sensitive.ErrInvalidRule), errors.Is(err, sensitive.ErrInvalidScope):
		return contract.Invalid(err.Error())
	default:
		return err
	}
}

// listSensitiveRules handles GET /sensitive/rules: search/source/enabled
// filters plus pagination; with_total=1 returns the paged envelope.
func (r *Router) listSensitiveRules(c *gin.Context) {
	if !r.sensitiveRulesReady(c) {
		return
	}
	limit, ok := boundedIntQuery(c, "limit", 100, 1, 1000)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000)
	if !ok {
		return
	}
	q := sensitive.RuleQuery{Limit: limit, Offset: offset, Search: c.Query("search")}
	switch source := strings.TrimSpace(c.Query("source")); source {
	case "":
	case sensitive.SourceBuiltin, sensitive.SourceCustom:
		q.Source = source
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "source must be builtin or custom"})
		return
	}
	if raw := c.Query("enabled"); raw != "" {
		v, valid := parseBoolQuery(raw)
		if !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "enabled must be true/false or 1/0"})
			return
		}
		q.Enabled = &v
	}
	list, total, err := r.sensitiveRulePage(c, q)
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if c.Query("with_total") == "1" {
		c.JSON(http.StatusOK, gin.H{"items": list, "total": total, "offset": offset, "limit": limit})
		return
	}
	response(c, list, nil, http.StatusOK)
}

// sensitiveRulePage returns one page of the selected scope view plus the
// filtered total; scope routing lives in exactly one place.
func (r *Router) sensitiveRulePage(c *gin.Context, q sensitive.RuleQuery) (list []sensitive.Rule, total int, err error) {
	projectID, err := r.resolveSensitiveScope(c, c.Query("project_id"))
	if err != nil {
		return nil, 0, err
	}
	if projectID == "" {
		list, err = r.svc.SensitiveRules.ListGlobalRules(c.Request.Context(), q)
		if err != nil {
			return nil, 0, mapSensitiveError(err)
		}
		total, err = r.svc.SensitiveRules.CountGlobalRules(c.Request.Context(), q)
		return list, total, mapSensitiveError(err)
	}
	list, err = r.svc.SensitiveRules.ListForProject(c.Request.Context(), projectID, q)
	if err != nil {
		return nil, 0, mapSensitiveError(err)
	}
	total, err = r.svc.SensitiveRules.CountForProject(c.Request.Context(), projectID, q)
	return list, total, mapSensitiveError(err)
}

// getSensitiveRule handles GET /sensitive/rules/:ref. The ref is a custom
// rule id or a builtin id in either form ("aws-access-key-id",
// "builtin:aws-access-key-id").
func (r *Router) getSensitiveRule(c *gin.Context) {
	if !r.sensitiveRulesReady(c) {
		return
	}
	ref := strings.TrimSpace(c.Param("ref"))
	if ref == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "rule ref is required"})
		return
	}
	projectID, err := r.resolveSensitiveScope(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if projectID == "" {
		rule, gerr := r.svc.SensitiveRules.GetGlobalRule(c.Request.Context(), ref)
		response(c, rule, mapSensitiveError(gerr), http.StatusOK)
		return
	}
	rule, gerr := r.svc.SensitiveRules.GetRule(c.Request.Context(), projectID, ref)
	response(c, rule, mapSensitiveError(gerr), http.StatusOK)
}

// createSensitiveRule handles POST /sensitive/rules: pattern/keywords/
// severity validation belongs to the service; scope selection and the
// system_admin gate for the global catalog belong here.
func (r *Router) createSensitiveRule(c *gin.Context) {
	if !r.sensitiveRulesReady(c) {
		return
	}
	var req sensitiveRuleRequest
	if !bind(c, &req) {
		return
	}
	projectID, err := r.resolveSensitiveScope(c, req.ProjectID)
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if projectID == "" && !requireSystemAdminGate(c) {
		return
	}
	var scope *string
	if projectID != "" {
		p := projectID
		scope = &p
	}
	rule, err := r.svc.SensitiveRules.CreateRule(c.Request.Context(), scope, req.RuleSpec)
	response(c, rule, mapSensitiveError(err), http.StatusCreated)
}

// updateSensitiveRule handles PUT /sensitive/rules/:ref.
//
// Project scope: only the project's own local rule updates; a global rule id
// is 403 (global read-only from project scope) and another project's rule is
// 404. Global scope (empty project_id): system_admin only.
func (r *Router) updateSensitiveRule(c *gin.Context) {
	if !r.sensitiveRulesReady(c) {
		return
	}
	ref := strings.TrimSpace(c.Param("ref"))
	if ref == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "rule ref is required"})
		return
	}
	var req sensitiveRuleRequest
	if !bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.ID) != "" && strings.TrimSpace(req.ID) != ref {
		c.JSON(http.StatusBadRequest, gin.H{"error": "rule id cannot be changed in update"})
		return
	}
	projectID, err := r.resolveSensitiveScope(c, firstNonEmpty(c.Query("project_id"), req.ProjectID))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if projectID == "" {
		if !requireSystemAdminGate(c) {
			return
		}
		rule, uerr := r.svc.SensitiveRules.UpdateGlobalRule(c.Request.Context(), ref, req.RuleSpec)
		response(c, rule, mapSensitiveError(uerr), http.StatusOK)
		return
	}
	rule, uerr := r.svc.SensitiveRules.UpdateRule(c.Request.Context(), projectID, ref, req.RuleSpec)
	if errors.Is(uerr, sensitive.ErrGlobalRuleReadOnly) {
		c.JSON(http.StatusForbidden, gin.H{"error": "global sensitive rule is read-only from project scope"})
		return
	}
	response(c, rule, mapSensitiveError(uerr), http.StatusOK)
}

// deleteSensitiveRule handles DELETE /sensitive/rules/:ref with the same
// scope ladder as update (empty project_id = global, system_admin only).
func (r *Router) deleteSensitiveRule(c *gin.Context) {
	if !r.sensitiveRulesReady(c) {
		return
	}
	ref := strings.TrimSpace(c.Param("ref"))
	if ref == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "rule ref is required"})
		return
	}
	projectID, err := r.resolveSensitiveScope(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if projectID == "" {
		if !requireSystemAdminGate(c) {
			return
		}
		response(c, gin.H{"deleted": true}, mapSensitiveError(r.svc.SensitiveRules.DeleteGlobalRule(c.Request.Context(), ref)), http.StatusOK)
		return
	}
	err = r.svc.SensitiveRules.DeleteRule(c.Request.Context(), projectID, ref)
	if errors.Is(err, sensitive.ErrGlobalRuleReadOnly) {
		c.JSON(http.StatusForbidden, gin.H{"error": "global sensitive rule is read-only from project scope"})
		return
	}
	response(c, gin.H{"deleted": true}, mapSensitiveError(err), http.StatusOK)
}

// toggleSensitiveRule handles POST /sensitive/rules/:ref/enable and
// /sensitive/rules/:ref/disable (the latter forces enabled=false). Body:
// {"project_id": "...", "enabled": true} — the query form also works.
//
// Project scope: per-project override, admin; covers builtins ("builtin:" or
// bare id), global customs and project-local customs. Global scope (empty
// project_id): system_admin catalog default; custom rules only — builtins
// have no global switch by design.
func (r *Router) toggleSensitiveRule(c *gin.Context) {
	if !r.sensitiveRulesReady(c) {
		return
	}
	r.toggleSensitiveRuleScoped(c, false)
}

func (r *Router) disableSensitiveRule(c *gin.Context) {
	if !r.sensitiveRulesReady(c) {
		return
	}
	r.toggleSensitiveRuleScoped(c, true)
}

func (r *Router) toggleSensitiveRuleScoped(c *gin.Context, forceDisabled bool) {
	ref := strings.TrimSpace(c.Param("ref"))
	if ref == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "rule ref is required"})
		return
	}
	var body struct {
		ProjectID string `json:"project_id"`
		Enabled   *bool  `json:"enabled"`
	}
	if c.Request.ContentLength > 0 && !bind(c, &body) {
		return
	}
	enabled := !forceDisabled
	if body.Enabled != nil {
		enabled = *body.Enabled
	} else if !forceDisabled {
		if raw := c.Query("enabled"); raw != "" {
			v, valid := parseBoolQuery(raw)
			if !valid {
				c.JSON(http.StatusBadRequest, gin.H{"error": "enabled must be true/false or 1/0"})
				return
			}
			enabled = v
		}
	}
	projectID, err := r.resolveSensitiveScope(c, firstNonEmpty(body.ProjectID, c.Query("project_id")))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if projectID == "" {
		if !requireSystemAdminGate(c) {
			return
		}
		if strings.HasPrefix(ref, sensitive.BuiltinRulePrefix) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "builtin rules have no global toggle; configure a project override instead"})
			return
		}
		rule, terr := r.svc.SensitiveRules.SetGlobalEnabled(c.Request.Context(), ref, enabled)
		response(c, rule, mapSensitiveError(terr), http.StatusOK)
		return
	}
	if terr := r.svc.SensitiveRules.SetEnabled(c.Request.Context(), projectID, ref, enabled); terr != nil {
		response(c, gin.H{"updated": true}, mapSensitiveError(terr), http.StatusOK)
		return
	}
	c.JSON(http.StatusOK, gin.H{"updated": true, "enabled": enabled})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
