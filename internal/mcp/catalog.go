package mcp

import (
	"fmt"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolDescriptor is the stable management and enforcement metadata for one
// MCP tool. ReadOnly and Mutating are explicit so REST clients do not have to
// infer policy from MCP's optional annotations.
type ToolDescriptor struct {
	Name           string `json:"name"`
	Description    string `json:"description"`
	ReadOnly       bool   `json:"read_only"`
	Mutating       bool   `json:"mutating"`
	DefaultEnabled bool   `json:"default_enabled"`
}

// toolCatalog is the single source of truth for the registered MCP surface.
// Registration obtains names, descriptions and read-only annotations from
// this list; policy enforcement uses the same list for viewer and enablement
// decisions. Keep the order aligned with the register* calls in server.go.
var toolCatalog = []ToolDescriptor{
	// AI-first task surface: six semantic calls cover a full recon workflow.
	// The lower-level project/pipeline/query tools below remain available to
	// power users, but agents should start here.
	{Name: "recon_start", Description: "Start an AI-friendly recon run from targets only. mode=quick|standard|deep controls collection depth; rate=slow|normal|fast controls velocity independently. Omit project_id to create/reuse an exact scoped project automatically. Returns run_id; follow with recon_wait or recon_status.", Mutating: true, DefaultEnabled: true},
	{Name: "recon_wait", Description: "Wait until a recon run reaches a usable core result or finishes (max 300s per call). Returns status, stage progress and asset counts. Use instead of manually polling get_scan.", ReadOnly: true, DefaultEnabled: true},
	{Name: "recon_status", Description: "Get a compact run status: core_done, enhancement_done, current stages, errors and per-type asset counts.", ReadOnly: true, DefaultEnabled: true},
	{Name: "recon_results", Description: "Get aggregated recon results in one call. view=summary (default) returns counts, live webapps, findings and high-value targets; web|subdomains|network|vulns|high_value|endpoints return focused details.", ReadOnly: true, DefaultEnabled: true},
	{Name: "asset_profile", Description: "One-call asset profile for a domain, IP, CIDR or URL. run_id/project_id are optional when the project context is unambiguous; use this after recon_results to inspect interesting targets.", ReadOnly: true, DefaultEnabled: true},
	{Name: "recon_stop", Description: "Stop a running recon run while preserving all collected results.", Mutating: true, DefaultEnabled: true},

	{Name: "create_project", Description: "Create a project (scope + egress + optional auth). Do this first: every scan and query is scoped to a project. Pass auth.headers/auth.cookies to reach session-protected assets.", Mutating: true, DefaultEnabled: true},
	{Name: "list_projects", Description: "List all projects.", ReadOnly: true, DefaultEnabled: true},
	{Name: "delete_project", Description: "Delete a project and everything it owns (assets, endpoints, scans). Rejected while it has active scans — cancel them first.", Mutating: true, DefaultEnabled: true},

	{Name: "discover_assets", Description: "ONE-BUTTON RECON — prefer this over create_scan. Give targets + a strategy (subdomain|web|network|full|tls|vuln); XLens expands the asset graph itself (event-driven, scope-guarded, budget-bounded). vuln runs curated nuclei tags on live web assets. Returns the run handle (then poll get_scan), or an estimate requiring confirm=true.", Mutating: true, DefaultEnabled: true},
	{Name: "create_scan", Description: "Create a scan from raw targets and an explicit pipeline (builtin or custom). Use only when discover_assets' strategies don't fit (single capability, custom chain). Returns the scan handle, or an estimate requiring confirm=true.", Mutating: true, DefaultEnabled: true},
	{Name: "capability_run", Description: "Run one atomic recon capability (subdomain|resolve|port|web|tls|crawl|nuclei) without selecting a pipeline. project_id is optional; omit it to create/reuse an exact scoped project. Returns run_id for recon_wait/recon_results. nuclei is explicit active vulnerability scanning.", Mutating: true, DefaultEnabled: true},
	{Name: "get_scan", Description: "Get one scan/discovery run: status, per-stage progress, error. Poll this until terminal, then query the results (search_assets scan_id=… / list_findings / get_target_card). NOTE: progress.findings = count of ASSET records ingested by that run (subdomains/ips/urls/…), NOT vulnerabilities — vulnerability findings live in asset_counts.vulnerability and list_findings.", ReadOnly: true, DefaultEnabled: true},
	{Name: "wait_scan", Description: "Wait for a scan to reach a terminal state (or the timeout) and return its latest progress and asset counts in one call. Prefer this over repeatedly polling get_scan.", ReadOnly: true, DefaultEnabled: true},
	{Name: "list_scans", Description: "List scans/discovery runs, newest first.", ReadOnly: true, DefaultEnabled: true},
	{Name: "cancel_scan", Description: "Cancel a running scan (interrupt in-flight jobs, cancel queued). To redo a failed scan, simply create a new one.", Mutating: true, DefaultEnabled: true},

	{Name: "search_assets", Description: "Query the asset graph: filter by type, value substring, tag, or producing scan. The primary read tool after a scan — e.g. type=webapp for live apps, type=vulnerability for findings, scan_id=X for a run's yield. Paginated envelope; compact value strings by default (verbose=true for full records).", ReadOnly: true, DefaultEnabled: true},
	{Name: "get_asset_overview", Description: "Get one project's asset inventory at a glance: project scope plus per-type counts and the grand total. Call this after wait_scan before deciding which asset searches to run.", ReadOnly: true, DefaultEnabled: true},
	{Name: "get_asset_graph", Description: "Get one asset with its edges and neighbor assets (resolutions, tech, certs, findings).", ReadOnly: true, DefaultEnabled: true},
	{Name: "get_profile", Description: "Asset picture around a subject: pick kind (domain|ip|cidr|webapp|service) + subject. Returns grouped asset value lists (compact by default). Use get_target_card instead when you want ONE webapp's full attack surface.", ReadOnly: true, DefaultEnabled: true},
	{Name: "search_endpoints", Description: "Structured endpoint query: filter by host/path/method/status/auth_required/param/source. The triage tool — e.g. auth_required=true finds the endpoints worth bypass attempts; param=id finds IDOR candidates. Paginated envelope; compact strings by default.", ReadOnly: true, DefaultEnabled: true},
	{Name: "search_ai_candidates", Description: "AI-INFERRED endpoint candidates (NOT verified facts). These come from an on-demand AI analysis of JavaScript; they are separate from canonical endpoints and must be described as inference. promoted=true means a deterministic rule parser later reproduced the same method+URL. Paginated; never triggers an LLM call.", ReadOnly: true, DefaultEnabled: true},

	{Name: "probe_js_api", Description: "On-demand AI JS->API discovery for ONE URL: XLens fetches the site's same-origin JavaScript itself (direct .js URL, or <script src> harvested from the live HTML root) and the model extracts HTTP endpoints with parameters. Returns candidates immediately (source=agent, confidence-rated) and persists them as ai_endpoint_candidate — call search_ai_candidates afterwards for the persisted view. Makes ONE LLM call; repeat calls with unchanged JS are served from the insight cache.", Mutating: true, DefaultEnabled: true},

	{Name: "get_target_card", Description: "ONE-SHOT ATTACK SURFACE of a webapp: technologies, endpoints (with auth_required flags), severity-ranked findings (with PoC curls), leaked secrets, TLS certificate, a 0-100 exploitability score and curated next actions. Call this right after a discovery run for every interesting host — it replaces paging search_assets/search_endpoints/list_findings separately.", ReadOnly: true, DefaultEnabled: true},
	{Name: "list_findings", Description: "Vulnerability findings, severity-ranked and deduplicated, each with its PoC curl and a curated next_action hint (what to try: replay, OOB-confirm, mine for creds…). Filter by severity/tag/host. This is the first place to look after a vuln run.", ReadOnly: true, DefaultEnabled: true},
	{Name: "list_high_value_targets", Description: "Webapps ranked by exploitability signals (findings, leaked secrets, auth surface, breadth). Use after a discovery run to pick where to spend manual effort first; then drill into each with get_target_card.", ReadOnly: true, DefaultEnabled: true},
	{Name: "lookup_icp", Description: "Look up MIIT ICP filing records for a domain (registrant, filing number, nature, review date). The official registry is rate-limited: one domain per call, results cached; expect up to ~15s on a cold query.", ReadOnly: true, DefaultEnabled: true},
	{Name: "search_github_leaks", Description: "Search public GitHub code for leaked references to a domain, company or keyword. Requires enrich.github.token; returns repo, path, file URL and rate-limit state.", ReadOnly: true, DefaultEnabled: true},
	{Name: "search_cve", Description: "Search the free NVD CVE database by CVE id, product or keyword. Returns id, severity, CVSS score, description and reference URL.", ReadOnly: true, DefaultEnabled: true},
	{Name: "list_intel_monitors", Description: "List scheduled GitHub/CVE intelligence monitors with cron, enabled state, last/next run and last error.", ReadOnly: true, DefaultEnabled: true},
	{Name: "run_intel_monitor", Description: "Run one intelligence monitor immediately and persist new findings.", Mutating: true, DefaultEnabled: true},
	{Name: "intel_monitor_results", Description: "Get one monitor's deduplicated findings and run history.", ReadOnly: true, DefaultEnabled: true},

	{Name: "list_strategies", Description: "List the discovery strategies (subdomain|web|network|full|tls|vuln) with stage chains and default budgets — the input vocabulary for discover_assets.", ReadOnly: true, DefaultEnabled: true},
	{Name: "list_capabilities", Description: "Platform readiness flags + capability registry. Check vuln_configured (false = nuclei has no templates — set adapters.nuclei.template_dirs or drop them into <data>/nuclei-templates/, else vuln strategy yields nothing) and subfinder_providers_configured (false = weak subdomain coverage) BEFORE running discovery; report missing prerequisites to the operator instead of burning a scan.", ReadOnly: true, DefaultEnabled: true},
	{Name: "list_pipelines", Description: "List pipelines usable by create_scan: builtin templates (stages shown) + custom pipelines defined in the console (names only).", ReadOnly: true, DefaultEnabled: true},
	{Name: "list_proxies", Description: "List the outbound-proxy pool (console-managed) with the platform default, for use as egress_policy.proxy_id in create_project: '' = platform default, 'direct' = direct egress, or a proxy id from this list.", ReadOnly: true, DefaultEnabled: true},
}

var toolByName = func() map[string]ToolDescriptor {
	out := make(map[string]ToolDescriptor, len(toolCatalog))
	for _, tool := range toolCatalog {
		if _, exists := out[tool.Name]; exists {
			panic(fmt.Sprintf("duplicate MCP tool catalog entry %q", tool.Name))
		}
		if tool.Name == "" || tool.Description == "" || tool.ReadOnly == tool.Mutating {
			panic(fmt.Sprintf("invalid MCP tool catalog entry %q", tool.Name))
		}
		out[tool.Name] = tool
	}
	return out
}()

// Catalog returns a copy of the canonical tool catalog, in registration order.
func Catalog() []ToolDescriptor {
	out := make([]ToolDescriptor, len(toolCatalog))
	copy(out, toolCatalog)
	return out
}

// LookupTool returns the canonical metadata for name.
func LookupTool(name string) (ToolDescriptor, bool) {
	tool, ok := toolByName[name]
	return tool, ok
}

// catalogTool builds the SDK definition from the same metadata used by policy
// enforcement. Unknown names fail at startup instead of drifting silently.
func catalogTool(name string) *sdkmcp.Tool {
	tool, ok := LookupTool(name)
	if !ok {
		panic(fmt.Sprintf("MCP tool %q missing from catalog", name))
	}
	return &sdkmcp.Tool{
		Name:        tool.Name,
		Description: tool.Description,
		Annotations: &sdkmcp.ToolAnnotations{ReadOnlyHint: tool.ReadOnly},
	}
}
