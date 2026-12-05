package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/finding"
)

// ---------------------------------------------------------------------------
// Finding triage (/assets/triage)
//
// The manual verdict layer shared by secret, vulnerability and takeover
// findings (finding.Service owns the storage contract). Viewer reads OK;
// writes are admin (the read-only middleware blocks viewers on PUT).
// Re-scans never reset a triage — that guarantee lives in the service, which
// only upserts fields explicitly written here.
// ---------------------------------------------------------------------------

// mapFindingError projects the finding-domain sentinels onto the transport
// envelope. Ownership mismatches (wrong project, missing asset) map to an
// unobservable 404 so cross-project existence never leaks.
func mapFindingError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, finding.ErrTriageNotFound):
		return contract.NotFound("finding triage not found")
	case errors.Is(err, finding.ErrTriageAssetMismatch), errors.Is(err, finding.ErrTriageAssetMissing):
		return contract.NotFound("asset not found")
	case errors.Is(err, finding.ErrInvalidTriageStatus):
		return contract.Invalid(err.Error())
	case errors.Is(err, finding.ErrContentNotFound):
		return contract.NotFound("asset content not found")
	case errors.Is(err, finding.ErrContentNotText):
		return contract.Invalid(err.Error())
	default:
		return err
	}
}

// triageReady answers the optional-service gate.
func (r *Router) triageReady(c *gin.Context) bool {
	if r.svc.Findings == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "finding store not configured"})
		return false
	}
	return true
}

// listAssetTriage handles GET /assets/triage?project_id&status&limit&offset
// (+with_total=1). status filters by one of new|confirmed|ignored|
// false_positive|resolved; empty lists all triaged assets.
func (r *Router) listAssetTriage(c *gin.Context) {
	if !r.triageReady(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	status := strings.TrimSpace(c.Query("status"))
	if status != "" && !finding.ValidTriageStatus(status) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown triage status " + status})
		return
	}
	limit, ok := boundedIntQuery(c, "limit", 100, 1, 500)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000)
	if !ok {
		return
	}
	list, err := r.svc.Findings.ListTriage(c.Request.Context(), projectID, status, limit, offset)
	if err != nil {
		response(c, nil, mapFindingError(err), http.StatusOK)
		return
	}
	if c.Query("with_total") == "1" {
		total, terr := r.svc.Findings.CountTriage(c.Request.Context(), projectID, status)
		if terr != nil {
			response(c, nil, mapFindingError(terr), http.StatusOK)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": list, "total": total, "offset": offset, "limit": limit})
		return
	}
	response(c, list, nil, http.StatusOK)
}

// getAssetTriage handles GET /assets/triage/:id?project_id= where :id is the
// asset id. Missing triage rows answer 404 — "no verdict recorded yet".
func (r *Router) getAssetTriage(c *gin.Context) {
	if !r.triageReady(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	triage, err := r.svc.Findings.GetTriage(c.Request.Context(), projectID, c.Param("id"))
	response(c, triage, mapFindingError(err), http.StatusOK)
}

// setAssetTriage handles PUT /assets/triage/:id {project_id?, status, note}.
// ACL writes are the middleware's (viewer blocked on PUT); status validation
// and the rescan-stability guarantee live in the service.
func (r *Router) setAssetTriage(c *gin.Context) {
	if !r.triageReady(c) {
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		Status    string `json:"status"`
		Note      string `json:"note"`
	}
	if !bind(c, &req) {
		return
	}
	projectID, err := r.resolveWatchProject(c, firstNonEmpty(req.ProjectID, c.Query("project_id")))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if !r.validateTriageProjectAsset(c, projectID, c.Param("id")) {
		return
	}
	updatedBy := principalActor(c)
	triage, err := r.svc.Findings.SetTriage(c.Request.Context(), projectID, c.Param("id"), req.Status, req.Note, updatedBy)
	response(c, triage, mapFindingError(err), http.StatusOK)
}

// validateTriageProjectAsset enforces project affinity for a triage write.
// The triage row is keyed by (project_id, asset_id), and both values came from
// the request, so the API must refuse an asset from another project (that
// would let A's asset inherit B's manual verdict, or vice versa).
func (r *Router) validateTriageProjectAsset(c *gin.Context, projectID, assetID string) bool {
	if projectID == "" || assetID == "" {
		response(c, nil, contract.NotFound("asset not found"), http.StatusOK)
		return false
	}
	target, err := r.svc.Queries.GetAsset(c.Request.Context(), assetID)
	if err != nil || target == nil || target.ProjectID != projectID {
		response(c, nil, contract.NotFound("asset not found"), http.StatusOK)
		return false
	}
	return true
}

// principalActor names the authenticated principal for audit-style fields;
// local/permissive runs attribute to "local".
func principalActor(c *gin.Context) string {
	if p := principalOf(c); p != nil {
		return p.Username
	}
	return "local"
}
