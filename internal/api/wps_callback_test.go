package api

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/service"
)

func TestWPSRoutesRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	New(&service.Services{}, nil, "").Mount(e)
	paths := map[string]bool{}
	for _, route := range e.Routes() {
		paths[route.Method+" "+route.Path] = true
	}
	require.True(t, paths["GET /api/v1/webhooks/wps/:id"])
	require.True(t, paths["POST /api/v1/webhooks/wps/:id"])
}

func TestCleanWPSContent(t *testing.T) {
	require.Equal(t, "扫描 example.com", cleanWPSContent(`<at user_id="1">机器人</at> 扫描 example.com`))
	require.Equal(t, "example.com", cleanWPSContent(`@机器人 example.com`))
	require.Equal(t, "", cleanWPSContent(`<at user_id="1">机器人</at>`))
}

func TestExtractWPSTargets(t *testing.T) {
	got := extractWPSTargets("扫描 example.com，和 https://api.example.org/path，IP 1.2.3.4")
	require.Contains(t, got, "example.com")
	require.Contains(t, got, "https://api.example.org/path")
	require.Contains(t, got, "1.2.3.4")
}

func TestWPSSeenCache(t *testing.T) {
	c := &wpsSeenCache{entries: map[string]time.Time{}}
	require.True(t, c.claim("a"))
	require.False(t, c.claim("a"))
	require.True(t, c.claim("b"))
}
