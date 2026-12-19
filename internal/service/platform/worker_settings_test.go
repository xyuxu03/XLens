package platform_test

import (
	"context"
	"errors"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/platform"
)

// fakeResizer is the worker-plane seam under test. It records the full resize
// history so rollback assertions can see every intermediate value, and can be
// told to fail on demand.
type fakeResizer struct {
	slots   map[string]int
	failOn  map[string]error // capability -> error hit on ResizeSlots
	history []string         // "cap=n" for every accepted/attempted resize
	// when set, every rename consults this callback first (nil = allow).
	intercept func(capName string, n int) error
}

func newFakeResizer() *fakeResizer {
	slots := map[string]int{}
	for _, name := range pipeline.CapabilityNames() {
		slots[name] = 1
	}
	return &fakeResizer{slots: slots, failOn: map[string]error{}}
}

func (f *fakeResizer) ResizeSlots(capability string, n int) error {
	if err := f.failOn[capability]; err != nil {
		// A rollback move must not itself trip the flag, or restore() would
		// deadlock into failure cascades; the callback covers those cases.
		if f.intercept == nil {
			return err
		}
	}
	if f.intercept != nil {
		if err := f.intercept(capability, n); err != nil {
			return err
		}
	}
	f.slots[capability] = n
	f.history = append(f.history, capability+"="+itoa(n))
	return nil
}

func (f *fakeResizer) TargetSlots(capability string) (int, error) {
	if _, ok := f.slots[capability]; !ok {
		return 0, worker.ErrUnknownCapability
	}
	return f.slots[capability], nil
}

// Capabilities reports the capabilities the fake pool serves (the seeded
// registry set) in deterministic order.
func (f *fakeResizer) Capabilities() []string {
	out := make([]string, 0, len(f.slots))
	for name := range f.slots {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

// fakeSettings is a tiny SettingsStore with an injectable write error.
type fakeSettings struct {
	values  map[string]string
	failSet error
}

func (f *fakeSettings) GetSetting(ctx context.Context, key string) (string, bool, error) {
	v, ok := f.values[key]
	return v, ok, nil
}

func (f *fakeSettings) SetSetting(ctx context.Context, key, value string) error {
	if f.failSet != nil {
		return f.failSet
	}
	if f.values == nil {
		f.values = map[string]string{}
	}
	f.values[key] = value
	return nil
}

func (f *fakeSettings) DeleteSetting(ctx context.Context, key string) error {
	delete(f.values, key)
	return nil
}

// ensure the fakes satisfy their interfaces.
var (
	_ platform.SlotResizer   = (*fakeResizer)(nil)
	_ contract.SettingsStore = (*fakeSettings)(nil)
)

const testCap = "resolve"

func TestWorkerSettingsCurrentReflectsPoolState(t *testing.T) {
	resizer := newFakeResizer()
	resizer.slots[testCap] = 4
	svc := platform.NewWorkerSettingsService(resizer, nil)

	current, err := svc.Current(context.Background())
	require.NoError(t, err)
	require.Equal(t, 4, current.Capabilities[testCap])
	// every registered capability is reported, defaulting to 1
	for _, name := range pipeline.CapabilityNames() {
		require.Contains(t, current.Capabilities, name)
	}
	// no secrets/metadata beyond the capability map
	require.Len(t, current.Capabilities, len(pipeline.CapabilityNames()))
}

func TestWorkerSettingsUpdateHotResizes(t *testing.T) {
	store := &fakeSettings{}
	resizer := newFakeResizer()
	svc := platform.NewWorkerSettingsService(resizer, store)

	updated, err := svc.Update(context.Background(), platform.WorkerSettings{
		Capabilities: map[string]int{testCap: 8, "http_probe": 3},
	})
	require.NoError(t, err)
	require.Equal(t, 8, updated.Capabilities[testCap])
	require.Equal(t, 3, updated.Capabilities["http_probe"])
	// untouched capabilities keep the pool default
	require.Equal(t, 1, updated.Capabilities["port_scan"])
	require.Equal(t, 8, resizer.slots[testCap])
}

func TestWorkerSettingsZeroSlotsAndPersistReload(t *testing.T) {
	store := &fakeSettings{}
	resizer := newFakeResizer()
	svc := platform.NewWorkerSettingsService(resizer, store)

	_, err := svc.Update(context.Background(), platform.WorkerSettings{
		// Explicit 0: the capability gets NO workers (drain that lane).
		Capabilities: map[string]int{testCap: 0, "http_probe": 5},
	})
	require.NoError(t, err)
	require.Equal(t, 0, resizer.slots[testCap])

	// Persisted then reloaded on a FRESH service (the boot path): the plan
	// survives, including the explicit zero.
	fresh := platform.NewWorkerSettingsService(newFakeResizer(), store)
	loaded, err := fresh.Load(context.Background())
	require.NoError(t, err)
	require.Equal(t, 0, loaded.Capabilities[testCap])
	require.Equal(t, 5, loaded.Capabilities["http_probe"])
	// absent-from-plan capabilities stay at the default the caller set.
	require.Equal(t, 1, loaded.Capabilities["port_scan"])
}

func TestWorkerSettingsRejectsInvalidPlans(t *testing.T) {
	store := &fakeSettings{}
	resizer := newFakeResizer()
	svc := platform.NewWorkerSettingsService(resizer, store)

	for name, plan := range map[string]platform.WorkerSettings{
		"unknown capability": {Capabilities: map[string]int{"no-such-cap": 3}},
		"negative slots":     {Capabilities: map[string]int{testCap: -1}},
		"above max":          {Capabilities: map[string]int{testCap: worker.MaxSlotsPerCapability + 1}},
		"missing map":        {Capabilities: nil},
	} {
		t.Run(name, func(t *testing.T) {
			before := resizer.slots[testCap]
			_, err := svc.Update(context.Background(), plan)
			require.Error(t, err)
			require.True(t, contract.IsValidation(err), "transport-mappable error: %v", err)
			require.Equal(t, before, resizer.slots[testCap], "invalid plan must not resize anything")
		})
	}
	// nothing was persisted by the rejected requests
	_, ok := store.values["engine.workers"]
	require.False(t, ok)
}

// TestWorkerSettingsResizeFailureRollsBack: the second resize failing must
// rewind the first so the pool is left exactly where it started.
func TestWorkerSettingsResizeFailureRollsBack(t *testing.T) {
	store := &fakeSettings{}
	resizer := newFakeResizer()
	resizer.slots[testCap] = 2
	resizer.slots["http_probe"] = 2
	svc := platform.NewWorkerSettingsService(resizer, store)

	// fail the second capability alphabetically ("http_probe" after
	// "resolve"): "resolve" would already be resized when it blows up.
	boom := errors.New("pool exploded")
	resizer.failOn["http_probe"] = boom
	// the failOn flag must only trip the FORWARD resize, not the rollback —
	// clear it as soon as the failure is consumed.
	resizer.intercept = func(capName string, n int) error {
		if err := resizer.failOn[capName]; err != nil {
			delete(resizer.failOn, capName)
			return err
		}
		return nil
	}

	_, err := svc.Update(context.Background(), platform.WorkerSettings{
		Capabilities: map[string]int{testCap: 9, "http_probe": 9},
	})
	require.Error(t, err)
	require.Equal(t, 2, resizer.slots[testCap], "first resize must be rolled back")
	require.Equal(t, 2, resizer.slots["http_probe"], "failed resize must not stick")
	// nothing persisted
	_, ok := store.values["engine.workers"]
	require.False(t, ok)
}

// TestWorkerSettingsPersistFailureRollsBack: a store write error restores the
// live pool to the pre-update state and surfaces a clear error.
func TestWorkerSettingsPersistFailureRollsBack(t *testing.T) {
	store := &fakeSettings{failSet: errors.New("db write failed")}
	resizer := newFakeResizer()
	resizer.slots[testCap] = 3
	svc := platform.NewWorkerSettingsService(resizer, store)

	_, err := svc.Update(context.Background(), platform.WorkerSettings{
		Capabilities: map[string]int{testCap: 7},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "persist failed", "the error names the failure point")
	require.Contains(t, err.Error(), "restored", "the error tells the operator the pool was rewound")
	require.Equal(t, 3, resizer.slots[testCap], "live pool restored to the pre-update value")
}

func TestWorkerSettingsLoadSkipsAbsentAndRejectsCorrupt(t *testing.T) {
	// nothing stored → Load is a no-op keeping defaults
	svc := platform.NewWorkerSettingsService(newFakeResizer(), &fakeSettings{})
	loaded, err := svc.Load(context.Background())
	require.NoError(t, err)
	require.Empty(t, loaded.Capabilities, "no stored plan → Load returns the zero value (defaults stay in the pool)")

	// a corrupt stored row is reported as invalid, not silently applied
	store := &fakeSettings{values: map[string]string{"engine.workers": "{not json"}}
	svc = platform.NewWorkerSettingsService(newFakeResizer(), store)
	_, err = svc.Load(context.Background())
	require.Error(t, err)
	require.True(t, contract.IsValidation(err), "corrupt persisted plan maps to a 4xx-class message: %v", err)
}

func TestWorkerSettingsBuiltInProfiles(t *testing.T) {
	store := &fakeSettings{}
	resizer := newFakeResizer()
	svc := platform.NewWorkerSettingsService(resizer, store)

	view, err := svc.View(context.Background())
	require.NoError(t, err)
	require.Len(t, view.Profiles, 3)
	require.Equal(t, []string{"light", "standard", "performance"},
		[]string{view.Profiles[0].ID, view.Profiles[1].ID, view.Profiles[2].ID})
	require.Equal(t, []string{"轻量", "标准", "高性能"},
		[]string{view.Profiles[0].Title, view.Profiles[1].Title, view.Profiles[2].Title})
	require.Equal(t, "custom", view.Profile, "default fake pool (all 1) matches no tier")

	light, err := svc.ApplyProfile(context.Background(), "light")
	require.NoError(t, err)
	require.Equal(t, "light", light.Profile)
	require.Equal(t, 64, light.Capabilities["resolve"])
	require.Equal(t, 32, light.Capabilities["http_probe"])
	require.Equal(t, 64, resizer.slots["resolve"])
	require.Equal(t, 32, resizer.slots["http_probe"])
	require.NotEmpty(t, store.values["engine.workers"])

	standard, err := svc.ApplyProfile(context.Background(), "standard")
	require.NoError(t, err)
	require.Equal(t, "standard", standard.Profile)
	require.Equal(t, 128, standard.Capabilities["resolve"])
	require.Equal(t, 64, standard.Capabilities["http_probe"])

	performance, err := svc.ApplyProfile(context.Background(), "performance")
	require.NoError(t, err)
	require.Equal(t, "performance", performance.Profile)
	require.Equal(t, 256, performance.Capabilities["resolve"])
	require.Equal(t, 128, performance.Capabilities["http_probe"])

	_, err = svc.ApplyProfile(context.Background(), "unknown")
	require.Error(t, err)
	require.True(t, contract.IsValidation(err))

	// Persisted profile reloads with the same tier and match.
	freshResizer := newFakeResizer()
	fresh := platform.NewWorkerSettingsService(freshResizer, store)
	_, err = fresh.Load(context.Background())
	require.NoError(t, err)
	loaded, err := fresh.View(context.Background())
	require.NoError(t, err)
	require.Equal(t, "performance", loaded.Profile)
	require.Equal(t, 256, freshResizer.slots["resolve"])
}

func TestWorkerSettingsDefaultPlanRoundsTrip(t *testing.T) {
	// Setting every capability back to 1 persists an EMPTY map (all-default
	// is the canonical empty plan) and reloads identically.
	store := &fakeSettings{}
	resizer := newFakeResizer()
	svc := platform.NewWorkerSettingsService(resizer, store)

	_, err := svc.Update(context.Background(), platform.WorkerSettings{
		Capabilities: map[string]int{testCap: 6},
	})
	require.NoError(t, err)
	require.Equal(t, 6, resizer.slots[testCap])

	_, err = svc.Update(context.Background(), platform.WorkerSettings{
		Capabilities: map[string]int{testCap: 1},
	})
	require.NoError(t, err)
	require.Equal(t, 1, resizer.slots[testCap])

	fresh := platform.NewWorkerSettingsService(newFakeResizer(), store)
	loaded, err := fresh.Load(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, loaded.Capabilities[testCap])
}
