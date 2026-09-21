package capability

import (
	"context"
	"time"
)

type SubdomainQuery struct {
	Domain  string
	Sources []string
	Timeout time.Duration
	// Proxy routes passive-source HTTP API traffic through an outbound proxy
	// (ADR 0008; http scheme only — see the adapter matrix).
	Proxy string
}

type Subdomain struct {
	Host   string
	Source string
}

type SubdomainEnumerator interface {
	Enumerate(ctx context.Context, q SubdomainQuery, emit func(Subdomain) error) error
}
