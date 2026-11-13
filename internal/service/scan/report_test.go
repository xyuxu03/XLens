package scan_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestReportMarkdownAndDefaults(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	scans := servicetest.NewScanSvc(st)
	id := servicetest.SeedReportFixtures(t, st)

	// Default (empty) format = markdown.
	rep, err := scans.Report(ctx, id, "")
	require.NoError(t, err)
	require.Equal(t, scan.ReportFormatMD, rep.Format)
	require.True(t, strings.HasSuffix(rep.Filename, ".md"), rep.Filename)
	require.Contains(t, rep.MIME, "text/markdown")

	md := string(rep.Body)
	require.Contains(t, md, "# XLens 扫描报告：subdomain（#1）")
	require.Contains(t, md, "www.example.com", "scan-attributed asset in detail section")
	require.Contains(t, md, "93.184.216.34", "new asset listed in the diff section")
	require.Contains(t, md, "## 资产统计")
	require.Contains(t, md, "## 本次新增资产")
	require.Contains(t, md, "## 阶段")

	// Alias + case-insensitivity.
	rep2, err := scans.Report(ctx, id, "Markdown")
	require.NoError(t, err)
	require.Equal(t, scan.ReportFormatMD, rep2.Format)

	// Dual addressing: public seq works too.
	rep3, err := scans.Report(ctx, "1", "md")
	require.NoError(t, err)
	require.Contains(t, string(rep3.Body), "www.example.com")
}

func TestReportJSON(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	scans := servicetest.NewScanSvc(st)
	id := servicetest.SeedReportFixtures(t, st)

	rep, err := scans.Report(ctx, id, "json")
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(rep.Filename, ".json"), rep.Filename)
	require.Contains(t, rep.MIME, "application/json")

	var parsed scan.ScanReport
	require.NoError(t, json.Unmarshal(rep.Body, &parsed))
	require.Equal(t, "subdomain", parsed.Scan.Pipeline)
	require.Equal(t, id, parsed.Scan.ID)
	require.NotEmpty(t, parsed.NewAssets.Assets, "diff section populated")
	require.Len(t, parsed.Assets, 2, "both assets observed by this scan are in results")
	require.Equal(t, map[string]int{"subdomain": 1, "ip": 1}, parsed.AssetCounts)
}

func TestReportHTML(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	scans := servicetest.NewScanSvc(st)
	id := servicetest.SeedReportFixtures(t, st)

	rep, err := scans.Report(ctx, id, "html")
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(rep.Filename, ".html"), rep.Filename)
	html := string(rep.Body)
	require.Contains(t, html, "<!DOCTYPE html>")
	require.Contains(t, html, "www.example.com")
	require.Contains(t, html, "93.184.216.34")
	require.Contains(t, html, "本次新增资产")
	// User data is escaped at the template boundary.
	require.NotContains(t, html, "<script>")

	// A hostile asset value must not break out of the document.
	now := time.Now()
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{
		ID: "a-xss", ProjectID: "proj_p", Type: asset.TypeDomain, Value: "<script>alert(1)</script>",
		SourceScanID: id, FirstSeen: now, LastSeen: now,
	}))
	rep2, err := scans.Report(ctx, id, "html")
	require.NoError(t, err)
	require.NotContains(t, string(rep2.Body), "<script>alert(1)</script>", "asset value must be escaped")
}

func TestReportValidation(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	scans := servicetest.NewScanSvc(st)
	id := servicetest.SeedReportFixtures(t, st)

	_, err := scans.Report(ctx, id, "pdf")
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown report format")

	_, err = scans.Report(ctx, "scan_does_not_exist", "md")
	require.Error(t, err)

	_, err = scans.Report(ctx, "9999", "md")
	require.Error(t, err)
}

// TestReportSecretMasking guards the viewer-role export: WithSecretMasking
// hides secret values and raw contexts in every format, while the default
// (agent/admin) export keeps cleartext.
func TestReportSecretMasking(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	scans := servicetest.NewScanSvc(st)
	id := servicetest.SeedReportFixtures(t, st)

	now := time.Now()
	const secret = "AKID1234567890wxyzab"
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{
		ID: "a-sec", ProjectID: "proj_p", Type: asset.TypeSecret, Value: secret,
		Attrs:     map[string]any{"kind": "aws_access_key", "context": "key=" + secret + ";"},
		Source:    "js",
		FirstSeen: now, LastSeen: now,
	}))
	require.NoError(t, st.RecordObservation(ctx, &model.Observation{
		ID: "o-sec", ScanID: id, Capability: "js_secret",
		SubjectType: asset.TypeSecret, SubjectValue: secret, State: "new", ObservedAt: now,
	}))

	// Default (admin/agent) report: cleartext secret present.
	plain, err := scans.Report(ctx, id, "json")
	require.NoError(t, err)
	require.Contains(t, string(plain.Body), secret)

	// Viewer report: masked value, no raw context, secret never in cleartext.
	viewer, err := scans.Report(ctx, id, "json", scan.WithSecretMasking())
	require.NoError(t, err)
	require.NotContains(t, string(viewer.Body), secret)
	require.NotContains(t, string(viewer.Body), "key="+secret)
	require.Contains(t, string(viewer.Body), "AKID…‹masked›…ab", "masked display form present")

	var rep scan.ScanReport
	require.NoError(t, json.Unmarshal(viewer.Body, &rep))
	for _, a := range rep.Assets {
		if a.Type == asset.TypeSecret {
			require.Equal(t, "AKID…‹masked›…ab", a.Value)
			require.NotContains(t, a.Attrs, "context")
		}
	}
	for _, o := range rep.Observations {
		if o.SubjectType == asset.TypeSecret {
			require.Equal(t, "AKID…‹masked›…ab", o.SubjectValue)
		}
	}

	// Markdown carries the same masked view.
	md, err := scans.Report(ctx, id, "md", scan.WithSecretMasking())
	require.NoError(t, err)
	require.NotContains(t, string(md.Body), secret)
	require.Contains(t, string(md.Body), "AKID…‹masked›…ab")
}
