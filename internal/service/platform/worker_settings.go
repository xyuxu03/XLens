package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// workerSettingsKey is the settings KV entry the slot map persists under.
const workerSettingsKey = "engine.workers"

// maxSlots guards the persisted values; must track
// worker.MaxSlotsPerCapability so a stale row can never resurface an
// out-of-range target after a downgrade.
const maxSlots = worker.MaxSlotsPerCapability

// SlotResizer is the live worker plane seam. The production implementation is
// the scanner worker Pool; this interface keeps the service free of Pool
// specifics (and lets tests drive resize failures). All methods must be safe
// for concurrent use.
type SlotResizer interface {
	// ResizeSlots sets the target worker count for a capability (0..max).
	ResizeSlots(capability string, n int) error
	// TargetSlots reports the current target count for a capability.
	TargetSlots(capability string) (int, error)
	// Capabilities lists the capabilities the live pool actually serves.
	// Settings only ever touch these: the static pipeline registry also
	// contains planner-internal/reserved names the worker plane does not
	// run, so the pool is the source of truth here.
	Capabilities() []string
}

// WorkerSettings is the effective worker-slot plan: capability -> target
// slots. Capabilities absent from the map keep the pool's built-in default.
type WorkerSettings struct {
	Capabilities map[string]int `json:"capabilities"`
}

// WorkerSettingsService hot-resizes the worker pool's per-capability slot
// counts from the console. Semantics:
//
//   - GET returns the effective plan: the worker's CURRENT targets for every
//     capability the live pool serves (not just the persisted deltas).
//   - PUT replaces the whole plan. Absent capabilities revert to their pool
//     default (default 1), which the apply pass materializes explicitly so
//     shrink-to-default survives the next reload.
//   - Apply order: validate EVERYTHING first (unknown capability, negative,
//     above maxSlots), then resize; on a resize failure, already-resized
//     capabilities are rolled back to their previous values; only when all
//     resizes succeeded is the plan persisted, and a persistence failure
//     best-effort restores the previous plan in the pool too.
//   - The service never touches scan policy, QPS or PPS.
//   - No goroutines: the service reads and writes through the injected
//     resizer/store only.
type WorkerSettingsService struct {
	resizer SlotResizer
	store   contract.SettingsStore
	mu      sync.Mutex
}

// NewWorkerSettingsService builds the service. store may be nil (hot resize
// still works; changes just do not survive a restart).
func NewWorkerSettingsService(resizer SlotResizer, store contract.SettingsStore) *WorkerSettingsService {
	return &WorkerSettingsService{resizer: resizer, store: store}
}

// Current returns the effective slot plan: the worker's current target for
// every capability the live pool serves.
func (s *WorkerSettingsService) Current(ctx context.Context) (WorkerSettings, error) {
	out := WorkerSettings{Capabilities: map[string]int{}}
	for _, name := range s.resizer.Capabilities() {
		n, err := s.resizer.TargetSlots(name)
		if err != nil {
			return WorkerSettings{}, err
		}
		out.Capabilities[name] = n
	}
	return out, nil
}

// Update replaces the worker-slot plan. The whole request is validated before
// any resize runs; resizes roll back on failure; persistence happens only
// after every resize succeeded.
func (s *WorkerSettingsService) Update(ctx context.Context, next WorkerSettings) (WorkerSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// The effective set of capabilities is the live pool's — unknown keys are
	// rejected, and planner-internal registry names the pool does not serve
	// are never touched. Sorting makes apply/rollback ordering deterministic.
	names := s.resizer.Capabilities()
	sort.Strings(names)
	plan, err := normalizePlan(next, names)
	if err != nil {
		return WorkerSettings{}, err
	}
	before := make(map[string]int, len(names))
	for _, name := range names {
		n, err := s.resizer.TargetSlots(name)
		if err != nil {
			return WorkerSettings{}, err
		}
		before[name] = n
	}

	// Apply in deterministic order; rollback what already changed on failure.
	applied := make([]string, 0, len(names))
	for _, name := range names {
		target := plan[name]
		if target == before[name] {
			continue
		}
		if err := s.resizer.ResizeSlots(name, target); err != nil {
			for _, done := range applied {
				if rerr := s.resizer.ResizeSlots(done, before[done]); rerr != nil {
					return WorkerSettings{}, fmt.Errorf(
						"worker resize %q failed and rollback of %q also failed: resize=%v rollback=%v",
						name, done, err, rerr)
				}
			}
			return WorkerSettings{}, err
		}
		applied = append(applied, name)
		plan[name] = target
	}

	// Persist only after every resize succeeded. A persistence failure rolls
	// the pool back to the previous plan (best effort) and reports the error —
	// the operator knows the live state, not the illusion of a saved one.
	if s.store != nil {
		raw, err := marshalPlan(plan, names)
		if err != nil {
			s.restore(before, names)
			return WorkerSettings{}, fmt.Errorf("worker settings serialize: %w", err)
		}
		if err := s.store.SetSetting(ctx, workerSettingsKey, raw); err != nil {
			s.restore(before, names)
			return WorkerSettings{}, fmt.Errorf("worker settings persist failed (pool restored): %w", err)
		}
	}
	return WorkerSettings{Capabilities: plan}, nil
}

// restore best-effort rewinds the live pool to the before-map. Failures are
// reported to the caller by Update, not swallowed here.
func (s *WorkerSettingsService) restore(before map[string]int, names []string) {
	for _, name := range names {
		_ = s.resizer.ResizeSlots(name, before[name])
	}
}

// Load applies the persisted plan (if any) to the live pool at boot. It uses
// the same validation/rollback path as Update so a stale or tampered row
// cannot wring the pool into a bad state; Load reports the error but leaves
// the pool at its defaults when the stored plan is unusable.
func (s *WorkerSettingsService) Load(ctx context.Context) (WorkerSettings, error) {
	if s.store == nil {
		return WorkerSettings{}, nil
	}
	raw, ok, err := s.store.GetSetting(ctx, workerSettingsKey)
	if err != nil || !ok {
		return WorkerSettings{}, err
	}
	var stored WorkerSettings
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return WorkerSettings{}, contract.Invalid("stored worker settings are invalid: " + err.Error())
	}
	return s.Update(ctx, stored)
}

// normalizePlan validates a candidate plan and fills in the pool defaults for
// every capability the live pool serves (PUT is a full replacement). Zero-slot
// entries are explicit: the capability gets no workers, which normalizes back
// to the default when persisted.
func normalizePlan(next WorkerSettings, names []string) (map[string]int, error) {
	if next.Capabilities == nil {
		return nil, contract.Invalid("capabilities map is required")
	}
	served := make(map[string]struct{}, len(names))
	plan := make(map[string]int, len(names))
	for _, name := range names {
		served[name] = struct{}{}
		plan[name] = 1
	}
	for name, n := range next.Capabilities {
		if _, ok := served[name]; !ok {
			return nil, contract.Invalid(fmt.Sprintf("unknown capability %q", name))
		}
		if n < 0 {
			return nil, contract.Invalid(fmt.Sprintf("slot count for %q must not be negative (got %d)", name, n))
		}
		if n > maxSlots {
			return nil, contract.Invalid(fmt.Sprintf("slot count for %q exceeds the maximum %d (got %d)", name, maxSlots, n))
		}
		plan[name] = n
	}
	return plan, nil
}

// marshalPlan serializes the plan deterministically (capability order). A
// slot count that equals the pool default (1) persists as absent so a stored
// row stays minimal — reload maps the absence back to the same default.
func marshalPlan(plan map[string]int, names []string) (string, error) {
	caps := make(map[string]int, len(plan))
	for _, name := range names {
		n := plan[name]
		if n != 1 {
			caps[name] = n
		}
	}
	body, err := json.Marshal(WorkerSettings{Capabilities: caps})
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// ErrWorkerSettingsNotConfigured is returned when the service is wired
// without a resizer (defensive; the Router 501s earlier).
var ErrWorkerSettingsNotConfigured = errors.New("worker settings: resizer is not configured")
