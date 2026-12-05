package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/rules"
)

// Custom pipelines (ADR 0010 CRUD/validate/import/export) were removed with
// the mutable-DAG executor: every scan now runs a fixed recipe. The
// converter registry below stays as read-only metadata — capability edges are
// still what the console renders when explaining what a built-in pipeline
// chains together. Stored custom pipeline rows are no longer reachable; scan
// history remains readable regardless (scans carry their materialized
// stages, not pipeline definitions).

// listConverters returns the registered stage-edge converters (metadata).
func (r *Router) listConverters(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"converters": rules.ListConverters()})
}
