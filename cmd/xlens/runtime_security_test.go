package main

import (
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/config"
)

func TestLimitRequestBodiesReturns413(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, chunked := range []bool{false, true} {
		t.Run(map[bool]string{false: "content-length", true: "chunked"}[chunked], func(t *testing.T) {
			router := gin.New()
			router.Use(limitRequestBodies(16))
			router.POST("/submit", func(gc *gin.Context) {
				_, err := io.ReadAll(gc.Request.Body)
				if err != nil {
					gc.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
					return
				}
				gc.Status(http.StatusNoContent)
			})
			req := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(strings.Repeat("x", 32)))
			if chunked {
				req.ContentLength = -1
			}
			resp := httptest.NewRecorder()
			router.ServeHTTP(resp, req)
			require.Equal(t, http.StatusRequestEntityTooLarge, resp.Code)
		})
	}
}

func TestLoopbackListen(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8080", "[::1]:8080", "localhost:8080"} {
		require.True(t, loopbackListen(address), address)
	}
	for _, address := range []string{"0.0.0.0:8080", ":8080", "192.0.2.1:8080", "example.com:8080"} {
		require.False(t, loopbackListen(address), address)
	}
}

func TestUserCommandFlagsShareBootDirectory(t *testing.T) {
	fs := flag.NewFlagSet("user list", flag.ContinueOnError)
	fs.String("u", "", "username")
	fs.String("p", "", "password")
	fs.String("r", "", "role")
	_, dataDir := registerBootFlags(fs)
	require.NoError(t, fs.Parse([]string{"--data-dir", "/tmp/xlens-user-test", "list"}))
	require.Equal(t, "/tmp/xlens-user-test", *dataDir)
}

func TestExecutionConfigUsesCapabilityTimeout(t *testing.T) {
	cfg, err := config.Load("")
	require.NoError(t, err)
	cfg.Engine.Capabilities = map[string]config.CapabilityConfig{
		"crawl": {Concurrency: 3, Timeout: 42 * time.Second},
	}
	execution := executionConfig(cfg, "crawl", 0)
	require.Equal(t, 3, execution.Concurrency)
	require.Equal(t, 42*time.Second, execution.Timeout)
	execution = executionConfig(cfg, "crawl", 2*time.Minute)
	require.Equal(t, 2*time.Minute, execution.Timeout, "adapter timeout retains precedence")
}
