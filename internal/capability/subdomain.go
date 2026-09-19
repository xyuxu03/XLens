package capability

import (
	"context"
	"time"
)

type SubdomainQuery struct {
	Domain  string
	Sources []string
	Timeout time.Duration
}

type Subdomain struct {
	Host   string
	Source string
}

type SubdomainEnumerator interface {
	Enumerate(ctx context.Context, q SubdomainQuery, emit func(Subdomain) error) error
}
