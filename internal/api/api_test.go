package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/testenv"
)

func newTestEnv(t *testing.T) (*httptest.Server, *service.Service, *task.Engine) {
	t.Helper()
	svc, engine, _ := testenv.New(t)
	router := api.NewRouter(svc, api.Options{Token: "test-token"})
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return ts, svc, engine
}

func authed(req *http.Request) *http.Request {
	req.Header.Set("Authorization", "Bearer test-token")
	return req
}

func TestAuth(t *testing.T) {
	ts, _, _ := newTestEnv(t)
	resp, err := http.Get(ts.URL + "/api/v1/health")
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/health", nil)
	resp, err = ts.Client().Do(authed(req))
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestProjectTaskAssetFlow(t *testing.T) {
	ts, svc, _ := newTestEnv(t)
	client := ts.Client()
	project := testenv.NewProject(t, svc)

	body := fmt.Sprintf(`{"project_id":%q,"capability":"dnsx","params":{"names":["www.scanme.sh"]},"wait_sec":5}`, project.ID)
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/tasks", strings.NewReader(body))
	resp, err := client.Do(authed(req))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var created task.Task
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&created))
	resp.Body.Close()
	require.Equal(t, task.TaskCompleted, created.Status)

	req, _ = http.NewRequest("GET", ts.URL+"/api/v1/tasks/"+created.ID, nil)
	resp, err = client.Do(authed(req))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	req, _ = http.NewRequest("GET", ts.URL+"/api/v1/tasks/"+created.ID+"/results", nil)
	resp, err = client.Do(authed(req))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var results struct {
		Assets []*asset.Asset `json:"assets"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&results))
	resp.Body.Close()
	require.NotEmpty(t, results.Assets)

	req, _ = http.NewRequest("GET", ts.URL+"/api/v1/assets?project_id="+project.ID+"&type=subdomain", nil)
	resp, err = client.Do(authed(req))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var assets struct {
		Assets []*asset.Asset `json:"assets"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&assets))
	resp.Body.Close()
	require.NotEmpty(t, assets.Assets)

	req, _ = http.NewRequest("GET", ts.URL+"/api/v1/assets/"+assets.Assets[0].ID+"/graph", nil)
	resp, err = client.Do(authed(req))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	req, _ = http.NewRequest("GET", ts.URL+"/api/v1/tasks?project_id="+project.ID, nil)
	resp, err = client.Do(authed(req))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	req, _ = http.NewRequest("GET", ts.URL+"/api/v1/capabilities", nil)
	resp, err = client.Do(authed(req))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
}

func TestOutOfScopeForbidden(t *testing.T) {
	ts, svc, _ := newTestEnv(t)
	client := ts.Client()
	project := testenv.NewProject(t, svc)

	body := fmt.Sprintf(`{"project_id":%q,"capability":"dnsx","params":{"names":["evil.com"]}}`, project.ID)
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/tasks", strings.NewReader(body))
	resp, err := client.Do(authed(req))
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	resp.Body.Close()
}

func TestSSEEvents(t *testing.T) {
	ts, svc, engine := newTestEnv(t)
	ctx := context.Background()
	project := testenv.NewProject(t, svc)

	release := make(chan struct{})
	require.NoError(t, engine.Register(&testenv.Exec{Name: "blocker", Fn: func(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}}))

	created, err := svc.CreateTask(ctx, service.CreateTaskRequest{
		ProjectID: project.ID, Capability: "blocker",
		Params: map[string]any{"names": []string{"www.scanme.sh"}},
	})
	require.NoError(t, err)

	events := make(chan string, 32)
	streamCtx, streamCancel := context.WithCancel(context.Background())
	go func() {
		req, _ := http.NewRequestWithContext(streamCtx, "GET", ts.URL+"/api/v1/tasks/"+created.ID+"/events", nil)
		resp, err := ts.Client().Do(authed(req))
		if err != nil {
			return
		}
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				select {
				case events <- strings.TrimPrefix(line, "event: "):
				default:
				}
			}
		}
	}()
	defer streamCancel()

	time.Sleep(300 * time.Millisecond)
	close(release)

	deadline := time.After(5 * time.Second)
	got := map[string]bool{}
	for {
		select {
		case evType := <-events:
			got[evType] = true
			if got["task_status"] && got["job_status"] {
				streamCancel()
				return
			}
		case <-deadline:
			streamCancel()
			t.Fatalf("expected task_status+job_status events, got %v", got)
		}
	}
}

func TestOOBNotConfigured503(t *testing.T) {
	ts, _, _ := newTestEnv(t)
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/oob/sessions", nil)
	resp, err := ts.Client().Do(authed(req))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
}
