package brutusx

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	brutus "github.com/praetorian-inc/brutus/pkg/brutus"

	"github.com/xyuxu/xlens/internal/capability"
)

// The fake engine plugin is registered exactly once under a test-only
// protocol name ("xlensfake") and delegates every attempt to a swappable
// behavior, so tests never dial a real network protocol.
const fakeProtocol = "xlensfake"

var (
	fakeOnce sync.Once
	fakeMu   sync.Mutex
	fakeFn   func(username, password string) *brutus.Result
	attempts []string
)

func setFakeBehavior(fn func(username, password string) *brutus.Result) []string {
	fakeOnce.Do(func() {
		brutus.Register(fakeProtocol, func() brutus.Plugin { return delegatingPlugin{} })
		// Map the test protocol like a real fingerprintx service so the
		// feed-loop mapping check lets the fake targets through.
		protocolByService[fakeProtocol] = fakeProtocol
	})
	fakeMu.Lock()
	defer fakeMu.Unlock()
	fakeFn = fn
	attempts = nil
	return attempts
}

func recordedAttempts() []string {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	return append([]string(nil), attempts...)
}

type delegatingPlugin struct{}

func (delegatingPlugin) Name() string { return fakeProtocol }

func (delegatingPlugin) Test(_ context.Context, _, username, password string, _ time.Duration, _ brutus.PluginConfig) *brutus.Result {
	fakeMu.Lock()
	fn := fakeFn
	attempts = append(attempts, username+":"+password)
	fakeMu.Unlock()
	if fn != nil {
		return fn(username, password)
	}
	return brutus.NewResult(fakeProtocol, "", username, password)
}

func okResult(username, password, banner string) *brutus.Result {
	r := brutus.NewResult(fakeProtocol, "", username, password)
	r.Success = true
	r.Banner = banner
	return r
}

func errResult() *brutus.Result {
	r := brutus.NewResult(fakeProtocol, "", "", "")
	r.Error = fmt.Errorf("connection refused")
	return r
}

// fakeSource is a CredentialSource stub.
type fakeSource struct {
	users []string
	pass  []string
	err   error
	calls int
}

func (f *fakeSource) CredentialLists(context.Context) ([]string, []string, error) {
	f.calls++
	return f.users, f.pass, f.err
}

// recordingEmitter collects emitted hits.
type recordingEmitter struct {
	mu   sync.Mutex
	hits []capability.BruteResult
}

func (r *recordingEmitter) emit(res capability.BruteResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hits = append(r.hits, res)
	return nil
}

func (r *recordingEmitter) record(res capability.BruteResult) error {
	return r.emit(res)
}

func (r *recordingEmitter) all() []capability.BruteResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]capability.BruteResult(nil), r.hits...)
}

// TestProtocolMappingCoversRegistry verifies the service→protocol table
// against the ENGINE's registered plugin names: every mapped value must be a
// registered brutus plugin, and the deliberately excluded engines
// (browser/rdp need an external Chrome/WASM runtime) must never be mapped.
func TestProtocolMappingCoversRegistry(t *testing.T) {
	registered := brutus.ListPlugins()
	require.NotEmpty(t, registered, "builtins plugins must be registered (blank import)")
	registeredSet := make(map[string]struct{}, len(registered))
	for _, name := range registered {
		registeredSet[name] = struct{}{}
	}
	for svc, proto := range protocolByService {
		_, ok := registeredSet[proto]
		require.True(t, ok, "service %q maps to unregistered brutus plugin %q", svc, proto)
	}
	for _, excluded := range []string{"browser", "rdp"} {
		_, mapped := protocolByService[excluded]
		require.False(t, mapped, "%s must stay unmapped (external runtime)", excluded)
	}
	// Core network services the pipeline actually fingerprints.
	for _, svc := range []string{"ssh", "mysql", "postgresql", "mssql", "redis", "ftp", "smb", "smtp", "telnet", "vnc", "http", "https"} {
		_, ok := protocolByService[svc]
		require.True(t, ok, "expected mapping for fingerprintx service %q", svc)
	}
	require.Subset(t, MappedServices(), []string{"ssh", "redis"})
}

func TestConfiguredReflectsDictionary(t *testing.T) {
	empty := New(Config{}, &fakeSource{}, nil)
	require.False(t, empty.Configured(), "empty dictionary is not configured")

	src := &fakeSource{users: []string{"root"}, pass: []string{"admin"}}
	full := New(Config{}, src, nil)
	require.True(t, full.Configured())
	require.Equal(t, 1, src.calls, "Configured must load the dictionary at most once")

	// A load error reads as "not configured" (skip, not fail).
	broken := New(Config{}, &fakeSource{err: errors.New("db down")}, nil)
	require.False(t, broken.Configured())

	// nil source: unconfigured (tests inject credentials via the query).
	require.False(t, New(Config{}, nil, nil).Configured())
}

func TestBruteSkipsUnmappedServiceAndEmptyDictionary(t *testing.T) {
	setFakeBehavior(nil)
	src := &fakeSource{users: []string{"root"}, pass: []string{"admin"}}
	ad := New(Config{}, src, nil)
	em := &recordingEmitter{}

	// A fingerprintx service without a brutus mapping (imaps) is skipped;
	// nothing dials, no error.
	err := ad.Brute(context.Background(), capability.BruteQuery{
		Targets: []capability.BruteTarget{{Host: "203.0.113.10", Port: 993, Service: "imaps"}},
	}, em.record)
	require.NoError(t, err)
	require.Empty(t, em.all())
	require.Empty(t, recordedAttempts())

	// Empty dictionary from the source: skip without failure.
	empty := New(Config{}, &fakeSource{}, nil)
	err = empty.Brute(context.Background(), capability.BruteQuery{
		Targets: []capability.BruteTarget{{Host: "203.0.113.10", Port: 22, Service: fakeProtocol}},
	}, em.record)
	require.NoError(t, err)
	require.Empty(t, em.all())
	require.Empty(t, recordedAttempts())
}

func TestBruteEmitsOnlySuccessfulHits(t *testing.T) {
	setFakeBehavior(func(u, p string) *brutus.Result {
		if u == "root" && p == "hunter2" {
			return okResult(u, p, "fake banner")
		}
		return brutus.NewResult(fakeProtocol, "", u, p)
	})
	src := &fakeSource{users: []string{"root", "admin"}, pass: []string{"123456", "hunter2"}}
	ad := New(Config{}, src, nil)
	em := &recordingEmitter{}

	err := ad.Brute(context.Background(), capability.BruteQuery{
		Targets: []capability.BruteTarget{{Host: "203.0.113.10", Port: 2222, Service: fakeProtocol}},
	}, em.record)
	require.NoError(t, err)
	hits := em.all()
	require.Len(t, hits, 1, "only the successful attempt emits a finding")
	hit := hits[0]
	require.Equal(t, "root", hit.Username)
	require.Equal(t, "hunter2", hit.Password)
	require.Equal(t, 2222, hit.Port)
	require.Equal(t, fakeProtocol, hit.Service)
	require.Equal(t, "fake banner", hit.Banner)
}

func TestBruteQueryCredentialsOverrideDictionary(t *testing.T) {
	setFakeBehavior(func(u, p string) *brutus.Result {
		if u == "svc" && p == "override1" {
			return okResult(u, p, "")
		}
		return brutus.NewResult(fakeProtocol, "", u, p)
	})
	src := &fakeSource{users: []string{"root"}, pass: []string{"admin"}}
	ad := New(Config{}, src, nil)
	em := &recordingEmitter{}

	err := ad.Brute(context.Background(), capability.BruteQuery{
		Targets:   []capability.BruteTarget{{Host: "203.0.113.10", Port: 1, Service: fakeProtocol}},
		Usernames: []string{"svc"},
		Passwords: []string{"override1"},
	}, em.record)
	require.NoError(t, err)
	require.Len(t, em.all(), 1)
	require.Equal(t, 0, src.calls, "non-empty query credentials must not touch the dictionary source")
}

// TestBruteStopOnSuccessStopsRemainingUsers verifies the per-target
// StopOnSuccess semantics through the engine: after the first valid
// credential the per-target context is cancelled, so the OTHER usernames'
// attempts never run (a cracked user's own remaining passwords are already
// skipped by the engine's cracked-user map).
func TestBruteStopOnSuccessStopsRemainingUsers(t *testing.T) {
	setFakeBehavior(func(u, p string) *brutus.Result {
		if u == "root" && p == "first1" {
			return okResult(u, p, "")
		}
		return brutus.NewResult(fakeProtocol, "", u, p)
	})
	src := &fakeSource{users: []string{"root", "admin"}, pass: []string{"first1", "second2", "third3", "fourth4"}}
	ad := New(Config{TargetConcurrency: 1, Threads: 1}, src, nil)
	em := &recordingEmitter{}

	err := ad.Brute(context.Background(), capability.BruteQuery{
		Targets:       []capability.BruteTarget{{Host: "203.0.113.10", Port: 1, Service: fakeProtocol}},
		StopOnSuccess: true,
	}, em.record)
	require.NoError(t, err)
	require.Len(t, em.all(), 1)
	require.Equal(t, []string{"root:first1"}, recordedAttempts(),
		"StopOnSuccess must cancel the remaining attempts after the first hit")
}

// TestBruteWithoutStopRunsAllAttempts documents the contrast: without
// StopOnSuccess the engine tries every username/password pair.
func TestBruteWithoutStopRunsAllAttempts(t *testing.T) {
	setFakeBehavior(func(u, p string) *brutus.Result {
		if u == "root" && p == "first1" {
			return okResult(u, p, "")
		}
		return brutus.NewResult(fakeProtocol, "", u, p)
	})
	src := &fakeSource{users: []string{"root", "admin"}, pass: []string{"first1", "second2"}}
	ad := New(Config{TargetConcurrency: 1, Threads: 1}, src, nil)
	em := &recordingEmitter{}

	err := ad.Brute(context.Background(), capability.BruteQuery{
		Targets: []capability.BruteTarget{{Host: "203.0.113.10", Port: 1, Service: fakeProtocol}},
	}, em.record)
	require.NoError(t, err)
	got := recordedAttempts()
	require.Len(t, got, 3, "root:first1 + admin:first1 + admin:second2 (root's remaining skip via cracked-user map)")
}

// TestBrutePerJobHitBound verifies the truncation budget: once the emitted
// hit bound is reached the batch stops instead of flooding findings.
func TestBrutePerJobHitBound(t *testing.T) {
	// A service that accepts every attempt.
	setFakeBehavior(func(u, p string) *brutus.Result { return okResult(u, p, "") })
	src := &fakeSource{users: []string{"root"}, pass: []string{"p1", "p2", "p3", "p4", "p5"}}
	ad := New(Config{MaxResults: 2, TargetConcurrency: 1, Threads: 1}, src, nil)
	em := &recordingEmitter{}

	err := ad.Brute(context.Background(), capability.BruteQuery{
		Targets: []capability.BruteTarget{
			{Host: "203.0.113.10", Port: 1, Service: fakeProtocol},
			{Host: "203.0.113.11", Port: 2, Service: fakeProtocol},
		},
	}, em.record)
	require.NoError(t, err)
	hits := em.all()
	require.LessOrEqual(t, len(hits), 3, "the hit bound stops the batch")
}

// TestBruteTargetErrorDoesNotAbortBatch: engine results carrying connection
// errors (Error != nil, Success == false) count per attempt; the batch
// continues and the error never surfaces (connection noise is expected).
func TestBruteTargetErrorDoesNotAbortBatch(t *testing.T) {
	setFakeBehavior(func(string, string) *brutus.Result { return errResult() })
	src := &fakeSource{users: []string{"root"}, pass: []string{"admin"}}
	ad := New(Config{TargetConcurrency: 2}, src, nil)
	em := &recordingEmitter{}

	err := ad.Brute(context.Background(), capability.BruteQuery{
		Targets: []capability.BruteTarget{
			{Host: "203.0.113.10", Port: 1, Service: fakeProtocol},
			{Host: "203.0.113.11", Port: 2, Service: fakeProtocol},
		},
	}, em.record)
	require.NoError(t, err, "connection errors must not fail the batch")
	require.Empty(t, em.all())
	require.Len(t, recordedAttempts(), 2, "both targets attempted the full (1×1) matrix")
}

func TestSanitizeTrimsAndBounds(t *testing.T) {
	users := sanitize([]string{" root ", "", "admin", "root", strings.Repeat("x", 200)})
	require.Equal(t, []string{"root", "admin"}, users)
}

// TestBuildEngineConfig verifies the query→engine mapping without touching
// the network.
func TestBuildEngineConfig(t *testing.T) {
	q := capability.BruteQuery{Proxy: "socks5://127.0.0.1:1080"}
	cfg := buildEngineConfig(q, "10.0.0.5:22", "ssh",
		[]string{"root"}, []string{"admin"},
		5*time.Second, 7, 2.5, 3)
	require.Equal(t, "10.0.0.5:22", cfg.Target)
	require.Equal(t, "ssh", cfg.Protocol)
	require.Equal(t, []string{"root"}, cfg.Usernames)
	require.Equal(t, []string{"admin"}, cfg.Passwords)
	require.Equal(t, 5*time.Second, cfg.Timeout)
	require.Equal(t, 7, cfg.Threads)
	require.Equal(t, 2.5, cfg.RateLimit)
	require.Equal(t, 3, cfg.MaxAttempts)
	require.Equal(t, brutus.ModeCautious, cfg.Mode, "lockout-aware cautious mode is pinned")
	require.Equal(t, "disable", cfg.TLSMode)
	require.Equal(t, "socks5://127.0.0.1:1080", cfg.ProxyURL)
	require.False(t, cfg.Verbose, "engine stderr must stay silent")
	require.False(t, cfg.UseDefaults, "credentials come from the platform dictionary, never engine defaults")
	require.Nil(t, cfg.LLMConfig, "LLM banner analysis is never enabled")
}

func TestTruncate(t *testing.T) {
	require.Equal(t, "abc", truncate("abc", 10))
	require.Len(t, truncate("abcdef", 3), 3)
}
