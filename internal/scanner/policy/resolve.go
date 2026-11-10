package policy

// Resolve merges preset → pipeline default → request override and returns the
// effective policy. It preserves the original API for callers without a stored
// policy; use ResolveWithPolicyDefault to add that layer.
func Resolve(preset string, pipelineDefault, override *ScanPolicy) (*ScanPolicy, error) {
	return ResolveWithPolicyDefault(preset, nil, pipelineDefault, override)
}

// ResolveWithPolicyDefault merges builtin preset → stored policy default →
// pipeline default → request override. Merge is field-wise: a non-zero field
// in a higher-precedence layer wins (0 / empty means "inherit"). The result is
// validated.
func ResolveWithPolicyDefault(preset string, policyDefault, pipelineDefault, override *ScanPolicy) (*ScanPolicy, error) {
	base, err := Preset(preset)
	if err != nil {
		return nil, err
	}
	out := base
	if policyDefault != nil {
		out = merge(out, policyDefault)
	}
	if pipelineDefault != nil {
		out = merge(out, pipelineDefault)
	}
	if override != nil {
		out = merge(out, override)
	}
	if out.Name == "" {
		out.Name = preset
	}
	if err := out.Validate(); err != nil {
		return nil, err
	}
	return out, nil
}

// merge returns a new policy where non-zero fields of over win over base.
func merge(base, over *ScanPolicy) *ScanPolicy {
	out := *base
	if over.Name != "" {
		out.Name = over.Name
	}
	if !over.Auth.Empty() {
		out.Auth = over.Auth
	}
	out.Execution = mergeExecution(base.Execution, over.Execution)
	out.Capability = mergeCapability(base.Capability, over.Capability)
	out.Target = mergeTarget(base.Target, over.Target)
	out.Pipeline = mergePipeline(base.Pipeline, over.Pipeline)
	return &out
}

func mergeExecution(base, over map[string]ExecutionPolicy) map[string]ExecutionPolicy {
	if base == nil && over == nil {
		return nil
	}
	out := cloneExecution(base)
	if out == nil {
		out = map[string]ExecutionPolicy{}
	}
	for name, o := range over {
		b := out[name]
		out[name] = mergeExecutionPolicy(b, o)
	}
	return out
}

func mergeExecutionPolicy(base, over ExecutionPolicy) ExecutionPolicy {
	out := base
	if over.Concurrency != 0 {
		out.Concurrency = over.Concurrency
	}
	if over.QPS != 0 {
		out.QPS = over.QPS
	}
	if over.PPS != 0 {
		out.PPS = over.PPS
	}
	if over.Timeout != 0 {
		out.Timeout = over.Timeout
	}
	if over.Retry != 0 {
		out.Retry = over.Retry
	}
	if over.BatchSize != 0 {
		out.BatchSize = over.BatchSize
	}
	if over.Delay != 0 {
		out.Delay = over.Delay
	}
	return out
}

func mergeCapability(base, over CapabilityOptions) CapabilityOptions {
	out := base
	if len(over.Subdomain.Sources) > 0 {
		out.Subdomain.Sources = over.Subdomain.Sources
	}
	if len(over.Subdomain.ExcludeSources) > 0 {
		out.Subdomain.ExcludeSources = over.Subdomain.ExcludeSources
	}
	if over.Subdomain.Recursive {
		out.Subdomain.Recursive = true
	}
	if len(over.DNS.Resolvers) > 0 {
		out.DNS.Resolvers = over.DNS.Resolvers
	}
	if len(over.DNS.Types) > 0 {
		out.DNS.Types = over.DNS.Types
	}
	if over.DNS.DropWildcard {
		out.DNS.DropWildcard = true
	}
	if over.DNS.CDNCheck {
		out.DNS.CDNCheck = true
	}
	if over.Port.Ports != "" {
		out.Port.Ports = over.Port.Ports
	}
	if over.Port.TopPorts != "" {
		out.Port.TopPorts = over.Port.TopPorts
	}
	if over.Port.Mode != "" {
		out.Port.Mode = over.Port.Mode
	}
	if len(over.Port.ExcludeHosts) > 0 {
		out.Port.ExcludeHosts = over.Port.ExcludeHosts
	}
	if over.HTTP.TechDetect {
		out.HTTP.TechDetect = true
	}
	if over.HTTP.FollowRedirects {
		out.HTTP.FollowRedirects = true
	}
	if len(over.HTTP.Headers) > 0 {
		out.HTTP.Headers = over.HTTP.Headers
	}
	if over.HTTP.Proxy != "" {
		out.HTTP.Proxy = over.HTTP.Proxy
	}
	if over.HTTP.CDNDetect {
		out.HTTP.CDNDetect = true
	}
	if over.TLS.Mode != "" {
		out.TLS.Mode = over.TLS.Mode
	}
	if over.TLS.SNI != "" {
		out.TLS.SNI = over.TLS.SNI
	}
	if over.Crawl.Depth != 0 {
		out.Crawl.Depth = over.Crawl.Depth
	}
	if over.Crawl.RateLimit != 0 {
		out.Crawl.RateLimit = over.Crawl.RateLimit
	}
	if len(over.Crawl.OutOfScope) > 0 {
		out.Crawl.OutOfScope = over.Crawl.OutOfScope
	}
	if over.Crawl.JSExtract {
		out.Crawl.JSExtract = true
	}
	if over.Crawl.JSLuice {
		out.Crawl.JSLuice = true
	}
	if over.Crawl.AutomaticFormFill {
		out.Crawl.AutomaticFormFill = true
	}
	if over.Crawl.MaxPages > 0 {
		out.Crawl.MaxPages = over.Crawl.MaxPages
	}
	if over.Crawl.MaxResults > 0 {
		out.Crawl.MaxResults = over.Crawl.MaxResults
	}
	if over.Crawl.MaxBodyBytes > 0 {
		out.Crawl.MaxBodyBytes = over.Crawl.MaxBodyBytes
	}
	if len(over.Vuln.Tags) > 0 {
		out.Vuln.Tags = over.Vuln.Tags
	}
	if len(over.Vuln.Severities) > 0 {
		out.Vuln.Severities = over.Vuln.Severities
	}
	if len(over.Vuln.TemplateDirs) > 0 {
		out.Vuln.TemplateDirs = over.Vuln.TemplateDirs
	}
	if over.Bruteforce.Wordlist != "" {
		out.Bruteforce.Wordlist = over.Bruteforce.Wordlist
	}
	if over.Bruteforce.WordlistFile != "" {
		out.Bruteforce.WordlistFile = over.Bruteforce.WordlistFile
	}
	if over.Bruteforce.UseMassdns {
		out.Bruteforce.UseMassdns = true
	}
	return out
}

func mergeTarget(base, over TargetPolicy) TargetPolicy {
	out := base
	if over.ScopeEnforcement != "" {
		out.ScopeEnforcement = over.ScopeEnforcement
	}
	if over.MaxTargets != 0 {
		out.MaxTargets = over.MaxTargets
	}
	if over.ExpansionBudget.MaxTargets != 0 {
		out.ExpansionBudget.MaxTargets = over.ExpansionBudget.MaxTargets
	}
	if over.ExpansionBudget.MaxAddresses != 0 {
		out.ExpansionBudget.MaxAddresses = over.ExpansionBudget.MaxAddresses
	}
	if over.ExpansionBudget.MaxPrefixes != 0 {
		out.ExpansionBudget.MaxPrefixes = over.ExpansionBudget.MaxPrefixes
	}
	if len(over.Include) > 0 {
		out.Include = over.Include
	}
	if len(over.Exclude) > 0 {
		out.Exclude = over.Exclude
	}
	return out
}

func mergePipeline(base, over PipelineOptions) PipelineOptions {
	out := base
	if over.FeedbackMaxRounds != 0 {
		out.FeedbackMaxRounds = over.FeedbackMaxRounds
	}
	if over.FeedbackBudget != 0 {
		out.FeedbackBudget = over.FeedbackBudget
	}
	if over.PauseMode != "" {
		out.PauseMode = over.PauseMode
	}
	return out
}
