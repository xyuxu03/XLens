package service

import (
	"context"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/core/cdn"
)

// CDNStore is the persistence contract for custom CDN rules.
type CDNStore interface {
	ListCDNRules(ctx context.Context) ([]cdn.Rule, error)
	GetCDNRule(ctx context.Context, id string) (*cdn.Rule, error)
	CreateCDNRule(ctx context.Context, rule *cdn.Rule) error
	UpdateCDNRule(ctx context.Context, rule *cdn.Rule) error
	DeleteCDNRules(ctx context.Context, ids []string) (int, error)
}

// CDNService manages custom CDN rules and serves scanners from an immutable
// in-memory matcher snapshot, avoiding database access per DNS/HTTP result.
type CDNService struct {
	store CDNStore
	mu    sync.RWMutex
	match *cdn.Matcher
}

func NewCDNService(store CDNStore) *CDNService {
	s := &CDNService{store: store, match: cdn.NewMatcher(nil)}
	_ = s.Reload(context.Background())
	return s
}

// Reload atomically replaces the matcher snapshot from the store.
func (s *CDNService) Reload(ctx context.Context) error {
	rules, err := s.store.ListCDNRules(ctx)
	if err != nil {
		return err
	}
	matcher := cdn.NewMatcher(rules)
	s.mu.Lock()
	s.match = matcher
	s.mu.Unlock()
	return nil
}

func (s *CDNService) List(ctx context.Context) ([]cdn.Rule, error) {
	return s.store.ListCDNRules(ctx)
}

func (s *CDNService) Get(ctx context.Context, id string) (*cdn.Rule, error) {
	return s.store.GetCDNRule(ctx, id)
}

func (s *CDNService) Create(ctx context.Context, rule *cdn.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	now := time.Now().UTC()
	rule.CreatedAt, rule.UpdatedAt = now, now
	if err := s.store.CreateCDNRule(ctx, rule); err != nil {
		return err
	}
	return s.Reload(ctx)
}

func (s *CDNService) Update(ctx context.Context, rule *cdn.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	rule.UpdatedAt = time.Now().UTC()
	if err := s.store.UpdateCDNRule(ctx, rule); err != nil {
		return err
	}
	return s.Reload(ctx)
}

// Delete removes all existing ids and refreshes the matcher once.
func (s *CDNService) Delete(ctx context.Context, ids []string) (int, error) {
	n, err := s.store.DeleteCDNRules(ctx, ids)
	if err != nil {
		return 0, err
	}
	return n, s.Reload(ctx)
}

// Match evaluates the current immutable snapshot. It can be injected directly
// into reduce.SetCDNMatcher or an adapter's SetMatcher hook.
func (s *CDNService) Match(ips, cnames []string) (string, bool) {
	s.mu.RLock()
	matcher := s.match
	s.mu.RUnlock()
	return matcher.Match(ips, cnames)
}
