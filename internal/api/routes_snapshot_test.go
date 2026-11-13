package api_test

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/api"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/routes.golden")

// TestRouteTableSnapshot freezes the public REST surface. Any route added,
// removed or re-pathed must be acknowledged by regenerating the golden file
// with `go test ./internal/api -run TestRouteTableSnapshot -update`. This is
// what makes the router.go split (W2) provably behaviour-preserving.
func TestRouteTableSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	// A zero-value Router is enough: Mount only closes over handler receivers,
	// it never dereferences the services at registration time.
	api.New(nil, nil, "").Mount(engine)

	got := make([]string, 0, len(engine.Routes()))
	for _, r := range engine.Routes() {
		got = append(got, fmt.Sprintf("%-7s %s", r.Method, r.Path))
	}
	sort.Strings(got)
	rendered := strings.Join(got, "\n") + "\n"

	goldenPath := filepath.Join("testdata", "routes.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(goldenPath, []byte(rendered), 0o644))
		t.Logf("updated %s (%d routes)", goldenPath, len(got))
		return
	}

	want, err := os.ReadFile(goldenPath)
	require.NoError(t, err, "run `go test ./internal/api -run TestRouteTableSnapshot -update` to create it")
	require.Equal(t, string(want), rendered, "route table changed; regenerate the golden file if intentional")
	require.GreaterOrEqual(t, len(got), 200, "the suite is supposed to cover ~207 routes")
}
