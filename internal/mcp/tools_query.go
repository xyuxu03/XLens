package mcp

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// ---------------------------------------------------------------------------
// Agent-ergonomic output (M5.1): value-first compact items by default,
// verbose=true for full records. Envelope: {items, total, offset, has_more}.
// ---------------------------------------------------------------------------

func maskMCPAssets(ctx context.Context, items []*asset.Asset) []*asset.Asset {
	principal, ok := auth.MCPPrincipalFromContext(ctx)
	if ok && principal.Kind == user.RoleViewer {
		return asset.MaskedAssets(items)
	}
	return items
}

// compactAsset renders one asset as a terse string (the 90% context-saving
// shape: "sub.example.com", "https://x.com [200]", "[high] CVE-…").
func compactAsset(a *asset.Asset) string {
	switch a.Type {
	case asset.TypeDomain, asset.TypeSubdomain:
		if a.Source == "resolve" {
			return a.Value + " [resolved]"
		}
		source := a.Source
		if raw, ok := a.Attrs["source"].(string); ok && raw != "" {
			source = raw
		}
		if source == "" {
			source = "unknown"
		}
		return fmt.Sprintf("%s [candidate:%s]", a.Value, source)
	case asset.TypeURL, asset.TypeWebApp:
		if sc, ok := attrInt(a.Attrs, "status_code"); ok && sc != 0 {
			return fmt.Sprintf("%s [%d]", a.Value, sc)
		}
	case asset.TypeVulnerability:
		if sev, ok := a.Attrs["severity"].(string); ok && sev != "" {
			return fmt.Sprintf("[%s] %s", sev, a.Value)
		}
	case asset.TypeSecret:
		if kind, ok := a.Attrs["kind"].(string); ok && kind != "" {
			return fmt.Sprintf("[%s] %s", kind, a.Value)
		}
	case asset.TypeCertificate:
		if cn, ok := a.Attrs["common_name"].(string); ok && cn != "" && len(a.Value) >= 12 {
			return fmt.Sprintf("%s (%s…)", cn, a.Value[:12])
		}
	}
	return a.Value
}

func attrInt(attrs map[string]any, key string) (int, bool) {
	switch v := attrs[key].(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	}
	return 0, false
}

// assetPageOut renders the pagination envelope for assets: compact items by
// default, full records when verbose.
func assetPageOut(p *contract.Page[*asset.Asset], verbose bool) any {
	if !verbose {
		items := make([]any, 0, len(p.Items))
		for _, a := range p.Items {
			items = append(items, compactAsset(a))
		}
		return pageOut(items, p.Total, p.Offset, p.Limit, p.HasMore)
	}
	return p
}

// pageOut is the generic pagination envelope.
func pageOut(items []any, total, offset, limit int, hasMore bool) any {
	return struct {
		Items   []any `json:"items"`
		Total   int   `json:"total"`
		Offset  int   `json:"offset"`
		Limit   int   `json:"limit"`
		HasMore bool  `json:"has_more"`
	}{items, total, offset, limit, hasMore}
}

// compactProfile renders a multi-group profile as value lists (one string
// array per non-empty group). verbose keeps the full asset records.
func compactProfile(ctx context.Context, v any, verbose bool) any {
	rv := reflect.ValueOf(v)
	if verbose {
		if rv.Kind() == reflect.Pointer && !rv.IsNil() && rv.Elem().Kind() == reflect.Struct {
			fields := rv.Elem()
			for i := 0; i < fields.NumField(); i++ {
				if list, ok := fields.Field(i).Interface().([]*asset.Asset); ok {
					fields.Field(i).Set(reflect.ValueOf(maskMCPAssets(ctx, list)))
				}
			}
		}
		return v
	}
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return v
	}
	rv = rv.Elem()
	if rv.Kind() != reflect.Struct {
		return v
	}
	out := map[string]any{}
	for i := 0; i < rv.NumField(); i++ {
		f := rv.Type().Field(i)
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			name = strings.ToLower(f.Name)
		}
		list, ok := rv.Field(i).Interface().([]*asset.Asset)
		if !ok || len(list) == 0 {
			continue
		}
		list = maskMCPAssets(ctx, list)
		vals := make([]any, 0, len(list))
		for _, a := range list {
			vals = append(vals, compactAsset(a))
		}
		out[name] = vals
	}
	return out
}

// endpointPageOut renders the endpoint pagination envelope (compact by
// default: "METHOD URL [status] (auth)" strings).
func endpointPageOut(p *contract.Page[*model.Endpoint], verbose bool) any {
	if verbose {
		return p
	}
	items := make([]any, 0, len(p.Items))
	for _, e := range p.Items {
		items = append(items, compactEndpoint(e))
	}
	return pageOut(items, p.Total, p.Offset, p.Limit, p.HasMore)
}

// compactEndpoint renders one endpoint as a terse recon string.
func compactEndpoint(e *model.Endpoint) string {
	s := e.Method + " " + e.URL
	if e.StatusCode != 0 {
		s += fmt.Sprintf(" [%d]", e.StatusCode)
	}
	if e.AuthRequired {
		s += " (auth)"
	}
	return s
}

// registerQueryTools registers the four asset-graph query tools. These are
// the agent's way to READ the attack surface after a scan run.
func registerQueryTools(s *mcp.Server, svc *service.Services) {
	queries := svc.Queries
	resolveProject := func(ctx context.Context, id string) (string, error) {
		return svc.Projects.ResolveID(ctx, id)
	}

	type assetOverviewIn struct {
		ProjectID string `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
	}
	mcp.AddTool(s, catalogTool("get_asset_overview"),
		func(ctx context.Context, req *mcp.CallToolRequest, in assetOverviewIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			project, err := svc.Projects.Get(ctx, pid)
			if err != nil {
				return toolOut(nil, err)
			}
			counts, err := queries.CountAssetsByType(ctx, pid)
			if err != nil {
				return toolOut(nil, err)
			}
			byType := make(map[string]int, len(counts))
			total := 0
			for typ, count := range counts {
				byType[string(typ)] = count
				total += count
			}
			return toolOut(map[string]any{"project": project, "asset_counts": byType, "total": total}, nil)
		})

	// Unified asset query — replaces the old list_assets / list_urls /
	// search_assets trio with one tool filtered by type.
	type searchAssetsIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Type      string `json:"type,omitempty" jsonschema:"domain|subdomain|ip|cidr|port|service|url|webapp|endpoint|technology|certificate|asn|cdn|waf|vulnerability|secret"`
		Query     string `json:"query,omitempty" jsonschema:"substring to match in asset values"`
		Tag       string `json:"tag,omitempty"`
		ScanID    string `json:"scan_id,omitempty" jsonschema:"filter to assets one scan produced (full id or public seq)"`
		Limit     int    `json:"limit,omitempty" jsonschema:"page size (default 100, max 1000)"`
		Offset    int    `json:"offset,omitempty" jsonschema:"page cursor"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records instead of value strings"`
	}
	mcp.AddTool(s, catalogTool("search_assets"),
		func(ctx context.Context, req *mcp.CallToolRequest, in searchAssetsIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			sid, err := svc.Scans.ResolveID(ctx, in.ScanID)
			if err != nil {
				return toolOut(nil, err)
			}
			q := asset.AssetQuery{ProjectID: pid, Search: in.Query, Tag: in.Tag, ScanID: sid, Limit: in.Limit, Offset: in.Offset}
			if in.Type != "" && asset.Type(in.Type).Valid() {
				q.Types = []asset.Type{asset.Type(in.Type)}
			}
			p, err := queries.ListAssetsPage(ctx, q)
			if err != nil {
				return toolOut(nil, err)
			}
			p.Items = maskMCPAssets(ctx, p.Items)
			return toolOut(assetPageOut(p, in.Verbose), nil)
		})

	type assetIDIn struct {
		AssetID string `json:"asset_id"`
	}
	mcp.AddTool(s, catalogTool("get_asset_graph"),
		func(ctx context.Context, req *mcp.CallToolRequest, in assetIDIn) (*mcp.CallToolResult, any, error) {
			graph, err := queries.GetAssetGraph(ctx, in.AssetID)
			if err == nil && graph != nil {
				graph.Asset = maskMCPAssets(ctx, []*asset.Asset{graph.Asset})[0]
				graph.Peers = maskMCPAssets(ctx, graph.Peers)
			}
			return toolOut(graph, err)
		})

	// Unified profile — replaces the five get_*_profile tools with a kind
	// parameter dispatching to the same ProfileService.
	type getProfileIn struct {
		ProjectID string `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Kind      string `json:"kind" jsonschema:"domain|ip|cidr|webapp|service"`
		Subject   string `json:"subject" jsonschema:"root domain (e.g. example.com) | IP | CIDR | origin (https://host) | service (ip/port/scheme)"`
		Limit     int    `json:"limit,omitempty" jsonschema:"per-group page size (default 50)"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records per group"`
	}
	mcp.AddTool(s, catalogTool("get_profile"),
		func(ctx context.Context, req *mcp.CallToolRequest, in getProfileIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 500 {
				in.Limit = 50
			}
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			var prof any
			switch in.Kind {
			case "domain":
				prof, err = svc.Profiles.DomainProfile(ctx, pid, in.Subject, in.Limit)
			case "ip":
				prof, err = svc.Profiles.IPProfile(ctx, pid, in.Subject, in.Limit)
			case "cidr":
				prof, err = svc.Profiles.CIDRProfile(ctx, pid, in.Subject, in.Limit)
			case "webapp":
				prof, err = svc.Profiles.WebAppProfile(ctx, pid, in.Subject, in.Limit)
			case "service":
				prof, err = svc.Profiles.ServiceProfile(ctx, pid, in.Subject, in.Limit)
			default:
				return toolOut(nil, fmt.Errorf("unknown profile kind %q: want domain|ip|cidr|webapp|service", in.Kind))
			}
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(compactProfile(ctx, prof, in.Verbose), nil)
		})

	// Structured endpoint search — the recon-intelligence query surface.
	// Narrow by host, path pattern, status, auth requirement or parameter
	// name instead of paging a raw list.
	type searchEndpointsIn struct {
		ProjectID    string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Host         string `json:"host,omitempty" jsonschema:"host[:port] to narrow to one origin"`
		Path         string `json:"path,omitempty" jsonschema:"path substring (e.g. \"admin\", \"login\")"`
		Method       string `json:"method,omitempty" jsonschema:"GET|POST|PUT|DELETE|…"`
		Status       int    `json:"status,omitempty" jsonschema:"exact status code (e.g. 401, 403)"`
		AuthRequired *bool  `json:"auth_required,omitempty" jsonschema:"true = endpoints demanding auth (401/403); false = public/unknown"`
		Param        string `json:"param,omitempty" jsonschema:"parameter name to search for (e.g. \"id\", \"token\", \"redirect\")"`
		Source       string `json:"source,omitempty" jsonschema:"openapi|graphql|katana|js|form|response"`
		Limit        int    `json:"limit,omitempty" jsonschema:"page size (default 100, max 1000)"`
		Offset       int    `json:"offset,omitempty" jsonschema:"page cursor"`
		Verbose      bool   `json:"verbose,omitempty" jsonschema:"true = full endpoint records"`
	}
	mcp.AddTool(s, catalogTool("search_endpoints"),
		func(ctx context.Context, req *mcp.CallToolRequest, in searchEndpointsIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			p, err := queries.ListEndpointsPage(ctx, model.EndpointQuery{
				ProjectID: pid, Host: in.Host, Path: in.Path, Method: in.Method,
				StatusCode: in.Status, AuthRequired: in.AuthRequired, Param: in.Param,
				Source: in.Source, Limit: in.Limit, Offset: in.Offset,
			})
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(endpointPageOut(p, in.Verbose), nil)
		})

	type searchAICandidatesIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"optional project id; defaults to the token's project scope"`
		RunID     string `json:"run_id,omitempty" jsonschema:"only candidates produced by this AI run"`
		Promoted  string `json:"promoted,omitempty" jsonschema:"true = reproduced by a rule parser (promoted), false = still AI-only; empty = all"`
		Limit     int    `json:"limit,omitempty" jsonschema:"page size (default 50, max 200)"`
		Offset    int    `json:"offset,omitempty" jsonschema:"page cursor"`
	}
	mcp.AddTool(s, catalogTool("search_ai_candidates"),
		func(ctx context.Context, req *mcp.CallToolRequest, in searchAICandidatesIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			q := model.EndpointCandidateQuery{ProjectID: pid, RunID: in.RunID, Limit: in.Limit, Offset: in.Offset}
			switch strings.ToLower(strings.TrimSpace(in.Promoted)) {
			case "1", "true":
				v := true
				q.Promoted = &v
			case "0", "false":
				v := false
				q.Promoted = &v
			}
			page, err := queries.ListEndpointCandidates(ctx, q)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(page, nil)
		})

	// On-demand AI JS->API discovery for one URL/asset (the write half of
	// search_ai_candidates): server-side JS collection + one LLM pass,
	// results persisted as ai_endpoint_candidate (source=agent).
	type probeJSAPIIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"optional project id; defaults to the token's project scope"`
		URL       string `json:"url,omitempty" jsonschema:"http(s) target to analyze — a direct .js file or an HTML root whose <script src> is harvested (scheme auto-completed to https)"`
		AssetID   string `json:"asset_id,omitempty" jsonschema:"alternative to url: analyze this asset's value (url/webapp asset)"`
	}
	mcp.AddTool(s, catalogTool("probe_js_api"),
		func(ctx context.Context, req *mcp.CallToolRequest, in probeJSAPIIn) (*mcp.CallToolResult, any, error) {
			if svc.TargetJS == nil {
				return toolOut(nil, fmt.Errorf("ai service is not configured"))
			}
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			target := strings.TrimSpace(in.URL)
			if target == "" {
				if strings.TrimSpace(in.AssetID) == "" {
					return toolOut(nil, fmt.Errorf("url or asset_id is required"))
				}
				a, aerr := svc.Queries.GetAsset(ctx, in.AssetID)
				if aerr != nil || a == nil {
					return toolOut(nil, fmt.Errorf("asset not found: %s", in.AssetID))
				}
				target = a.Value
			}
			res, err := svc.TargetJS.Analyze(ctx, pid, target)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(res, nil)
		})
}
