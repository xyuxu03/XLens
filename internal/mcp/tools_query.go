package mcp

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
)

// ---------------------------------------------------------------------------
// Agent-ergonomic output (M5.1): value-first compact items by default,
// verbose=true for full records. Envelope: {items, total, offset, has_more}.
// ---------------------------------------------------------------------------

// compactAsset renders one asset as a terse string (the 90% context-saving
// shape: "sub.example.com", "https://x.com [200]", "[high] CVE-…").
func compactAsset(a *asset.Asset) string {
	switch a.Type {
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
func assetPageOut(p *service.Page[*asset.Asset], verbose bool) any {
	if !verbose {
		items := make([]any, 0, len(p.Items))
		for _, a := range p.Items {
			items = append(items, compactAsset(a))
		}
		return struct {
			Items   []any `json:"items"`
			Total   int   `json:"total"`
			Offset  int   `json:"offset"`
			Limit   int   `json:"limit"`
			HasMore bool  `json:"has_more"`
		}{items, p.Total, p.Offset, p.Limit, p.HasMore}
	}
	return p
}

// compactProfile renders a multi-group profile as value lists (one string
// array per non-empty group). verbose keeps the full asset records.
func compactProfile(v any, verbose bool) any {
	if verbose {
		return v
	}
	rv := reflect.ValueOf(v)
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
		if !ok {
			continue
		}
		if len(list) == 0 {
			continue
		}
		vals := make([]any, 0, len(list))
		for _, a := range list {
			vals = append(vals, compactAsset(a))
		}
		out[name] = vals
	}
	return out
}

// registerQueryTools registers the query / profile / meta / OOB tools.
func registerQueryTools(s *mcp.Server, svc *service.Services) {
	queries := svc.Queries
	// The public ID (plain seq like "1") resolves wherever the full id is
	// accepted — agents address entities by what the UI shows.
	resolveProject := func(ctx context.Context, id string) (string, error) {
		return svc.Projects.ResolveID(ctx, id)
	}
	resolveScan := func(ctx context.Context, id string) (string, error) {
		return svc.Scans.ResolveID(ctx, id)
	}

	// ----- Assets ------------------------------------------------------------

	type listAssetsIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Type      string `json:"type,omitempty" jsonschema:"domain|subdomain|ip|cidr|port|service|url|webapp|endpoint|technology|certificate|asn|cdn|waf|vulnerability"`
		Search    string `json:"search,omitempty"`
		Tag       string `json:"tag,omitempty"`
		ScanID    string `json:"scan_id,omitempty" jsonschema:"full id (scan_<uuid>) or its public seq number (e.g. \"1\")"`
		Limit     int    `json:"limit,omitempty" jsonschema:"page size (default 100, max 1000)"`
		Offset    int    `json:"offset,omitempty" jsonschema:"page cursor: pass offset+limit to page through (has_more tells you when to stop)"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records instead of value strings"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_assets", Description: "List assets (paginated envelope {items, total, offset, has_more}; items are value strings by default — verbose=true for full records). Filter by type/search/tag/scan."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listAssetsIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			sid, err := resolveScan(ctx, in.ScanID)
			if err != nil {
				return toolOut(nil, err)
			}
			q := asset.AssetQuery{
				ProjectID: pid, Search: in.Search, Tag: in.Tag, ScanID: sid, Limit: in.Limit, Offset: in.Offset,
			}
			if in.Type != "" && asset.Type(in.Type).Valid() {
				q.Types = []asset.Type{asset.Type(in.Type)}
			}
			p, err := queries.ListAssetsPage(ctx, q)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(assetPageOut(p, in.Verbose), nil)
		})

	type searchAssetsIn struct {
		ProjectID string `json:"project_id"`
		Query     string `json:"query" jsonschema:"substring to search asset values for"`
		Limit     int    `json:"limit,omitempty" jsonschema:"page size (default 100, max 1000)"`
		Offset    int    `json:"offset,omitempty" jsonschema:"page cursor"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "search_assets", Description: "Search asset values by substring (paginated envelope; value strings by default)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in searchAssetsIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			p, err := queries.ListAssetsPage(ctx, asset.AssetQuery{
				ProjectID: pid, Search: in.Query, Limit: in.Limit, Offset: in.Offset,
			})
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(assetPageOut(p, in.Verbose), nil)
		})

	type assetIDIn struct {
		AssetID string `json:"asset_id"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_asset", Description: "Get one asset by ID."},
		func(ctx context.Context, req *mcp.CallToolRequest, in assetIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(queries.GetAsset(ctx, in.AssetID))
		})
	mcp.AddTool(s, &mcp.Tool{Name: "get_asset_graph", Description: "Get one asset with its edges and neighbor assets."},
		func(ctx context.Context, req *mcp.CallToolRequest, in assetIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(queries.GetAssetGraph(ctx, in.AssetID))
		})

	type listURLsIn struct {
		ProjectID string `json:"project_id"`
		Limit     int    `json:"limit,omitempty" jsonschema:"page size (default 100, max 1000)"`
		Offset    int    `json:"offset,omitempty" jsonschema:"page cursor"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_urls", Description: "List URL assets of a project (paginated envelope; 'url [status]' strings by default)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listURLsIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			p, err := queries.ListAssetsPage(ctx, asset.AssetQuery{
				ProjectID: pid, Types: []asset.Type{asset.TypeURL}, Limit: in.Limit, Offset: in.Offset,
			})
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(assetPageOut(p, in.Verbose), nil)
		})

	// ----- Endpoints / APIs (M6) ----------------------------------------------

	type listEndpointsIn struct {
		ProjectID string `json:"project_id,omitempty"`
		Method    string `json:"method,omitempty"`
		Search    string `json:"search,omitempty"`
		Source    string `json:"source,omitempty" jsonschema:"openapi|graphql|katana|js|form|response"`
		Limit     int    `json:"limit,omitempty" jsonschema:"page size (default 100, max 1000)"`
		Offset    int    `json:"offset,omitempty" jsonschema:"page cursor"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full endpoint records (params, confidence, first_seen…)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_endpoints", Description: "List discovered endpoints (paginated envelope; 'METHOD URL' strings by default)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listEndpointsIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			p, err := queries.ListEndpointsPage(ctx, model.EndpointQuery{
				ProjectID: pid, Method: in.Method, Search: in.Search, Source: in.Source, Limit: in.Limit, Offset: in.Offset,
			})
			if err != nil {
				return toolOut(nil, err)
			}
			if in.Verbose {
				return toolOut(p, nil)
			}
			items := make([]any, 0, len(p.Items))
			for _, e := range p.Items {
				items = append(items, e.Method+" "+e.URL)
			}
			return toolOut(struct {
				Items   []any `json:"items"`
				Total   int   `json:"total"`
				Offset  int   `json:"offset"`
				Limit   int   `json:"limit"`
				HasMore bool  `json:"has_more"`
			}{items, p.Total, p.Offset, p.Limit, p.HasMore}, nil)
		})

	type endpointIDIn struct {
		EndpointID string `json:"endpoint_id"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_endpoint", Description: "Get one endpoint row (method/url/params/source/confidence/first_seen)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in endpointIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(queries.GetEndpoint(ctx, in.EndpointID))
		})

	type listAPIsIn struct {
		ProjectID string `json:"project_id"`
		Limit     int    `json:"limit,omitempty" jsonschema:"page size (default 100)"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full endpoint records"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_apis", Description: "List authoritative API endpoints (parsed from OpenAPI/GraphQL specs); 'METHOD URL' strings by default."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listAPIsIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 1000 {
				in.Limit = 100
			}
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			eps, err := queries.ListAPIs(ctx, pid, in.Limit)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(endpointSliceOut(eps, in.Verbose), nil)
		})

	type webappAPIsIn struct {
		ProjectID string `json:"project_id"`
		Origin    string `json:"origin" jsonschema:"canonical webapp origin (scheme://host[:port])"`
		Limit     int    `json:"limit,omitempty" jsonschema:"page size (default 100)"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full endpoint records"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_webapp_apis", Description: "List the endpoints belonging to one webapp origin; 'METHOD URL' strings by default."},
		func(ctx context.Context, req *mcp.CallToolRequest, in webappAPIsIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 1000 {
				in.Limit = 100
			}
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			eps, err := queries.WebAppAPIs(ctx, pid, in.Origin, in.Limit)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(endpointSliceOut(eps, in.Verbose), nil)
		})

	// ----- Profiles -----------------------------------------------------------
	// Each profile tool names its subject parameter after its kind
	// (root / ip / cidr / origin / service), matching architecture §10.4.

	type domainProfileIn struct {
		ProjectID string `json:"project_id"`
		Root      string `json:"root"`
		Limit     int    `json:"limit,omitempty" jsonschema:"per-group page size (default 50)"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records per group"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_domain_profile", Description: "Asset picture around a root domain. Compact by default: one value-string array per group (verbose=true for full records)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in domainProfileIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 500 {
				in.Limit = 50
			}
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			prof, err := svc.Profiles.DomainProfile(ctx, pid, in.Root, in.Limit)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(compactProfile(prof, in.Verbose), nil)
		})

	type ipProfileIn struct {
		ProjectID string `json:"project_id"`
		IP        string `json:"ip"`
		Limit     int    `json:"limit,omitempty" jsonschema:"per-group page size (default 50)"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records per group"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_ip_profile", Description: "Asset picture around an IP. Compact by default: one value-string array per group (verbose=true for full records)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in ipProfileIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 500 {
				in.Limit = 50
			}
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			prof, err := svc.Profiles.IPProfile(ctx, pid, in.IP, in.Limit)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(compactProfile(prof, in.Verbose), nil)
		})

	type cidrProfileIn struct {
		ProjectID string `json:"project_id"`
		CIDR      string `json:"cidr"`
		Limit     int    `json:"limit,omitempty" jsonschema:"per-group page size (default 50)"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records per group"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_cidr_profile", Description: "Asset picture around a CIDR block. Compact by default: one value-string array per group (verbose=true for full records)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in cidrProfileIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 500 {
				in.Limit = 50
			}
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			prof, err := svc.Profiles.CIDRProfile(ctx, pid, in.CIDR, in.Limit)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(compactProfile(prof, in.Verbose), nil)
		})

	type webappProfileIn struct {
		ProjectID string `json:"project_id"`
		Origin    string `json:"origin"`
		Limit     int    `json:"limit,omitempty" jsonschema:"per-group page size (default 50)"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records per group"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_origin_profile", Description: "Asset picture around a webapp origin. Compact by default: one value-string array per group (verbose=true for full records)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in webappProfileIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 500 {
				in.Limit = 50
			}
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			prof, err := svc.Profiles.WebAppProfile(ctx, pid, in.Origin, in.Limit)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(compactProfile(prof, in.Verbose), nil)
		})

	type serviceProfileIn struct {
		ProjectID string `json:"project_id"`
		Service   string `json:"service"`
		Limit     int    `json:"limit,omitempty" jsonschema:"per-group page size (default 50)"`
		Verbose   bool   `json:"verbose,omitempty" jsonschema:"true = full asset records per group"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_service_profile", Description: "Asset picture around a service. Compact by default: one value-string array per group (verbose=true for full records)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in serviceProfileIn) (*mcp.CallToolResult, any, error) {
			if in.Limit <= 0 || in.Limit > 500 {
				in.Limit = 50
			}
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			prof, err := svc.Profiles.ServiceProfile(ctx, pid, in.Service, in.Limit)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(compactProfile(prof, in.Verbose), nil)
		})
}

// registerMetaTools registers the meta and OOB tools.
func registerMetaTools(s *mcp.Server, svc *service.Services) {
	type noneIn struct{}
	mcp.AddTool(s, &mcp.Tool{Name: "list_capabilities", Description: "List the capability registry (typed contracts) plus platform flags: proxy_configured, subfinder_providers_configured (false = passive subdomain enumeration runs without API credentials, weak coverage — set adapters.subfinder.provider_config), vuln_configured (false = nuclei has no templates — vuln_scan returns zero findings; copy a nuclei-templates release into <data>/resources/nuclei-templates/ or set adapters.nuclei.template_dirs)."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(map[string]any{
				"capabilities":                   service.ListCapabilities(),
				"proxy_configured":               svc.ProxyConfigured,
				"subfinder_providers_configured": svc.SubfinderConfigured,
				"vuln_configured":                svc.VulnConfigured,
			}, nil)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "list_pipelines", Description: "List the built-in pipeline templates with their stages."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(listOut("pipelines", service.ListPipelines()), nil)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "list_policies", Description: "List the built-in scan policy presets."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(listOut("presets", service.ListPolicies()), nil)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "oob_new_session", Description: "Start an out-of-band interaction session (interactsh) and get its callback URL. Requires oob.enabled."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			id, url, err := svc.OOB.NewSession(ctx)
			if err != nil {
				return nil, nil, err
			}
			return toolOut(map[string]string{"session_id": id, "url": url}, nil)
		})

	type oobInteractionsIn struct {
		SessionID string `json:"session_id"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "oob_get_interactions", Description: "Get the interactions observed by an OOB session so far."},
		func(ctx context.Context, req *mcp.CallToolRequest, in oobInteractionsIn) (*mcp.CallToolResult, any, error) {
			ix, err := svc.OOB.Interactions(in.SessionID)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(listOut("interactions", ix), nil)
		})
}

// endpointSliceOut renders an endpoint slice compactly (M5.1) inside an object
// envelope: "METHOD URL" strings by default, full records when verbose. The
// object wrapper keeps structuredContent a record (MCP requires an object;
// strict clients reject a bare array).
func endpointSliceOut(eps []*model.Endpoint, verbose bool) any {
	items := make([]any, 0, len(eps))
	for _, e := range eps {
		if verbose {
			items = append(items, e)
			continue
		}
		items = append(items, e.Method+" "+e.URL)
	}
	return map[string]any{"items": items, "count": len(items)}
}
