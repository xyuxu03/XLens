package model

import (
	"context"
	"time"
)

// Proxy is one entry in the platform outbound-proxy pool (successor of the
// old single yaml proxy.url): named proxy endpoints managed from the console
// and stored in the DB. One entry may be the platform default; projects pick
// an entry via egress_policy.proxy_id ("" = platform default, "direct" =
// explicit direct egress).
type Proxy struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Scheme    string    `json:"scheme"`
	Enabled   bool      `json:"enabled"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ProxyStore persists the proxy pool. Implemented by the SQLite store and
// the in-memory test store.
type ProxyStore interface {
	CreateProxy(ctx context.Context, p *Proxy) error
	GetProxy(ctx context.Context, id string) (*Proxy, error)
	ListProxies(ctx context.Context) ([]*Proxy, error)
	UpdateProxy(ctx context.Context, p *Proxy) error
	DeleteProxy(ctx context.Context, id string) error
}
