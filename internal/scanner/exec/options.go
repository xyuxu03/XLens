package exec

import (
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// Query builders translate XLens policy (per-capability ExecutionPolicy +
// strongly typed CapabilityOptions) into capability query structs. This is the
// intra-job mapping; inter-job parallelism (worker slots) lives in the worker
// pool. PD CLI parameters never cross this boundary (architecture §7, §12.1).

// ResolveQuery builds the resolve capability query.
func ResolveQuery(e policy.ExecutionPolicy, o policy.DNSOptions) capability.ResolveQuery {
	q := capability.ResolveQuery{
		Types:        o.Types,
		Resolvers:    o.Resolvers,
		DropWildcard: o.DropWildcard,
		CDNCheck:     o.CDNCheck,
		Concurrency:  e.Concurrency,
		Timeout:      e.Timeout,
	}
	return q
}

// SubdomainQuery builds the subdomain capability query.
func SubdomainQuery(e policy.ExecutionPolicy, o policy.SubdomainOptions) capability.SubdomainQuery {
	return capability.SubdomainQuery{
		Sources: o.Sources,
		Timeout: e.Timeout,
	}
}

// PortQuery builds the port_scan capability query.
func PortQuery(e policy.ExecutionPolicy, o policy.PortOptions) capability.PortScanQuery {
	return capability.PortScanQuery{
		Ports:    o.Ports,
		TopPorts: o.TopPorts,
		Mode:     o.Mode,
		Rate:     e.PPS,
		Timeout:  e.Timeout,
	}
}

// HTTPQuery builds the http_probe capability query.
func HTTPQuery(e policy.ExecutionPolicy, o policy.HTTPOptions) capability.ProbeQuery {
	return capability.ProbeQuery{
		FollowRedirects: o.FollowRedirects,
		TechDetect:      o.TechDetect,
		CDNDetect:       o.CDNDetect,
		Timeout:         e.Timeout,
		Threads:         e.Concurrency,
	}
}

// TLSQuery builds the tls_inspect capability query.
func TLSQuery(e policy.ExecutionPolicy, o policy.TLSOptions) capability.TLSQuery {
	return capability.TLSQuery{
		Mode:        o.Mode,
		SNI:         o.SNI,
		Timeout:     e.Timeout,
		Concurrency: e.Concurrency,
	}
}
