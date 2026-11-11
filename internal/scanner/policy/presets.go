package policy

import (
	"fmt"
	"time"
)

// presets holds the built-in velocity presets. Values are per-capability
// ExecutionPolicy defaults; a request may override any field (see Resolve).
var presets = map[string]ScanPolicy{
	PresetStealth: {
		Name: PresetStealth,
		Execution: map[string]ExecutionPolicy{
			"subdomain":           {Concurrency: 1, Timeout: 2 * time.Minute, Retry: 1, BatchSize: 1},
			"generate":            {Concurrency: 2, Timeout: 10 * time.Minute, Retry: 0, BatchSize: 50000},
			"resolve":             {Concurrency: 25, QPS: 50, Timeout: 15 * time.Second, Retry: 1, BatchSize: 50, Delay: 200 * time.Millisecond},
			"port_scan":           {Concurrency: 4, PPS: 300, Timeout: 10 * time.Minute, Retry: 1, BatchSize: 1, Delay: 500 * time.Millisecond},
			"http_probe":          {Concurrency: 25, QPS: 50, Timeout: 10 * time.Second, Retry: 1, BatchSize: 25, Delay: 200 * time.Millisecond},
			"tls_inspect":         {Concurrency: 25, QPS: 50, Timeout: 10 * time.Second, Retry: 1, BatchSize: 25},
			"crawl":               {Concurrency: 5, QPS: 20, Timeout: 5 * time.Minute, Retry: 1, BatchSize: 1, Delay: 500 * time.Millisecond},
			"vuln_scan":           {Concurrency: 5, QPS: 20, Timeout: 10 * time.Minute, Retry: 1, BatchSize: 10},
			"service_fingerprint": {Concurrency: 25, QPS: 50, Timeout: 10 * time.Second, Retry: 1, BatchSize: 25, Delay: 200 * time.Millisecond},
		},
		// Technology detection is passive response analysis (no extra
		// requests): on by default so the technology view fills without an
		// explicit override (audit P0-1).
		Capability: CapabilityOptions{HTTP: HTTPOptions{TechDetect: true, FollowRedirects: true, CDNDetect: true}, DNS: DNSOptions{DropWildcard: true}, Port: PortOptions{Ports: CommonPortsString()}, Crawl: CrawlOptions{JSExtract: true, FormExtraction: true}},
		Target:     TargetPolicy{ScopeEnforcement: ScopeStrict, MaxTargets: 1000, ExpansionBudget: ExpansionBudget{MaxTargets: 1000, MaxAddresses: 65536, MaxPrefixes: 64}},
		Pipeline:   PipelineOptions{FeedbackMaxRounds: 1, FeedbackBudget: 500, PauseMode: PauseGraceful},
	},
	PresetNormal: {
		Name: PresetNormal,
		Execution: map[string]ExecutionPolicy{
			"subdomain":           {Concurrency: 2, Timeout: 5 * time.Minute, Retry: 2, BatchSize: 1},
			"generate":            {Concurrency: 4, Timeout: 10 * time.Minute, Retry: 0, BatchSize: 50000},
			"resolve":             {Concurrency: 200, QPS: 1000, Timeout: 30 * time.Second, Retry: 2, BatchSize: 200},
			"port_scan":           {Concurrency: 20, PPS: 2000, Timeout: 10 * time.Minute, Retry: 2, BatchSize: 1},
			"http_probe":          {Concurrency: 100, QPS: 500, Timeout: 10 * time.Second, Retry: 2, BatchSize: 100},
			"tls_inspect":         {Concurrency: 100, QPS: 500, Timeout: 10 * time.Second, Retry: 2, BatchSize: 100},
			"crawl":               {Concurrency: 10, QPS: 150, Timeout: 10 * time.Minute, Retry: 2, BatchSize: 1},
			"vuln_scan":           {Concurrency: 25, QPS: 100, Timeout: 15 * time.Minute, Retry: 2, BatchSize: 25},
			"service_fingerprint": {Concurrency: 100, QPS: 500, Timeout: 10 * time.Second, Retry: 2, BatchSize: 100},
		},
		Capability: CapabilityOptions{HTTP: HTTPOptions{TechDetect: true, FollowRedirects: true, CDNDetect: true}, DNS: DNSOptions{DropWildcard: true}, Port: PortOptions{Ports: CommonPortsString()}, Crawl: CrawlOptions{JSExtract: true, FormExtraction: true}},
		Target:     TargetPolicy{ScopeEnforcement: ScopeStrict, MaxTargets: 100000, ExpansionBudget: ExpansionBudget{MaxTargets: 100000, MaxAddresses: 1 << 20, MaxPrefixes: 1024}},
		Pipeline:   PipelineOptions{FeedbackMaxRounds: 2, FeedbackBudget: 5000, PauseMode: PauseGraceful},
	},
	PresetAggressive: {
		Name: PresetAggressive,
		Execution: map[string]ExecutionPolicy{
			"subdomain":           {Concurrency: 4, Timeout: 10 * time.Minute, Retry: 3, BatchSize: 1},
			"generate":            {Concurrency: 4, Timeout: 3 * time.Minute, Retry: 0, BatchSize: 20000},
			"resolve":             {Concurrency: 500, QPS: 5000, Timeout: 30 * time.Second, Retry: 3, BatchSize: 500},
			"port_scan":           {Concurrency: 50, PPS: 10000, Timeout: 10 * time.Minute, Retry: 3, BatchSize: 1},
			"http_probe":          {Concurrency: 300, QPS: 2000, Timeout: 10 * time.Second, Retry: 3, BatchSize: 200},
			"tls_inspect":         {Concurrency: 250, QPS: 2000, Timeout: 10 * time.Second, Retry: 3, BatchSize: 200},
			"crawl":               {Concurrency: 25, QPS: 500, Timeout: 15 * time.Minute, Retry: 3, BatchSize: 1},
			"vuln_scan":           {Concurrency: 100, QPS: 500, Timeout: 20 * time.Minute, Retry: 3, BatchSize: 50},
			"service_fingerprint": {Concurrency: 250, QPS: 2000, Timeout: 15 * time.Second, Retry: 3, BatchSize: 200},
		},
		Capability: CapabilityOptions{HTTP: HTTPOptions{TechDetect: true, FollowRedirects: true, CDNDetect: true}, DNS: DNSOptions{DropWildcard: true}, Port: PortOptions{Ports: CommonPortsString()}, Crawl: CrawlOptions{JSExtract: true, FormExtraction: true, JSLuice: true}},
		Target:     TargetPolicy{ScopeEnforcement: ScopeDetect, MaxTargets: 0, ExpansionBudget: ExpansionBudget{MaxTargets: 0, MaxAddresses: 0, MaxPrefixes: 0}},
		Pipeline:   PipelineOptions{FeedbackMaxRounds: 3, FeedbackBudget: 20000, PauseMode: PauseGraceful},
	},
	PresetCustom: {
		Name:     PresetCustom,
		Target:   TargetPolicy{ScopeEnforcement: ScopeStrict},
		Pipeline: PipelineOptions{FeedbackMaxRounds: 1, PauseMode: PauseGraceful},
	},
}

// Preset returns a copy of the named preset, or an error for an unknown name.
func Preset(name string) (*ScanPolicy, error) {
	p, ok := presets[name]
	if !ok {
		return nil, fmt.Errorf("unknown preset %q", name)
	}
	cp := p
	cp.Execution = cloneExecution(p.Execution)
	return &cp, nil
}

// PresetNames lists the available presets.
func PresetNames() []string {
	return []string{PresetStealth, PresetNormal, PresetAggressive, PresetCustom}
}

// DefaultExecution is the platform fallback execution policy applied to a
// capability the selected preset does not define (the custom preset, or a
// capability the curated presets do not cover — e.g. api_extract, asn_resolve,
// cidr_expand). It keeps every job bounded: a timeout is always present, and a
// batch size keeps stages from enqueueing one giant job.
func DefaultExecution() ExecutionPolicy {
	return ExecutionPolicy{Concurrency: 10, Timeout: 5 * time.Minute, Retry: 1, BatchSize: 100}
}

func cloneExecution(in map[string]ExecutionPolicy) map[string]ExecutionPolicy {
	if in == nil {
		return nil
	}
	out := make(map[string]ExecutionPolicy, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
