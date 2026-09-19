package capability

import (
	"context"
	"time"
)

type ResolveQuery struct {
	Names        []string
	Types        []string
	Resolvers    []string
	DropWildcard bool
	Concurrency  int
	Timeout      time.Duration
	CDNCheck     bool
}

type ResolveResult struct {
	Name     string
	IPs      []string
	CNAME    string
	PTRs     []string
	IsCDN    bool
	CDNName  string
	Wildcard bool
}

type DomainResolver interface {
	Resolve(ctx context.Context, q ResolveQuery, emit func(ResolveResult) error) error
	IsWildcard(ctx context.Context, domain string) (bool, error)
}
