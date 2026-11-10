package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

// seedProject creates a project and returns its id.
func seedProject(t *testing.T, s *mem.Store) string {
	t.Helper()
	p := &asset.Project{ID: "proj_test", Name: "intel-test", ScopeDomains: []string{"example.com"}, CreatedAt: time.Now()}
	require.NoError(t, s.CreateProject(context.Background(), p))
	return p.ID
}

func TestIntelTargetCard(t *testing.T) {
	ctx := context.Background()
	s := mem.New()
	pid := seedProject(t, s)

	// webapp with auth signal + headers (stage-1 intel).
	origin := "https://app.example.com"
	require.NoError(t, s.UpsertAsset(ctx, &asset.Asset{
		ID: asset.ID(pid, asset.TypeWebApp, origin), ProjectID: pid, Type: asset.TypeWebApp, Value: origin,
		Attrs: map[string]any{"headers": map[string]string{"Server": "nginx", "Www-Authenticate": "Basic"}, "auth_required": true},
	}))
	// endpoints under the origin, one auth-gated.
	for _, e := range []*model.Endpoint{
		{ID: "e1", ProjectID: pid, Method: "GET", URL: origin + "/", StatusCode: 200},
		{ID: "e2", ProjectID: pid, Method: "GET", URL: origin + "/admin", StatusCode: 401, AuthRequired: true},
		{ID: "e3", ProjectID: pid, Method: "GET", URL: "https://other.example.com/x", StatusCode: 200},
	} {
		require.NoError(t, s.UpsertEndpoint(ctx, e))
	}
	// a high-severity finding on the origin.
	require.NoError(t, s.UpsertAsset(ctx, &asset.Asset{
		ID:        asset.ID(pid, asset.TypeVulnerability, "CVE-2024-0001@https://app.example.com/admin"),
		ProjectID: pid, Type: asset.TypeVulnerability, Value: "CVE-2024-0001@https://app.example.com/admin",
		Attrs: map[string]any{"name": "Test RCE", "severity": "high", "tags": []any{"cve", "rce"}, "curl": "curl -k https://app.example.com/admin"},
	}))
	// a secret mined from the origin.
	require.NoError(t, s.UpsertAsset(ctx, &asset.Asset{
		ID: asset.ID(pid, asset.TypeSecret, "AKIAEXAMPLE"), ProjectID: pid, Type: asset.TypeSecret, Value: "AKIAEXAMPLE",
		Attrs: map[string]any{"kind": "aws", "from": origin + "/app.js"},
	}))

	svc := NewIntelService(NewQueryService(s, s))
	card, err := svc.TargetCard(ctx, pid, "app.example.com", 100)
	require.NoError(t, err)
	require.Equal(t, "https://app.example.com", card.Target)
	require.NotNil(t, card.WebApp)
	require.True(t, card.AuthRequired, "webapp auth_required bubbles up")
	require.Len(t, card.Endpoints, 2, "other origin's endpoint excluded")
	require.Len(t, card.Findings, 1)
	require.Equal(t, "high", card.Findings[0].Severity)
	require.NotEmpty(t, card.Findings[0].NextAction, "findings carry a next action")
	require.Len(t, card.Secrets, 1)
	require.Greater(t, card.ValueScore, 30, "high finding + secret scores high")
	require.NotEmpty(t, card.NextActions)
}

func TestIntelListFindings(t *testing.T) {
	ctx := context.Background()
	s := mem.New()
	pid := seedProject(t, s)

	for _, v := range []struct {
		val, sev string
		tags     []string
	}{
		{"tpl-xss@https://a.example.com", "medium", []string{"xss"}},
		{"tpl-rce@https://a.example.com", "critical", []string{"rce"}},
		{"tpl-unauth@https://b.example.com", "high", []string{"unauth"}},
	} {
		tags := make([]any, len(v.tags))
		for i, tg := range v.tags {
			tags[i] = tg
		}
		require.NoError(t, s.UpsertAsset(ctx, &asset.Asset{
			ID: asset.ID(pid, asset.TypeVulnerability, v.val), ProjectID: pid, Type: asset.TypeVulnerability, Value: v.val,
			Attrs: map[string]any{"severity": v.sev, "tags": tags},
		}))
	}

	svc := NewIntelService(NewQueryService(s, s))
	all, err := svc.ListFindings(ctx, FindingsQuery{ProjectID: pid, Limit: 50})
	require.NoError(t, err)
	require.Len(t, all, 3)
	require.Equal(t, "critical", all[0].Severity, "severity-ranked: critical first")
	require.Equal(t, "high", all[1].Severity)

	high, err := svc.ListFindings(ctx, FindingsQuery{ProjectID: pid, Severity: "high", Limit: 50})
	require.NoError(t, err)
	require.Len(t, high, 1)
	require.Equal(t, "tpl-unauth", high[0].TemplateID)
	require.Contains(t, high[0].NextAction, "unauthenticated", "unauth finding carries its curated action")

	byHost, err := svc.ListFindings(ctx, FindingsQuery{ProjectID: pid, Host: "b.example.com", Limit: 50})
	require.NoError(t, err)
	require.Len(t, byHost, 1)
}

func TestIntelListFindingsUsesObservationForRunFilter(t *testing.T) {
	ctx := context.Background()
	s := mem.New()
	pid := seedProject(t, s)
	value := "tpl-observed@https://a.example.com"
	require.NoError(t, s.UpsertAsset(ctx, &asset.Asset{
		ID: asset.ID(pid, asset.TypeVulnerability, value), ProjectID: pid,
		Type: asset.TypeVulnerability, Value: value, SourceScanID: "scan_later_writer",
		Attrs: map[string]any{"severity": "high"},
	}))
	require.NoError(t, s.UpsertAsset(ctx, &asset.Asset{
		ID: asset.ID(pid, asset.TypeVulnerability, "tpl-other@https://a.example.com"), ProjectID: pid,
		Type: asset.TypeVulnerability, Value: "tpl-other@https://a.example.com", SourceScanID: "scan_other",
		Attrs: map[string]any{"severity": "critical"},
	}))
	require.NoError(t, s.RecordObservation(ctx, &model.Observation{
		ID: "obs-run", ScanID: "scan_requested", SubjectType: asset.TypeVulnerability,
		SubjectValue: value, State: "present", ObservedAt: time.Now(),
	}))

	svc := NewIntelService(NewQueryService(s, s))
	findings, err := svc.ListFindings(ctx, FindingsQuery{ProjectID: pid, ScanID: "scan_requested", Limit: 50})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	require.Equal(t, "tpl-observed", findings[0].TemplateID)
}

func TestIntelHighValueTargets(t *testing.T) {
	ctx := context.Background()
	s := mem.New()
	pid := seedProject(t, s)

	// hot target: finding + secret.
	hot := "https://hot.example.com"
	require.NoError(t, s.UpsertAsset(ctx, &asset.Asset{ID: asset.ID(pid, asset.TypeWebApp, hot), ProjectID: pid, Type: asset.TypeWebApp, Value: hot}))
	require.NoError(t, s.UpsertAsset(ctx, &asset.Asset{
		ID: asset.ID(pid, asset.TypeVulnerability, "tpl@https://hot.example.com"), ProjectID: pid,
		Type: asset.TypeVulnerability, Value: "tpl@https://hot.example.com", Attrs: map[string]any{"severity": "high"},
	}))
	// cold target: nothing.
	cold := "https://cold.example.com"
	require.NoError(t, s.UpsertAsset(ctx, &asset.Asset{ID: asset.ID(pid, asset.TypeWebApp, cold), ProjectID: pid, Type: asset.TypeWebApp, Value: cold}))

	svc := NewIntelService(NewQueryService(s, s))
	targets, err := svc.HighValueTargets(ctx, pid, 10)
	require.NoError(t, err)
	require.Len(t, targets, 2)
	require.Equal(t, hot, targets[0].Origin, "hot target ranks first")
	require.Greater(t, targets[0].ValueScore, targets[1].ValueScore)
}

func TestIntelTargetCardBadTarget(t *testing.T) {
	s := mem.New()
	svc := NewIntelService(NewQueryService(s, s))
	_, err := svc.TargetCard(context.Background(), "proj_test", "", 10)
	require.Error(t, err)
}
