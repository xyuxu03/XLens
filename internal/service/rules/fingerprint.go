package rules

import (
	"context"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/core/fingerprint"
)

// FingerprintStore is the persistence contract for the rule library.
type FingerprintStore interface {
	ListFingerprintRules(ctx context.Context) ([]fingerprint.Rule, error)
	CreateFingerprintRule(ctx context.Context, rule *fingerprint.Rule) error
	UpdateFingerprintRule(ctx context.Context, rule *fingerprint.Rule) error
	DeleteFingerprintRules(ctx context.Context, ids []string) (int, error)
	BulkCreateFingerprintRules(ctx context.Context, rules []fingerprint.Rule) (int, error)
}

// FingerprintService manages custom fingerprint rules and serves the scanner's
// reduce-time matcher with an in-memory snapshot (no per-asset DB hits).
type FingerprintService struct {
	store   FingerprintStore
	mu      sync.RWMutex
	matcher *fingerprint.Matcher
}

func NewFingerprintService(store FingerprintStore) *FingerprintService {
	s := &FingerprintService{store: store}
	_ = s.Reload(context.Background())
	return s
}

// Reload refreshes the matcher snapshot from the store.
func (s *FingerprintService) Reload(ctx context.Context) error {
	rules, err := s.store.ListFingerprintRules(ctx)
	if err != nil {
		return err
	}
	matcher := fingerprint.NewMatcher(rules)
	s.mu.Lock()
	s.matcher = matcher
	s.mu.Unlock()
	return nil
}

func (s *FingerprintService) List(ctx context.Context) ([]fingerprint.Rule, error) {
	return s.store.ListFingerprintRules(ctx)
}

func (s *FingerprintService) Create(ctx context.Context, rule *fingerprint.Rule) error {
	now := time.Now().UTC()
	rule.CreatedAt, rule.UpdatedAt = now, now
	if err := s.store.CreateFingerprintRule(ctx, rule); err != nil {
		return err
	}
	return s.Reload(ctx)
}

func (s *FingerprintService) Update(ctx context.Context, rule *fingerprint.Rule) error {
	rule.UpdatedAt = time.Now().UTC()
	if err := s.store.UpdateFingerprintRule(ctx, rule); err != nil {
		return err
	}
	return s.Reload(ctx)
}

func (s *FingerprintService) Delete(ctx context.Context, ids []string) (int, error) {
	n, err := s.store.DeleteFingerprintRules(ctx, ids)
	if err != nil {
		return 0, err
	}
	return n, s.Reload(ctx)
}

// Import creates every rule in the batch (ARL JSON/YAML 导入); existing ids
// are skipped so re-importing the same file is idempotent.
func (s *FingerprintService) Import(ctx context.Context, rules []fingerprint.Rule) (int, error) {
	existing, err := s.store.ListFingerprintRules(ctx)
	if err != nil {
		return 0, err
	}
	seen := map[string]struct{}{}
	for _, r := range existing {
		seen[r.Name+"|"+r.Pattern] = struct{}{}
	}
	n := 0
	for i := range rules {
		r := rules[i]
		// Seeded rules carry deterministic ids (fp_builtin_*); operator
		// imports leave id empty and let the store assign one.
		if err := r.Validate(); err != nil {
			continue
		}
		if _, dup := seen[r.Name+"|"+r.Pattern]; dup {
			continue
		}
		r.CreatedAt, r.UpdatedAt = time.Now().UTC(), time.Now().UTC()
		if err := s.store.CreateFingerprintRule(ctx, &r); err != nil {
			continue
		}
		seen[r.Name+"|"+r.Pattern] = struct{}{}
		n++
	}
	return n, s.Reload(ctx)
}

// Seed bulk-inserts the embedded catalog on first boot and refreshes the
// matcher snapshot.
func (s *FingerprintService) Seed(ctx context.Context, rules []fingerprint.Rule) (int, error) {
	n, err := s.store.BulkCreateFingerprintRules(ctx, rules)
	if err != nil {
		return n, err
	}
	return n, s.Reload(ctx)
}

// Match evaluates the current snapshot against http_probe attributes; hits
// become technology assets in the reducer.
func (s *FingerprintService) Match(attrs map[string]any) []string {
	s.mu.RLock()
	matcher := s.matcher
	s.mu.RUnlock()
	if matcher == nil {
		return nil
	}
	return matcher.Match(attrs)
}
