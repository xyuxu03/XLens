package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"sort"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// ---------------------------------------------------------------------------
// M11d 报告导出：把一次扫描的全部产出（元数据/阶段/新增资产/资产/观测）
// 聚合成单一报告，渲染为 JSON / Markdown / HTML 三种格式。
// ---------------------------------------------------------------------------

// Report formats.
const (
	ReportFormatJSON = "json"
	ReportFormatMD   = "md"
	ReportFormatHTML = "html"
)

// reportLimits caps the payload sizes so a huge scan renders a bounded
// (but still complete-counted) report; matches the REST results caps.
const reportAssetLimit = 1000

// ScanReport is the structured report of one scan (the JSON format body).
type ScanReport struct {
	GeneratedAt  time.Time            `json:"generated_at"`
	Scan         *ScanDetail          `json:"scan"`
	NewAssets    *ScanDiff            `json:"new_assets"`
	Assets       []*asset.Asset       `json:"assets"`
	Observations []*model.Observation `json:"observations"`
	AssetCounts  map[string]int       `json:"asset_counts"`
}

// ReportOutput is a rendered report ready for download.
type ReportOutput struct {
	Format   string `json:"format"`
	Filename string `json:"filename"`
	MIME     string `json:"mime"`
	Body     []byte `json:"-"`
}

// reportOpts carries per-call rendering options.
type reportOpts struct {
	maskSecrets bool
}

// ReportOption customizes report rendering.
type ReportOption func(*reportOpts)

// WithSecretMasking masks secret asset values (and raw match contexts) in
// the rendered report — used for viewer-role exports.
func WithSecretMasking() ReportOption {
	return func(o *reportOpts) { o.maskSecrets = true }
}

// NormalizeReportFormat resolves the user-facing format token (alias
// "markdown" → "md"); empty defaults to markdown.
func NormalizeReportFormat(in string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(in)) {
	case "", ReportFormatMD, "markdown":
		return ReportFormatMD, nil
	case ReportFormatJSON:
		return ReportFormatJSON, nil
	case ReportFormatHTML:
		return ReportFormatHTML, nil
	default:
		return "", contract.Invalid(fmt.Sprintf("unknown report format %q (supported: md, json, html)", in))
	}
}

// Report builds and renders the export report of one scan (full id or public
// seq). All sections reuse the existing query surfaces (Get/Diff/Results);
// no new storage paths.
func (s *ScanService) Report(ctx context.Context, ref, format string, opts ...ReportOption) (*ReportOutput, error) {
	var ro reportOpts
	for _, o := range opts {
		if o != nil {
			o(&ro)
		}
	}
	format, err := NormalizeReportFormat(format)
	if err != nil {
		return nil, err
	}
	detail, err := s.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	// Diff/Results both re-resolve the ref; use the resolved id from detail.
	diff, err := s.Diff(ctx, detail.ID)
	if err != nil {
		return nil, err
	}
	results, err := s.Results(ctx, detail.ID, "", reportAssetLimit, 0, false)
	if err != nil {
		return nil, err
	}

	counts := map[string]int{}
	for _, a := range results.Assets {
		counts[string(a.Type)]++
	}
	rep := &ScanReport{
		GeneratedAt:  s.now(),
		Scan:         detail,
		NewAssets:    diff,
		Assets:       results.Assets,
		Observations: results.Observations,
		AssetCounts:  counts,
	}
	// Viewer-scoped masking happens before rendering so all three formats
	// (json/md/html) carry the same masked view.
	if ro.maskSecrets {
		rep.Assets = asset.MaskedAssets(rep.Assets)
		if rep.NewAssets != nil {
			nd := *rep.NewAssets
			nd.Assets = asset.MaskedAssets(nd.Assets)
			rep.NewAssets = &nd
		}
		rep.Observations = model.MaskedObservations(rep.Observations)
	}

	var body []byte
	var mime, ext string
	switch format {
	case ReportFormatJSON:
		body, err = json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return nil, err
		}
		mime, ext = "application/json; charset=utf-8", "json"
	case ReportFormatMD:
		body, err = renderReportMarkdown(rep)
		if err != nil {
			return nil, err
		}
		mime, ext = "text/markdown; charset=utf-8", "md"
	case ReportFormatHTML:
		body, err = renderReportHTML(rep)
		if err != nil {
			return nil, err
		}
		mime, ext = "text/html; charset=utf-8", "html"
	}
	return &ReportOutput{
		Format:   format,
		Filename: fmt.Sprintf("xlens-scan%d-report.%s", detail.Seq, ext),
		MIME:     mime,
		Body:     body,
	}, nil
}

// ---------------------------------------------------------------------------
// Markdown rendering
// ---------------------------------------------------------------------------

// mdTable renders one row of a markdown table (escaping pipes).
func mdRow(cells ...string) string {
	for i, c := range cells {
		cells[i] = strings.ReplaceAll(c, "|", "\\|")
	}
	return "| " + strings.Join(cells, " | ") + " |"
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func fmtTimePtr(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return fmtTime(*t)
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func renderReportMarkdown(rep *ScanReport) ([]byte, error) {
	sc := rep.Scan
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	w("# XLens 扫描报告：%s（#%d）\n\n", sc.Pipeline, sc.Seq)
	w("- **状态**：%s\n", sc.Status)
	w("- **扫描 ID**：%s\n", sc.ID)
	w("- **项目**：%s\n", sc.ProjectID)
	w("- **创建时间**：%s\n", fmtTime(sc.CreatedAt))
	w("- **开始 / 结束**：%s / %s\n", fmtTimePtr(sc.StartedAt), fmtTimePtr(sc.FinishedAt))
	w("- **发现（findings）**：%d　进度：%d/%d　失败：%d\n", sc.Progress.Findings, sc.Progress.Settled(), sc.Progress.TotalJobs, sc.Progress.Failed)
	if sc.Error != "" {
		w("- **错误**：%s\n", sc.Error)
	}
	w("\n")

	if len(sc.Stages) > 0 {
		w("## 阶段\n\n")
		w("| 阶段 | 能力 | 状态 | 轮次 | 任务 | 失败 | findings |\n|---|---|---|---|---|---|---|\n")
		for _, st := range sc.Stages {
			w("%s\n", mdRow(st.Name, st.Capability, string(st.Status),
				fmt.Sprint(st.Round), fmt.Sprintf("%d/%d", st.DoneJobs, st.TotalJobs),
				fmt.Sprint(st.FailedJobs), fmt.Sprint(st.Findings)))
		}
		w("\n")
	}

	if len(rep.AssetCounts) > 0 {
		w("## 资产统计\n\n")
		w("| 类型 | 数量 |\n|---|---|\n")
		total := 0
		for _, t := range sortedKeys(rep.AssetCounts) {
			w("%s\n", mdRow(t, fmt.Sprint(rep.AssetCounts[t])))
			total += rep.AssetCounts[t]
		}
		w("%s\n", mdRow("**合计**", fmt.Sprintf("**%d**", total)))
		w("\n")
	}

	if rep.NewAssets != nil && rep.NewAssets.Total > 0 {
		w("## 本次新增资产（%d 项）\n\n", rep.NewAssets.Total)
		for _, a := range rep.NewAssets.Assets {
			w("- %s %s\n", a.Type, a.Value)
		}
		w("\n")
	}

	if len(rep.Assets) > 0 {
		w("## 资产明细（前 %d 项）\n\n", len(rep.Assets))
		w("| 类型 | 值 | 首次发现 |\n|---|---|---|\n")
		for _, a := range rep.Assets {
			w("%s\n", mdRow(string(a.Type), a.Value, fmtTime(a.FirstSeen)))
		}
		w("\n")
	}

	if len(rep.Observations) > 0 {
		w("## 观测时间线（前 %d 条）\n\n", len(rep.Observations))
		w("| 时间 | 能力 | 主体 | 状态 |\n|---|---|---|---|\n")
		for _, o := range rep.Observations {
			w("%s\n", mdRow(fmtTime(o.ObservedAt), o.Capability,
				string(o.SubjectType)+" "+o.SubjectValue, o.State))
		}
		w("\n")
	}

	w("---\n\n*报告生成时间：%s（XLens）*\n", fmtTime(rep.GeneratedAt))
	return []byte(b.String()), nil
}

// ---------------------------------------------------------------------------
// HTML rendering (self-contained, print-friendly)
// ---------------------------------------------------------------------------

var reportHTMLTemplate = template.Must(template.New("report").Parse(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>XLens 扫描报告 {{.Scan.Pipeline}} #{{.Scan.Seq}}</title>
<style>
  :root { color-scheme: light; }
  * { box-sizing: border-box; }
  body { font: 14px/1.65 -apple-system, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
         color: #1f2328; margin: 0; padding: 40px 24px; background: #fff; }
  .wrap { max-width: 980px; margin: 0 auto; }
  h1 { font-size: 24px; border-bottom: 2px solid #d0d7de; padding-bottom: 8px; }
  h2 { font-size: 18px; margin-top: 32px; border-bottom: 1px solid #d8dee4; padding-bottom: 4px; }
  table { border-collapse: collapse; width: 100%; margin: 12px 0; font-size: 13px; }
  th, td { border: 1px solid #d8dee4; padding: 6px 10px; text-align: left; vertical-align: top; }
  th { background: #f6f8fa; }
  code { background: #f6f8fa; padding: 1px 5px; border-radius: 4px; font-size: 12px; }
  ul { padding-left: 20px; }
  .meta { color: #57606a; font-size: 13px; }
  footer { margin-top: 40px; color: #8b949e; font-size: 12px; border-top: 1px solid #d8dee4; padding-top: 8px; }
  @media print { body { padding: 0; } }
</style>
</head>
<body><div class="wrap">
<h1>XLens 扫描报告：{{.Scan.Pipeline}}（#{{.Scan.Seq}}）</h1>
<p class="meta">
  状态 <strong>{{.Scan.Status}}</strong> ·
  扫描 ID <code>{{.Scan.ID}}</code> ·
  项目 <code>{{.Scan.ProjectID}}</code><br>
  创建 {{.Created}} · 开始 {{.Started}} · 结束 {{.Finished}}<br>
  findings <strong>{{.Scan.Progress.Findings}}</strong> ·
  进度 {{.Scan.Progress.Settled}}/{{.Scan.Progress.TotalJobs}} ·
  失败 {{.Scan.Progress.Failed}}
</p>
{{if .Scan.Error}}<p><strong>错误：</strong>{{.Scan.Error}}</p>{{end}}

{{if .Stages}}
<h2>阶段</h2>
<table><tr><th>阶段</th><th>能力</th><th>状态</th><th>轮次</th><th>任务</th><th>失败</th><th>findings</th></tr>
{{range .Stages}}<tr><td>{{.Name}}</td><td>{{.Capability}}</td><td>{{.Status}}</td><td>{{.Round}}</td><td>{{.DoneJobs}}/{{.TotalJobs}}</td><td>{{.FailedJobs}}</td><td>{{.Findings}}</td></tr>
{{end}}</table>
{{end}}

{{if .Counts}}
<h2>资产统计</h2>
<table><tr><th>类型</th><th>数量</th></tr>
{{range .CountKeys}}<tr><td>{{.}}</td><td>{{index $.Counts .}}</td></tr>{{end}}
<tr><th>合计</th><th>{{.AssetTotal}}</th></tr></table>
{{end}}

{{if .NewAssets}}
<h2>本次新增资产（{{.NewAssets.Total}} 项）</h2>
<ul>
{{range .NewAssets.Assets}}<li>{{.Type}} {{.Value}}</li>
{{end}}</ul>
{{end}}

{{if .Assets}}
<h2>资产明细（前 {{.AssetLen}} 项）</h2>
<table><tr><th>类型</th><th>值</th><th>首次发现</th></tr>
{{range .Assets}}<tr><td>{{.Type}}</td><td>{{.Value}}</td><td>{{.FirstSeen.Local.Format "2006-01-02 15:04:05"}}</td></tr>
{{end}}</table>
{{end}}

{{if .Observations}}
<h2>观测时间线（前 {{.ObsLen}} 条）</h2>
<table><tr><th>时间</th><th>能力</th><th>主体</th><th>状态</th></tr>
{{range .Observations}}<tr><td>{{.ObservedAt.Local.Format "2006-01-02 15:04:05"}}</td><td>{{.Capability}}</td><td>{{.SubjectType}} {{.SubjectValue}}</td><td>{{.State}}</td></tr>
{{end}}</table>
{{end}}

<footer>报告生成时间：{{.GeneratedAt}} · XLens</footer>
</div></body></html>
`))

// reportHTMLModel escapes user data at the template boundary (html/template
// does this automatically); this model only pre-computes display strings.
type reportHTMLModel struct {
	Scan         *ScanDetail
	Stages       []*model.Stage
	NewAssets    *ScanDiff
	Assets       []*asset.Asset
	Observations []*model.Observation
	Counts       map[string]int
	CountKeys    []string
	AssetTotal   int
	AssetLen     int
	ObsLen       int
	Created      string
	Started      string
	Finished     string
	GeneratedAt  string
}

func renderReportHTML(rep *ScanReport) ([]byte, error) {
	m := reportHTMLModel{
		Scan:         rep.Scan,
		Stages:       rep.Scan.Stages,
		NewAssets:    rep.NewAssets,
		Assets:       rep.Assets,
		Observations: rep.Observations,
		Counts:       rep.AssetCounts,
		CountKeys:    sortedKeys(rep.AssetCounts),
		AssetLen:     len(rep.Assets),
		ObsLen:       len(rep.Observations),
		Created:      fmtTime(rep.Scan.CreatedAt),
		Started:      fmtTimePtr(rep.Scan.StartedAt),
		Finished:     fmtTimePtr(rep.Scan.FinishedAt),
		GeneratedAt:  fmtTime(rep.GeneratedAt),
	}
	for _, n := range rep.AssetCounts {
		m.AssetTotal += n
	}
	var b strings.Builder
	if err := reportHTMLTemplate.Execute(&b, m); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}
