package mcp

import (
	"context"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service"
)

const defaultWaitSec = 15

type ServerDeps struct {
	Service *service.Service
	Version string
}

func NewMCPServer(deps ServerDeps) (*mcpsdk.Server, error) {
	s := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "xlens", Version: deps.Version}, nil)
	svc := deps.Service
	available := map[string]bool{}
	for _, c := range svc.Capabilities() {
		available[c] = true
	}

	if available["subfinder"] {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "discover_domain",
			Description: "被动发现根域名的子域（passive_recon 反哺链路，长任务）",
		}, discoverDomain(svc))
	}
	if available["dnsx"] {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "resolve_dns",
			Description: "DNS 解析域名列表（A/AAAA/PTR/CDN）",
		}, resolveDNS(svc))
	}
	if available["alterx"] {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "generate_subdomains",
			Description: "基于样本子域生成排列候选并 DNS 验证（alterx）",
		}, generateSubdomains(svc))
	}
	if available["httpx"] {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "probe_http",
			Description: "HTTP 探测目标（存活/标题/技术指纹/CDN）",
		}, probeHTTP(svc))
	}
	if available["tlsx"] {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "inspect_tls",
			Description: "TLS 证书检查（CN/SAN/有效期/JARM）",
		}, inspectTLS(svc))
	}

	if available["naabu"] {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "scan_ports",
			Description: "端口扫描（naabu connect 模式，目标可为 IP/CIDR/主机）",
		}, scanPorts(svc))
	}
	if available["asn"] {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "discover_asn",
			Description: "IP→ASN 归属查询（Cymru DNS WHOIS，含组织/国家/前缀）",
		}, discoverASN(svc))
	}

	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "query_assets",
		Description: "查询项目资产（types/q/tag/task_id 过滤）",
	}, queryAssets(svc))
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_asset",
		Description: "获取单个资产详情（可选关系图）",
	}, getAsset(svc))
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_task",
		Description: "获取任务状态与进度（可选结果集）",
	}, getTask(svc))
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "cancel_task",
		Description: "取消任务（已发现资产保留）",
	}, cancelTask(svc))
	if available["nuclei"] {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "run_vulnerability_scan",
			Description: "漏洞扫描（nuclei 模板，需先由 tmpl-sync 同步模板目录）",
		}, runVulnScan(svc))
	}
	if available["katana"] {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "crawl_web",
			Description: "Web 爬取（katana standard 引擎，纯 Go 无浏览器）",
		}, crawlWeb(svc))
	}

	if svc.OOBEnabled() {
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "oob_new_session",
			Description: "创建 OOB 盲检测会话（interactsh，返回用于 payload 的回调域名）",
		}, oobNewSession(svc))
		mcpsdk.AddTool(s, &mcpsdk.Tool{
			Name:        "oob_get_interactions",
			Description: "读取 OOB 会话已收到的交互（HTTP/DNS/SMTP 回连）",
		}, oobGetInteractions(svc))
	}

	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_capabilities",
		Description: "列出可用能力与配方",
	}, listCapabilities(svc))
	return s, nil
}

type AssetOut struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Value  string         `json:"value"`
	Source string         `json:"source"`
	Attrs  map[string]any `json:"attrs,omitempty"`
}

type TaskOut struct {
	TaskID     string     `json:"task_id"`
	Status     string     `json:"status"`
	Kind       string     `json:"kind"`
	PartialOK  bool       `json:"partial_ok"`
	TotalJobs  int        `json:"total_jobs"`
	DoneJobs   int        `json:"done_jobs"`
	FailedJobs int        `json:"failed_jobs"`
	Findings   int        `json:"findings"`
	Error      string     `json:"error,omitempty"`
	Finished   bool       `json:"finished"`
	Results    []AssetOut `json:"results,omitempty"`
}

func runTask(ctx context.Context, svc *service.Service, req service.CreateTaskRequest) (TaskOut, error) {
	if req.WaitSec <= 0 {
		req.WaitSec = defaultWaitSec
	}
	t, err := svc.CreateTask(ctx, req)
	if err != nil {
		return TaskOut{}, err
	}
	out := TaskOut{
		TaskID: t.ID, Status: string(t.Status), Kind: t.Kind, PartialOK: t.PartialOK,
		TotalJobs: t.Progress.TotalJobs, DoneJobs: t.Progress.DoneJobs,
		FailedJobs: t.Progress.FailedJobs, Findings: t.Progress.Findings,
		Error: t.Error, Finished: t.Status.Terminal(),
	}
	if t.Status.Terminal() {
		if assets, err := svc.TaskResults(ctx, t.ID); err == nil {
			out.Results = assetsToOut(assets, 50)
		}
	}
	return out, nil
}

func assetsToOut(assets []*asset.Asset, limit int) []AssetOut {
	out := make([]AssetOut, 0, len(assets))
	for i, a := range assets {
		if i >= limit {
			break
		}
		out = append(out, AssetOut{ID: a.ID, Type: string(a.Type), Value: a.Value, Source: a.Source, Attrs: a.Attrs})
	}
	return out
}

func normalizeWait(v int) int {
	if v <= 0 {
		return defaultWaitSec
	}
	if v > 600 {
		return 600
	}
	return v
}

type discoverDomainIn struct {
	ProjectID string `json:"project_id" jsonschema:"project id"`
	Domain    string `json:"domain" jsonschema:"root domain to discover"`
	WaitSec   int    `json:"wait_sec,omitempty" jsonschema:"wait seconds before returning a handle"`
}

func discoverDomain(svc *service.Service) mcpsdk.ToolHandlerFor[discoverDomainIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in discoverDomainIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		out, err := runTask(ctx, svc, service.CreateTaskRequest{
			ProjectID: in.ProjectID, Recipe: "passive_recon",
			Params:  map[string]any{"domain": in.Domain},
			WaitSec: normalizeWait(in.WaitSec),
		})
		return nil, out, err
	}
}

type resolveDNSIn struct {
	ProjectID string   `json:"project_id"`
	Names     []string `json:"names"`
	WaitSec   int      `json:"wait_sec,omitempty"`
}

func resolveDNS(svc *service.Service) mcpsdk.ToolHandlerFor[resolveDNSIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in resolveDNSIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		out, err := runTask(ctx, svc, service.CreateTaskRequest{
			ProjectID: in.ProjectID, Capability: "dnsx",
			Params:  map[string]any{"names": in.Names, "cdn_check": true},
			WaitSec: normalizeWait(in.WaitSec),
		})
		return nil, out, err
	}
}

type generateSubdomainsIn struct {
	ProjectID string   `json:"project_id"`
	Domains   []string `json:"domains" jsonschema:"sample subdomains"`
	Root      string   `json:"root"`
	Limit     int      `json:"limit,omitempty"`
	WaitSec   int      `json:"wait_sec,omitempty"`
}

func generateSubdomains(svc *service.Service) mcpsdk.ToolHandlerFor[generateSubdomainsIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in generateSubdomainsIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		params := map[string]any{"domains": in.Domains, "root": in.Root}
		if in.Limit > 0 {
			params["limit"] = in.Limit
		}
		out, err := runTask(ctx, svc, service.CreateTaskRequest{
			ProjectID: in.ProjectID, Capability: "alterx",
			Params:  params,
			WaitSec: normalizeWait(in.WaitSec),
		})
		return nil, out, err
	}
}

type probeHTTPIn struct {
	ProjectID  string   `json:"project_id"`
	Targets    []string `json:"targets"`
	TechDetect bool     `json:"tech_detect,omitempty"`
	WaitSec    int      `json:"wait_sec,omitempty"`
}

func probeHTTP(svc *service.Service) mcpsdk.ToolHandlerFor[probeHTTPIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in probeHTTPIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		out, err := runTask(ctx, svc, service.CreateTaskRequest{
			ProjectID: in.ProjectID, Capability: "httpx",
			Params:  map[string]any{"targets": in.Targets, "tech_detect": in.TechDetect},
			WaitSec: normalizeWait(in.WaitSec),
		})
		return nil, out, err
	}
}

type inspectTLSIn struct {
	ProjectID string   `json:"project_id"`
	Hosts     []string `json:"hosts"`
	WaitSec   int      `json:"wait_sec,omitempty"`
}

func inspectTLS(svc *service.Service) mcpsdk.ToolHandlerFor[inspectTLSIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in inspectTLSIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		out, err := runTask(ctx, svc, service.CreateTaskRequest{
			ProjectID: in.ProjectID, Capability: "tlsx",
			Params:  map[string]any{"hosts": in.Hosts},
			WaitSec: normalizeWait(in.WaitSec),
		})
		return nil, out, err
	}
}

type scanPortsIn struct {
	ProjectID string   `json:"project_id"`
	Targets   []string `json:"targets" jsonschema:"ip / cidr / hostname targets"`
	Ports     string   `json:"ports,omitempty" jsonschema:"port spec like 80,443,1000-2000"`
	TopPorts  string   `json:"top_ports,omitempty" jsonschema:"e.g. 100 / full"`
	WaitSec   int      `json:"wait_sec,omitempty"`
}

func scanPorts(svc *service.Service) mcpsdk.ToolHandlerFor[scanPortsIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in scanPortsIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		params := map[string]any{"targets": in.Targets}
		if in.Ports != "" {
			params["ports"] = in.Ports
		}
		if in.TopPorts != "" {
			params["top_ports"] = in.TopPorts
		}
		out, err := runTask(ctx, svc, service.CreateTaskRequest{
			ProjectID: in.ProjectID, Capability: "naabu",
			Params:  params,
			WaitSec: normalizeWait(in.WaitSec),
		})
		return nil, out, err
	}
}

type discoverASNIn struct {
	ProjectID string   `json:"project_id"`
	IPs       []string `json:"ips"`
	WaitSec   int      `json:"wait_sec,omitempty"`
}

func discoverASN(svc *service.Service) mcpsdk.ToolHandlerFor[discoverASNIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in discoverASNIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		out, err := runTask(ctx, svc, service.CreateTaskRequest{
			ProjectID: in.ProjectID, Capability: "asn",
			Params:  map[string]any{"ips": in.IPs},
			WaitSec: normalizeWait(in.WaitSec),
		})
		return nil, out, err
	}
}

type queryAssetsIn struct {
	ProjectID string   `json:"project_id"`
	Types     []string `json:"types,omitempty"`
	Search    string   `json:"q,omitempty"`
	Tag       string   `json:"tag,omitempty"`
	TaskID    string   `json:"task_id,omitempty"`
	Limit     int      `json:"limit,omitempty"`
}

type queryAssetsOut struct {
	Assets []AssetOut `json:"assets"`
}

func queryAssets(svc *service.Service) mcpsdk.ToolHandlerFor[queryAssetsIn, queryAssetsOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in queryAssetsIn) (*mcpsdk.CallToolResult, queryAssetsOut, error) {
		q := asset.AssetQuery{
			ProjectID: in.ProjectID,
			Search:    in.Search,
			Tag:       in.Tag,
			TaskID:    in.TaskID,
			Limit:     in.Limit,
		}
		for _, t := range in.Types {
			t = strings.TrimSpace(t)
			if asset.Type(t).Valid() {
				q.Types = append(q.Types, asset.Type(t))
			}
		}
		assets, err := svc.QueryAssets(ctx, q)
		if err != nil {
			return nil, queryAssetsOut{}, err
		}
		return nil, queryAssetsOut{Assets: assetsToOut(assets, 200)}, nil
	}
}

type getAssetIn struct {
	ID        string `json:"id" jsonschema:"asset id"`
	WithGraph bool   `json:"with_graph,omitempty"`
}

type edgeOut struct {
	Relation string `json:"relation"`
	SrcID    string `json:"src_id"`
	DstID    string `json:"dst_id"`
}

type getAssetOut struct {
	Asset     *AssetOut  `json:"asset"`
	Edges     []edgeOut  `json:"edges,omitempty"`
	Neighbors []AssetOut `json:"neighbors,omitempty"`
}

func getAsset(svc *service.Service) mcpsdk.ToolHandlerFor[getAssetIn, getAssetOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in getAssetIn) (*mcpsdk.CallToolResult, getAssetOut, error) {
		a, err := svc.GetAsset(ctx, in.ID)
		if err != nil {
			return nil, getAssetOut{}, err
		}
		out := getAssetOut{Asset: &AssetOut{ID: a.ID, Type: string(a.Type), Value: a.Value, Source: a.Source, Attrs: a.Attrs}}
		if in.WithGraph {
			edges, neighbors, err := svc.AssetGraph(ctx, in.ID)
			if err == nil {
				for _, e := range edges {
					out.Edges = append(out.Edges, edgeOut{Relation: string(e.Relation), SrcID: e.SrcID, DstID: e.DstID})
				}
				out.Neighbors = assetsToOut(neighbors, 100)
			}
		}
		return nil, out, nil
	}
}

type getTaskIn struct {
	TaskID     string `json:"task_id"`
	WithResult bool   `json:"with_results,omitempty"`
}

func getTask(svc *service.Service) mcpsdk.ToolHandlerFor[getTaskIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in getTaskIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		t, err := svc.GetTask(ctx, in.TaskID)
		if err != nil {
			return nil, TaskOut{}, err
		}
		out := TaskOut{
			TaskID: t.ID, Status: string(t.Status), Kind: t.Kind, PartialOK: t.PartialOK,
			TotalJobs: t.Progress.TotalJobs, DoneJobs: t.Progress.DoneJobs,
			FailedJobs: t.Progress.FailedJobs, Findings: t.Progress.Findings,
			Error: t.Error, Finished: t.Status.Terminal(),
		}
		if in.WithResult && t.Status.Terminal() {
			if assets, err := svc.TaskResults(ctx, t.ID); err == nil {
				out.Results = assetsToOut(assets, 50)
			}
		}
		return nil, out, nil
	}
}

type cancelTaskIn struct {
	TaskID string `json:"task_id"`
}

func cancelTask(svc *service.Service) mcpsdk.ToolHandlerFor[cancelTaskIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in cancelTaskIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		t, err := svc.CancelTask(ctx, in.TaskID)
		if err != nil {
			return nil, TaskOut{}, err
		}
		return nil, TaskOut{
			TaskID: t.ID, Status: string(t.Status), Kind: t.Kind, PartialOK: t.PartialOK,
			TotalJobs: t.Progress.TotalJobs, DoneJobs: t.Progress.DoneJobs,
			FailedJobs: t.Progress.FailedJobs, Findings: t.Progress.Findings,
			Error: t.Error, Finished: t.Status.Terminal(),
		}, nil
	}
}

type runVulnScanIn struct {
	ProjectID  string   `json:"project_id"`
	Targets    []string `json:"targets"`
	Tags       []string `json:"tags,omitempty"`
	Severities []string `json:"severities,omitempty"`
	WaitSec    int      `json:"wait_sec,omitempty"`
}

func runVulnScan(svc *service.Service) mcpsdk.ToolHandlerFor[runVulnScanIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in runVulnScanIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		params := map[string]any{"targets": in.Targets}
		if len(in.Tags) > 0 {
			params["tags"] = in.Tags
		}
		if len(in.Severities) > 0 {
			params["severities"] = in.Severities
		}
		out, err := runTask(ctx, svc, service.CreateTaskRequest{
			ProjectID: in.ProjectID, Capability: "nuclei",
			Params:  params,
			WaitSec: normalizeWait(in.WaitSec),
		})
		return nil, out, err
	}
}

type crawlWebIn struct {
	ProjectID string `json:"project_id"`
	URL       string `json:"url"`
	Depth     int    `json:"depth,omitempty"`
	WaitSec   int    `json:"wait_sec,omitempty"`
}

func crawlWeb(svc *service.Service) mcpsdk.ToolHandlerFor[crawlWebIn, TaskOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in crawlWebIn) (*mcpsdk.CallToolResult, TaskOut, error) {
		params := map[string]any{"url": in.URL}
		if in.Depth > 0 {
			params["depth"] = in.Depth
		}
		out, err := runTask(ctx, svc, service.CreateTaskRequest{
			ProjectID: in.ProjectID, Capability: "katana",
			Params:  params,
			WaitSec: normalizeWait(in.WaitSec),
		})
		return nil, out, err
	}
}

type oobNewSessionOut struct {
	SessionID string    `json:"session_id"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

func oobNewSession(svc *service.Service) mcpsdk.ToolHandlerFor[struct{}, oobNewSessionOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in struct{}) (*mcpsdk.CallToolResult, oobNewSessionOut, error) {
		info, err := svc.CreateOOBSession(ctx)
		if err != nil {
			return nil, oobNewSessionOut{}, err
		}
		return nil, oobNewSessionOut{SessionID: info.ID, URL: info.URL, ExpiresAt: info.ExpiresAt}, nil
	}
}

type oobGetInteractionsIn struct {
	SessionID string `json:"session_id"`
}

type oobGetInteractionsOut struct {
	URL          string                      `json:"url"`
	Interactions []capability.OOBInteraction `json:"interactions"`
}

func oobGetInteractions(svc *service.Service) mcpsdk.ToolHandlerFor[oobGetInteractionsIn, oobGetInteractionsOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in oobGetInteractionsIn) (*mcpsdk.CallToolResult, oobGetInteractionsOut, error) {
		info, interactions, err := svc.GetOOBSession(ctx, in.SessionID)
		if err != nil {
			return nil, oobGetInteractionsOut{}, err
		}
		return nil, oobGetInteractionsOut{URL: info.URL, Interactions: interactions}, nil
	}
}

type listCapabilitiesOut struct {
	Capabilities []string `json:"capabilities"`
	Recipes      []string `json:"recipes"`
}

func listCapabilities(svc *service.Service) mcpsdk.ToolHandlerFor[struct{}, listCapabilitiesOut] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in struct{}) (*mcpsdk.CallToolResult, listCapabilitiesOut, error) {
		recipes := make([]string, 0)
		for _, r := range svc.Recipes() {
			recipes = append(recipes, r.Name)
		}
		return nil, listCapabilitiesOut{Capabilities: svc.Capabilities(), Recipes: recipes}, nil
	}
}
