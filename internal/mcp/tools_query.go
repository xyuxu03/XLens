package mcp

import (
	"context"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
)

// registerQueryTools registers the query / profile / meta / OOB tools.
func registerQueryTools(s *mcp.Server, svc *service.Services) {
	queries := svc.Queries

	// ----- Assets ------------------------------------------------------------

	type listAssetsIn struct {
		ProjectID string `json:"project_id,omitempty"`
		Type      string `json:"type,omitempty" jsonschema:"domain|subdomain|ip|cidr|port|service|url|webapp|endpoint|technology|certificate|asn|cdn|waf|vulnerability"`
		Search    string `json:"search,omitempty"`
		Tag       string `json:"tag,omitempty"`
		ScanID    string `json:"scan_id,omitempty"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_assets", Description: "List assets with optional type/search/tag/scan filters."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listAssetsIn) (*mcp.CallToolResult, any, error) {
			q := asset.AssetQuery{
				ProjectID: in.ProjectID, Search: in.Search, Tag: in.Tag, ScanID: in.ScanID, Limit: in.Limit,
			}
			if in.Type != "" && asset.Type(in.Type).Valid() {
				q.Types = []asset.Type{asset.Type(in.Type)}
			}
			return toolOut(queries.ListAssets(ctx, q))
		})

	type searchAssetsIn struct {
		ProjectID string `json:"project_id"`
		Query     string `json:"query" jsonschema:"substring to search asset values for"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "search_assets", Description: "Search asset values by substring."},
		func(ctx context.Context, req *mcp.CallToolRequest, in searchAssetsIn) (*mcp.CallToolResult, any, error) {
			return toolOut(queries.ListAssets(ctx, asset.AssetQuery{
				ProjectID: in.ProjectID, Search: in.Query, Limit: in.Limit,
			}))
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
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_urls", Description: "List URL assets of a project."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listURLsIn) (*mcp.CallToolResult, any, error) {
			return toolOut(queries.ListURLs(ctx, in.ProjectID, in.Limit))
		})

	// ----- Endpoints / APIs (M6) ----------------------------------------------

	type listEndpointsIn struct {
		ProjectID string `json:"project_id,omitempty"`
		Method    string `json:"method,omitempty"`
		Search    string `json:"search,omitempty"`
		Source    string `json:"source,omitempty" jsonschema:"openapi|graphql|katana|js|form|response"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_endpoints", Description: "List discovered endpoints (M6 extractor registry output)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listEndpointsIn) (*mcp.CallToolResult, any, error) {
			return toolOut(queries.ListEndpoints(ctx, model.EndpointQuery{
				ProjectID: in.ProjectID, Method: in.Method, Search: in.Search, Source: in.Source, Limit: in.Limit,
			}))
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
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_apis", Description: "List authoritative API endpoints (parsed from OpenAPI/GraphQL specs). Only reachable specs are authoritative; the rest are candidates."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listAPIsIn) (*mcp.CallToolResult, any, error) {
			return toolOut(queries.ListAPIs(ctx, in.ProjectID, in.Limit))
		})

	type webappAPIsIn struct {
		ProjectID string `json:"project_id"`
		Origin    string `json:"origin" jsonschema:"canonical webapp origin (scheme://host[:port])"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_webapp_apis", Description: "List the endpoints belonging to one webapp origin."},
		func(ctx context.Context, req *mcp.CallToolRequest, in webappAPIsIn) (*mcp.CallToolResult, any, error) {
			return toolOut(queries.WebAppAPIs(ctx, in.ProjectID, in.Origin, in.Limit))
		})

	// ----- Profiles -----------------------------------------------------------
	// Each profile tool names its subject parameter after its kind
	// (root / ip / cidr / origin / service), matching architecture §10.4.

	type domainProfileIn struct {
		ProjectID string `json:"project_id"`
		Root      string `json:"root"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_domain_profile", Description: "Asset picture around a root domain (subdomains, IPs, services, certificates…)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in domainProfileIn) (*mcp.CallToolResult, any, error) {
			return toolOut(svc.Profiles.DomainProfile(ctx, in.ProjectID, in.Root, in.Limit))
		})

	type ipProfileIn struct {
		ProjectID string `json:"project_id"`
		IP        string `json:"ip"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_ip_profile", Description: "Asset picture around an IP (ports, services, URLs, vulns…)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in ipProfileIn) (*mcp.CallToolResult, any, error) {
			return toolOut(svc.Profiles.IPProfile(ctx, in.ProjectID, in.IP, in.Limit))
		})

	type cidrProfileIn struct {
		ProjectID string `json:"project_id"`
		CIDR      string `json:"cidr"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_cidr_profile", Description: "Asset picture around a CIDR block."},
		func(ctx context.Context, req *mcp.CallToolRequest, in cidrProfileIn) (*mcp.CallToolResult, any, error) {
			return toolOut(svc.Profiles.CIDRProfile(ctx, in.ProjectID, in.CIDR, in.Limit))
		})

	type webappProfileIn struct {
		ProjectID string `json:"project_id"`
		Origin    string `json:"origin"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_webapp_profile", Description: "Asset picture around a webapp origin."},
		func(ctx context.Context, req *mcp.CallToolRequest, in webappProfileIn) (*mcp.CallToolResult, any, error) {
			return toolOut(svc.Profiles.WebAppProfile(ctx, in.ProjectID, in.Origin, in.Limit))
		})

	type serviceProfileIn struct {
		ProjectID string `json:"project_id"`
		Service   string `json:"service"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_service_profile", Description: "Asset picture around a service (ip/port/scheme)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in serviceProfileIn) (*mcp.CallToolResult, any, error) {
			return toolOut(svc.Profiles.ServiceProfile(ctx, in.ProjectID, in.Service, in.Limit))
		})
}

// registerMetaTools registers the meta and OOB tools.
func registerMetaTools(s *mcp.Server, svc *service.Services) {
	type noneIn struct{}
	mcp.AddTool(s, &mcp.Tool{Name: "list_capabilities", Description: "List the capability registry (typed contracts)."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(service.ListCapabilities(), nil)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "list_pipelines", Description: "List the built-in pipeline templates with their stages."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(service.ListPipelines(), nil)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "list_policies", Description: "List the built-in scan policy presets."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(service.ListPolicies(), nil)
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
			return toolOut(svc.OOB.Interactions(in.SessionID))
		})
}
