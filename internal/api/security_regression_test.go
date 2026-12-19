package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/notify"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/platform"
	projectsvc "github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/service/rules"
	scansvc "github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestViewerCredentialSentinelsNeverLeaveReadAPIs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := t.Context()
	st := storagetest.Open(t)
	sentinels := []string{
		"PROJECT-HEADER-SENTINEL", "PROJECT-COOKIE-SENTINEL", "STAGE-AUTH-SENTINEL",
		"POLICY-SECRET-SENTINEL", "PROXY-USER-SENTINEL", "PROXY-PASS-SENTINEL",
		"PROXY-QUERY-SENTINEL", "NOTIFY-SECRET-SENTINEL", "NOTIFY-PATH-SENTINEL", "NOTIFY-QUERY-SENTINEL",
	}
	project := &asset.Project{
		ID: "proj_sensitive", Name: "sensitive", CreatedAt: time.Now(),
		Config: map[string]any{"auth": map[string]any{
			"headers": map[string]any{"Authorization": sentinels[0]}, "cookies": sentinels[1],
		}},
	}
	require.NoError(t, st.CreateProject(ctx, project))

	policyRaw := json.RawMessage(`{"name":"snapshot","proxy_url":"http://` + sentinels[4] + `:` + sentinels[5] + `@proxy.example:8080/?token=` + sentinels[6] + `","auth":{"headers":{"X-Auth":"` + sentinels[2] + `"},"cookies":"` + sentinels[1] + `"},"capability":{"http":{"headers":{"X-Policy":"` + sentinels[3] + `"}}}}`)
	now := time.Now()
	require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{ID: "ts_sensitive", ProjectID: project.ID, CreatedAt: now}, nil))
	require.NoError(t, st.CreateScan(ctx, &model.Scan{
		ID: "scan_sensitive", ProjectID: project.ID, TargetSetID: "ts_sensitive", Pipeline: "dns",
		Status: model.ScanCompleted, Policy: policyRaw, CreatedAt: now,
	}))
	require.NoError(t, st.CreateStage(ctx, &model.Stage{
		ID: "stage_sensitive", ScanID: "scan_sensitive", Name: "resolve", Capability: "resolve",
		Status: model.StageDone, Policy: policyRaw, CreatedAt: now,
	}))

	policies := rules.NewPolicyService(st, st)
	policy, err := policies.Create(ctx, project.ID, rules.PolicyRequest{Name: "sensitive", Spec: policyRaw})
	require.NoError(t, err)
	proxies := platform.NewProxyService(st, st, st, servicetest.QuietLog())
	proxy, err := proxies.Create(ctx, platform.CreateProxyRequest{
		Name: "sensitive", URL: "http://" + sentinels[4] + ":" + sentinels[5] + "@proxy.example:8080/path?token=" + sentinels[6],
	})
	require.NoError(t, err)
	_, err = proxies.SetDefault(ctx, proxy.ID)
	require.NoError(t, err)
	notifications := notify.NewNotificationService(st, st, nil, "", servicetest.QuietLog())
	_, err = notifications.Create(ctx, notify.NotificationChannelRequest{
		Name: "sensitive", Kind: "webhook", Events: []string{"scan_completed"},
		Config: map[string]any{
			"url": "https://notify.example/" + sentinels[8] + "?token=" + sentinels[9], "secret": sentinels[7],
		},
	})
	require.NoError(t, err)

	scans := servicetest.NewScanSvc(st)
	services := &service.Services{
		Projects: projectsvc.NewProjectService(st), Scans: scans, Policies: policies,
		Proxies: proxies, Notifications: notifications,
	}
	tokens, err := auth.NewTokenManager([]byte("0123456789abcdef0123456789abcdef"), time.Hour, time.Hour)
	require.NoError(t, err)
	accounts := auth.NewService(st, tokens, servicetest.QuietLog())
	_, err = accounts.CreateUser(ctx, "viewer", "password123", user.RoleViewer)
	require.NoError(t, err)
	session, err := accounts.Login(ctx, "viewer", "password123")
	require.NoError(t, err)
	engine := gin.New()
	New(services, accounts).Mount(engine)

	paths := []string{
		"/api/v1/projects", "/api/v1/projects/scan-counts", "/api/v1/projects/" + project.ID,
		"/api/v1/scans", "/api/v1/scans/status-counts", "/api/v1/scans/scan_sensitive", "/api/v1/scans/scan_sensitive/report?format=json",
		"/api/v1/policies/custom?project_id=" + project.ID,
		"/api/v1/policies/custom/" + policy.ID + "?project_id=" + project.ID,
		"/api/v1/proxies", "/api/v1/proxies/" + proxy.ID, "/api/v1/settings/proxy-default",
		"/api/v1/notifications/channels", "/api/v1/notifications/channels/1",
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer "+session.Token)
			engine.ServeHTTP(recorder, req)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			for _, sentinel := range sentinels {
				require.NotContains(t, recorder.Body.String(), sentinel, "credential leaked by %s", path)
			}
		})
	}
	stored, err := st.GetScan(ctx, "scan_sensitive")
	require.NoError(t, err)
	require.Contains(t, string(stored.Policy), sentinels[2], "viewer DTO redaction must not alter the execution snapshot")
}

func TestCreateBatchConfirmationReturnsAcceptedWithoutPersistence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(t.Context(), &asset.Project{ID: "proj_batch", Name: "batch", CreatedAt: time.Now()}))
	logger := servicetest.QuietLog()
	scans := scansvc.NewScanService(st, st, st, planner.New(mapcidr.New()),
		scheduler.New(st, queue.New(st), scheduler.Config{}, logger), nil, logger)
	router := &Router{svc: &service.Services{
		Projects: projectsvc.NewProjectService(st), Scans: scans,
		Batches: orchestration.NewBatchService(st, scans),
	}}
	body := []byte(`{"project_id":"proj_batch","targets":["10.0.0.0/11"],"strategy":"network","preset":"normal"}`)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batches", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	router.createBatch(ctx)

	require.Equal(t, http.StatusAccepted, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), `"requires_confirmation":true`)
	batches, err := st.ListBatches(t.Context(), "proj_batch", 10, 0)
	require.NoError(t, err)
	require.Empty(t, batches, "confirmation preview must not create a batch")
}

func TestListRejectsInvalidQueries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := storagetest.Open(t)
	router := &Router{svc: &service.Services{
		Projects: projectsvc.NewProjectService(st), Scans: servicetest.NewScanSvc(st),
	}}
	for _, target := range []string{"/?limit=0", "/?limit=-1", "/?limit=1001", "/?offset=-1", "/?status=bogus"} {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, target, nil)
		router.listScans(ctx)
		require.Equal(t, http.StatusBadRequest, recorder.Code, target)
	}
}

func TestNeutralizeCSVFormula(t *testing.T) {
	for _, input := range []string{"=1+1", "+SUM(A1:A2)", "-2+3", "@cmd", "\ufeff=HYPERLINK(\"https://evil\")", "\r\n\t=1+1"} {
		require.True(t, strings.HasPrefix(neutralizeCSVFormula(input), "'"), input)
	}
	for _, input := range []string{"", "plain", "safe=value", "'=already-text"} {
		require.Equal(t, input, neutralizeCSVFormula(input))
	}
}
