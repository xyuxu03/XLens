package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service"
)

type Options struct {
	Token string
}

func NewRouter(svc *service.Service, opts Options) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(authMiddleware(opts.Token))

	v1 := r.Group("/api/v1")
	v1.GET("/health", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	v1.GET("/capabilities", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"capabilities": svc.Capabilities()})
	})
	v1.GET("/recipes", func(c *gin.Context) {
		type recipeOut struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		out := make([]recipeOut, 0)
		for _, r := range svc.Recipes() {
			out = append(out, recipeOut{Name: r.Name, Description: r.Description})
		}
		c.JSON(http.StatusOK, gin.H{"recipes": out})
	})

	v1.POST("/projects", createProject(svc))
	v1.GET("/projects", listProjects(svc))
	v1.GET("/projects/:id", getProject(svc))

	v1.POST("/tasks", createTask(svc))
	v1.GET("/tasks", listTasks(svc))
	v1.GET("/tasks/:id", getTask(svc))
	v1.DELETE("/tasks/:id", cancelTask(svc))
	v1.GET("/tasks/:id/results", taskResults(svc))
	v1.GET("/tasks/:id/events", taskEvents(svc))

	v1.POST("/oob/sessions", createOOBSession(svc))
	v1.GET("/oob/sessions/:id", getOOBSession(svc))
	v1.DELETE("/oob/sessions/:id", closeOOBSession(svc))

	v1.GET("/assets", listAssets(svc))
	v1.GET("/assets/:id", getAsset(svc))
	v1.GET("/assets/:id/graph", getAssetGraph(svc))

	return r
}

func authMiddleware(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token == "" {
			c.Next()
			return
		}
		auth := c.GetHeader("Authorization")
		if auth == "Bearer "+token {
			c.Next()
			return
		}
		c.Header("WWW-Authenticate", "Bearer")
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
	}
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrBadRequest):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrOutOfScope):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

type createProjectReq struct {
	Name         string   `json:"name" binding:"required"`
	ScopeDomains []string `json:"scope_domains"`
	ScopeCIDRs   []string `json:"scope_cidrs"`
}

func createProject(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createProjectReq
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		p, err := svc.CreateProject(c.Request.Context(), req.Name, req.ScopeDomains, req.ScopeCIDRs)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusCreated, p)
	}
}

func listProjects(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		projects, err := svc.ListProjects(c.Request.Context())
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"projects": projects})
	}
}

func getProject(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := svc.GetProject(c.Request.Context(), c.Param("id"))
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, p)
	}
}

type createTaskReq struct {
	ProjectID  string         `json:"project_id" binding:"required"`
	Recipe     string         `json:"recipe"`
	Capability string         `json:"capability"`
	Params     map[string]any `json:"params"`
	WaitSec    int            `json:"wait_sec"`
}

func createTask(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createTaskReq
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		t, err := svc.CreateTask(c.Request.Context(), service.CreateTaskRequest{
			ProjectID:  req.ProjectID,
			Recipe:     req.Recipe,
			Capability: req.Capability,
			Params:     req.Params,
			WaitSec:    req.WaitSec,
		})
		if err != nil {
			fail(c, err)
			return
		}
		status := http.StatusAccepted
		if t.Status.Terminal() {
			status = http.StatusOK
		}
		c.JSON(status, t)
	}
}

func listTasks(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		projectID := c.Query("project_id")
		tasks, err := svc.ListTasks(c.Request.Context(), projectID)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"tasks": tasks})
	}
}

func getTask(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		t, err := svc.GetTask(c.Request.Context(), c.Param("id"))
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, t)
	}
}

func cancelTask(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		t, err := svc.CancelTask(c.Request.Context(), c.Param("id"))
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, t)
	}
}

func taskResults(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		assets, err := svc.TaskResults(c.Request.Context(), c.Param("id"))
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"assets": assets})
	}
}

func taskEvents(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		taskID := c.Param("id")
		sub := svc.SubscribeEvents(taskID)
		defer sub.Unsubscribe()

		c.Writer.Header().Set("Content-Type", "text/event-stream")
		c.Writer.Header().Set("Cache-Control", "no-cache")
		c.Writer.Header().Set("Connection", "keep-alive")
		c.Writer.Header().Set("X-Accel-Buffering", "no")
		c.Writer.Flush()

		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()
		clientGone := c.Request.Context().Done()
		for {
			select {
			case <-clientGone:
				return
			case <-heartbeat.C:
				_, _ = fmt.Fprint(c.Writer, ": ping\n\n")
				c.Writer.Flush()
			case ev, ok := <-sub.C():
				if !ok {
					return
				}
				payload, err := json.Marshal(ev)
				if err != nil {
					continue
				}
				_, _ = fmt.Fprintf(c.Writer, "id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.Type, payload)
				c.Writer.Flush()
			}
		}
	}
}

func listAssets(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := asset.AssetQuery{
			ProjectID: c.Query("project_id"),
			Tag:       c.Query("tag"),
			TaskID:    c.Query("task_id"),
			Search:    c.Query("q"),
		}
		if types := c.Query("type"); types != "" {
			for _, t := range strings.Split(types, ",") {
				t = strings.TrimSpace(t)
				if asset.Type(t).Valid() {
					q.Types = append(q.Types, asset.Type(t))
				}
			}
		}
		q.Limit = intQuery(c, "limit", 100)
		q.Offset = intQuery(c, "offset", 0)
		assets, err := svc.QueryAssets(c.Request.Context(), q)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"assets": assets})
	}
}

func intQuery(c *gin.Context, key string, def int) int {
	v := c.Query(key)
	if v == "" {
		return def
	}
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil {
		return def
	}
	return n
}

func getAsset(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		a, err := svc.GetAsset(c.Request.Context(), c.Param("id"))
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, a)
	}
}

func getAssetGraph(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		edges, neighbors, err := svc.AssetGraph(c.Request.Context(), c.Param("id"))
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"edges": edges, "neighbors": neighbors})
	}
}

func createOOBSession(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		info, err := svc.CreateOOBSession(c.Request.Context())
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusCreated, info)
	}
}

func getOOBSession(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		info, interactions, err := svc.GetOOBSession(c.Request.Context(), c.Param("id"))
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"session": info, "interactions": interactions})
	}
}

func closeOOBSession(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := svc.CloseOOBSession(c.Request.Context(), c.Param("id")); err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"closed": true})
	}
}
