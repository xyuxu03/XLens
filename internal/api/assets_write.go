package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// updateAssetTags applies operator tag additions/removals (结果治理: 待测试 /
// 入口 / 自定义标签), mirroring ARL's site add_tag/delete_tag endpoints.
func (r *Router) updateAssetTags(c *gin.Context) {
	var req struct {
		ID     string   `json:"id"`
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if !bind(c, &req) {
		return
	}
	if req.ID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id is required"})
		return
	}
	a, err := r.svc.Queries.UpdateAssetTags(c.Request.Context(), req.ID, req.Add, req.Remove)
	if err == nil && secretHidden(c) {
		a = asset.MaskedAsset(a)
	}
	response(c, a, err, http.StatusOK)
}

// bulkDeleteAssets deletes the selected assets (and their edges).
func (r *Router) bulkDeleteAssets(c *gin.Context) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if !bind(c, &req) {
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ids is required"})
		return
	}
	n, err := r.svc.Queries.DeleteAssets(c.Request.Context(), req.IDs)
	response(c, gin.H{"deleted": n}, err, http.StatusOK)
}
