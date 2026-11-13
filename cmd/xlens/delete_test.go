package main_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/notify"
)

// blockingExec holds its job until the context dies, keeping the scan
// non-terminal — used to prove the delete guards (409) on the REST surface.
type blockingExec struct{}

func (b *blockingExec) Capability() string { return "resolve" }
func (b *blockingExec) Execute(ctx context.Context, _ *model.Job, _ model.EmitFunc) error {
	<-ctx.Done()
	return ctx.Err()
}

// TestDeleteScanAndProjectSQLite covers 批次 4 project/scan deletion:
//   - scan delete keeps discovered assets (project asset graph) but wipes
//     the scan's own records (404 after, observations gone)
//   - non-terminal scans are rejected with 409 (REST + service guard)
//   - project delete cascades assets/endpoints/scans/schedules and detaches
//     (not deletes) the project's notification channels
func TestDeleteScanAndProjectSQLite(t *testing.T) {
	rt := newRuntime(t, "secret-token", fakeResolveExecs())
	auth := map[string]string{"Authorization": "Bearer secret-token"}

	// Project + completed scan (fake resolve/generate executors).
	code, body := rt.do(t, "POST", "/api/v1/projects", `{"name":"del","scope_domains":["example.com"]}`, auth)
	require.Equal(t, http.StatusCreated, code, string(body))
	var proj asset.Project
	require.NoError(t, json.Unmarshal(body, &proj))

	code, body = rt.do(t, "POST", "/api/v1/scans",
		`{"project_id":`+jsonString(proj.ID)+`,"name":"d","pipeline":"dns","preset":"normal","targets":["it.example.com"]}`, auth)
	require.Equal(t, http.StatusCreated, code, string(body))
	var created struct {
		Scan *model.Scan `json:"scan"`
	}
	require.NoError(t, json.Unmarshal(body, &created))
	scanID := created.Scan.ID

	var scan model.Scan
	require.Eventually(t, func() bool {
		c, b := rt.do(t, "GET", "/api/v1/scans/"+scanID, "", auth)
		return c == http.StatusOK && json.Unmarshal(b, &scan) == nil && scan.Status.Terminal()
	}, 15*time.Second, 100*time.Millisecond)
	require.Equal(t, model.ScanCompleted, scan.Status)

	// The scan produced assets.
	code, body = rt.do(t, "GET", "/api/v1/assets?project_id="+proj.ID, "", auth)
	require.Equal(t, http.StatusOK, code)
	var assets []asset.Asset
	require.NoError(t, json.Unmarshal(body, &assets))
	require.NotEmpty(t, assets)

	// Delete the scan: 204, then 404; observations wiped via cascade.
	code, _ = rt.do(t, "DELETE", "/api/v1/scans/"+scanID, "", auth)
	require.Equal(t, http.StatusNoContent, code)
	code, _ = rt.do(t, "GET", "/api/v1/scans/"+scanID, "", auth)
	require.Equal(t, http.StatusNotFound, code)
	code, _ = rt.do(t, "GET", "/api/v1/scans/"+scanID+"/results", "", auth)
	require.Equal(t, http.StatusNotFound, code)

	// Assets survive scan deletion (project asset graph).
	code, body = rt.do(t, "GET", "/api/v1/assets?project_id="+proj.ID, "", auth)
	require.Equal(t, http.StatusOK, code)
	var kept []asset.Asset
	require.NoError(t, json.Unmarshal(body, &kept))
	require.Len(t, kept, len(assets), "discovered assets stay after scan delete")

	// Dual addressing: the public seq is gone too.
	code, _ = rt.do(t, "GET", "/api/v1/scans/1", "", auth)
	require.Equal(t, http.StatusNotFound, code)

	// A channel bound to the project is detached (not destroyed) on delete.
	// The notification service is wired like main does (storage implements
	// model.NotifyStore); no worker loop needed for this test.
	rt.svc.Notifications = notify.NewNotificationService(rt.store, rt.store, rt.svc.Scans, "", nil)
	code, body = rt.do(t, "POST", "/api/v1/notifications/channels",
		`{"name":"hook","kind":"webhook","config":{"url":"https://example.com/hook"},"events":["scan_completed"],"project_id":`+jsonString(proj.ID)+`}`, auth)
	require.Equal(t, http.StatusCreated, code, string(body))
	var ch struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &ch))

	// Project delete with an ACTIVE scan → 409.
	rt2 := newRuntime(t, "secret-token", map[string]model.Executor{"resolve": &blockingExec{}})
	code, body = rt2.do(t, "POST", "/api/v1/projects", `{"name":"busy","scope_domains":["example.com"]}`, auth)
	require.Equal(t, http.StatusCreated, code, string(body))
	var proj2 asset.Project
	require.NoError(t, json.Unmarshal(body, &proj2))
	code, body = rt2.do(t, "POST", "/api/v1/scans",
		`{"project_id":`+jsonString(proj2.ID)+`,"name":"busy","pipeline":"dns","preset":"normal","targets":["it.example.com"]}`, auth)
	require.Equal(t, http.StatusCreated, code, string(body))
	var created2 struct {
		Scan *model.Scan `json:"scan"`
	}
	require.NoError(t, json.Unmarshal(body, &created2))

	// Non-terminal scan: both scan and project deletes are rejected.
	code, _ = rt2.do(t, "DELETE", "/api/v1/scans/"+created2.Scan.ID, "", auth)
	require.Equal(t, http.StatusConflict, code)
	code, _ = rt2.do(t, "DELETE", "/api/v1/projects/"+proj2.ID, "", auth)
	require.Equal(t, http.StatusConflict, code)

	// Cancel the scan, wait for terminal, then the project delete goes
	// through: 204, project + assets + schedule-free cascade.
	code, _ = rt2.do(t, "POST", "/api/v1/scans/"+created2.Scan.ID+"/cancel", "", auth)
	require.Equal(t, http.StatusAccepted, code)
	var scan2 model.Scan
	deadline := time.Now().Add(15 * time.Second)
	for !scan2.Status.Terminal() {
		if time.Now().After(deadline) {
			// Diagnostic for the (historically flaky) cancel path: dump the
			// full state machine (scan + stages + jobs) so the log shows WHY
			// the cancelling scan never settled.
			dumpCancelState(t, rt2, created2.Scan.ID)
			require.FailNow(t, "cancelling scan never reached terminal state",
				"scan %s status=%s", created2.Scan.ID, scan2.Status)
		}
		time.Sleep(100 * time.Millisecond)
		c, b := rt2.do(t, "GET", "/api/v1/scans/"+created2.Scan.ID, "", auth)
		if c != http.StatusOK {
			continue
		}
		if err := json.Unmarshal(b, &scan2); err != nil {
			continue
		}
	}

	code, _ = rt2.do(t, "DELETE", "/api/v1/projects/"+proj2.ID, "", auth)
	require.Equal(t, http.StatusNoContent, code)
	code, _ = rt2.do(t, "GET", "/api/v1/projects/"+proj2.ID, "", auth)
	require.Equal(t, http.StatusNotFound, code)
	code, body = rt2.do(t, "GET", "/api/v1/assets?project_id="+proj2.ID, "", auth)
	require.Equal(t, http.StatusOK, code)
	var gone []asset.Asset
	require.NoError(t, json.Unmarshal(body, &gone))
	require.Empty(t, gone, "project delete wipes the asset graph")

	// First project: delete too, proving the channel detach.
	code, _ = rt.do(t, "DELETE", "/api/v1/projects/"+proj.ID, "", auth)
	require.Equal(t, http.StatusNoContent, code)
	code, body = rt.do(t, "GET", "/api/v1/notifications/channels", "", auth)
	require.Equal(t, http.StatusOK, code)
	var channels []map[string]any
	require.NoError(t, json.Unmarshal(body, &channels))
	require.Len(t, channels, 1)
	// project_id omitempty: detached channels serialize without the key.
	pid, hasPID := channels[0]["project_id"]
	require.False(t, hasPID && pid != "", "channel detached to global: %v", pid)
	require.Equal(t, ch.ID, channels[0]["id"], "channel credential survives")
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// dumpCancelState prints the cancel state machine's internals (scan, stages,
// jobs) for a stuck non-terminal scan — the diagnostic behind the cancel
// Eventually timeout.
func dumpCancelState(t *testing.T, rt *runtime, scanID string) {
	t.Helper()
	ctx := context.Background()
	sc, err := rt.store.GetScan(ctx, scanID)
	if err != nil {
		t.Logf("dump: get scan %s: %v", scanID, err)
		return
	}
	t.Logf("dump: scan status=%s error=%q", sc.Status, sc.Error)
	stages, err := rt.store.ListStages(ctx, scanID)
	if err != nil {
		t.Logf("dump: list stages: %v", err)
		return
	}
	for _, st := range stages {
		t.Logf("dump: stage %s status=%s", st.Name, st.Status)
		jobs, err := rt.store.ListJobsByStage(ctx, st.ID)
		if err != nil {
			t.Logf("dump:   list jobs: %v", err)
			continue
		}
		for _, j := range jobs {
			t.Logf("dump:   job %s status=%s attempt=%d/%d owner=%q err=%q",
				j.ID, j.Status, j.Attempt, j.MaxAttempts, j.LeaseOwner, j.Error)
		}
	}
}
