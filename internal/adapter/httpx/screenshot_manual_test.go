package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
)

func TestLiveScreenshot(t *testing.T) {
	if os.Getenv("SHOT_LIVE") != "1" {
		t.Skip("set SHOT_LIVE=1 to launch Chrome")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body style='background:#123'><h1 style='color:#fff'>xlens screenshot</h1></body></html>"))
	}))
	defer srv.Close()
	a := New(Config{}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	png, err := a.Screenshot(ctx, capability.ScreenshotQuery{Target: srv.URL, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	if len(png) < 100 {
		t.Fatalf("screenshot too small: %d", len(png))
	}
	t.Logf("png bytes=%d", len(png))
}
