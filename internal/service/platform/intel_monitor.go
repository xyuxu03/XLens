package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/cronexpr"
	"github.com/xyuxu/xlens/internal/enrich/cve"
	"github.com/xyuxu/xlens/internal/enrich/github"
	"github.com/xyuxu/xlens/internal/enrich/monitor"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// IntelMonitorService runs cron-scheduled GitHub/CVE searches, persists new
// hits (deduplicated by fingerprint) and keeps a run history — the ARL
// "GitHub 监控 / CVE 监控" model.
type IntelMonitorService struct {
	store  monitor.Store
	github *github.Client
	cve    *cve.Client
	log    *slog.Logger
	now    func() time.Time

	mu      sync.Mutex
	running map[string]context.CancelFunc
	notify  func(context.Context, *monitor.Monitor, []*monitor.Result)
}

func NewIntelMonitorService(store monitor.Store, gh *github.Client, cv *cve.Client, log *slog.Logger) *IntelMonitorService {
	if log == nil {
		log = slog.Default()
	}
	return &IntelMonitorService{store: store, github: gh, cve: cv, log: log, now: time.Now, running: map[string]context.CancelFunc{}}
}

func (s *IntelMonitorService) WithClock(now func() time.Time) *IntelMonitorService {
	s.now = now
	return s
}

// WithNotify injects the new-findings notifier (webhook / IM channels).
func (s *IntelMonitorService) WithNotify(fn func(context.Context, *monitor.Monitor, []*monitor.Result)) *IntelMonitorService {
	s.notify = fn
	return s
}

type IntelMonitorRequest struct {
	Name    string       `json:"name"`
	Kind    monitor.Kind `json:"kind"`
	Query   string       `json:"query"`
	Cron    string       `json:"cron"`
	Enabled *bool        `json:"enabled,omitempty"`
}

type IntelMonitorView struct {
	Monitor *monitor.Monitor  `json:"monitor"`
	Results []*monitor.Result `json:"results,omitempty"`
	Runs    []*monitor.Run    `json:"runs,omitempty"`
}

func (s *IntelMonitorService) Create(ctx context.Context, req IntelMonitorRequest) (*monitor.Monitor, error) {
	m, err := s.normalize(req, nil)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	m.ID = "im_" + uuid.NewString()
	m.CreatedAt = now
	m.UpdatedAt = now
	m.NextRunAt = nextRun(m.Cron, now)
	if err := s.store.CreateMonitor(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *IntelMonitorService) normalize(req IntelMonitorRequest, cur *monitor.Monitor) (*monitor.Monitor, error) {
	m := &monitor.Monitor{}
	if cur != nil {
		*m = *cur
	}
	if name := strings.TrimSpace(req.Name); name != "" {
		m.Name = name
	}
	if m.Name == "" {
		m.Name = strings.TrimSpace(req.Query)
	}
	if req.Kind != "" {
		if !req.Kind.Valid() {
			return nil, contract.Invalid("kind must be github or cve")
		}
		m.Kind = req.Kind
	}
	if m.Kind == "" {
		m.Kind = monitor.KindGitHub
	}
	if q := strings.TrimSpace(req.Query); q != "" {
		m.Query = q
	}
	if m.Query == "" {
		return nil, contract.Invalid("query is required")
	}
	if cron := strings.TrimSpace(req.Cron); cron != "" {
		if _, err := cronexpr.Parse(cron); err != nil {
			return nil, contract.Invalid("invalid cron: " + err.Error())
		}
		m.Cron = cron
	}
	if m.Cron == "" {
		m.Cron = "0 3 * * *"
	}
	if req.Enabled != nil {
		m.Enabled = *req.Enabled
	} else if cur == nil {
		m.Enabled = true
	}
	return m, nil
}

func nextRun(cron string, now time.Time) *time.Time {
	sch, err := cronexpr.Parse(cron)
	if err != nil {
		return nil
	}
	next := sch.Next(now)
	if next.IsZero() {
		return nil
	}
	return &next
}

func (s *IntelMonitorService) List(ctx context.Context) ([]*monitor.Monitor, error) {
	return s.store.ListMonitors(ctx)
}

func (s *IntelMonitorService) Get(ctx context.Context, id string) (*monitor.Monitor, error) {
	return s.store.GetMonitor(ctx, id)
}

func (s *IntelMonitorService) Update(ctx context.Context, id string, req IntelMonitorRequest) (*monitor.Monitor, error) {
	cur, err := s.store.GetMonitor(ctx, id)
	if err != nil {
		return nil, contract.NotFound("monitor not found")
	}
	m, err := s.normalize(req, cur)
	if err != nil {
		return nil, err
	}
	m.UpdatedAt = s.now().UTC()
	m.NextRunAt = nextRun(m.Cron, m.UpdatedAt)
	if err := s.store.UpdateMonitor(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *IntelMonitorService) SetEnabled(ctx context.Context, id string, enabled bool) (*monitor.Monitor, error) {
	cur, err := s.store.GetMonitor(ctx, id)
	if err != nil {
		return nil, contract.NotFound("monitor not found")
	}
	cur.Enabled = enabled
	cur.UpdatedAt = s.now().UTC()
	if enabled {
		cur.NextRunAt = nextRun(cur.Cron, cur.UpdatedAt)
	}
	if err := s.store.UpdateMonitor(ctx, cur); err != nil {
		return nil, err
	}
	return cur, nil
}

func (s *IntelMonitorService) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	if cancel := s.running[id]; cancel != nil {
		cancel()
	}
	s.mu.Unlock()
	return s.store.DeleteMonitor(ctx, id)
}

func (s *IntelMonitorService) RunNow(ctx context.Context, id string) (*monitor.Run, error) {
	m, err := s.store.GetMonitor(ctx, id)
	if err != nil {
		return nil, contract.NotFound("monitor not found")
	}
	return s.execute(ctx, m)
}

func (s *IntelMonitorService) Results(ctx context.Context, id string) (*IntelMonitorView, error) {
	m, err := s.store.GetMonitor(ctx, id)
	if err != nil {
		return nil, contract.NotFound("monitor not found")
	}
	results, err := s.store.ListResults(ctx, id, 500)
	if err != nil {
		return nil, err
	}
	runs, err := s.store.ListMonitorRuns(ctx, id, 50)
	if err != nil {
		return nil, err
	}
	return &IntelMonitorView{Monitor: m, Results: results, Runs: runs}, nil
}

// Run is the scheduler loop. Due monitors run sequentially to keep API usage
// predictable; each tick is bounded by the search client timeout.
func (s *IntelMonitorService) Run(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	s.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}

func (s *IntelMonitorService) tick(ctx context.Context) {
	due, err := s.store.ListDueMonitors(ctx, s.now().UTC())
	if err != nil {
		s.log.Warn("intel monitor list due", "err", err)
		return
	}
	for _, m := range due {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.execute(ctx, m); err != nil {
			s.log.Warn("intel monitor run", "monitor", m.ID, "err", err)
		}
	}
}

func (s *IntelMonitorService) execute(ctx context.Context, m *monitor.Monitor) (*monitor.Run, error) {
	s.mu.Lock()
	if _, busy := s.running[m.ID]; busy {
		s.mu.Unlock()
		return nil, contract.Conflict("monitor is still running")
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.running[m.ID] = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.running, m.ID)
		s.mu.Unlock()
	}()

	now := s.now().UTC()
	run := &monitor.Run{ID: "ir_" + uuid.NewString(), MonitorID: m.ID, Status: "running", StartedAt: now}
	if err := s.store.CreateMonitorRun(ctx, run); err != nil {
		return nil, err
	}
	items, total, searchErr := s.search(runCtx, m)
	newCount := 0
	if searchErr == nil {
		newCount, searchErr = s.store.UpsertResults(ctx, m.ID, m.Kind, items, now)
	}
	if newCount > 0 && s.notify != nil {
		if fresh, err := s.store.ListResultsSince(ctx, m.ID, now.Add(-time.Second)); err == nil && len(fresh) > 0 {
			mc := *m
			// Detach from the run's cancellation but keep trace values: the
			// notification must still be delivered if the caller goes away.
			go s.notify(context.WithoutCancel(ctx), &mc, fresh)
		}
	}
	finished := s.now().UTC()
	run.FinishedAt = &finished
	run.Total = total
	run.NewCount = newCount
	if searchErr != nil {
		run.Status = "failed"
		run.Error = searchErr.Error()
	} else {
		run.Status = "completed"
	}
	_ = s.store.UpdateMonitorRun(ctx, run)

	m.RunCount++
	m.LastRunAt = &now
	m.NextRunAt = nextRun(m.Cron, finished)
	m.LastError = run.Error
	m.UpdatedAt = finished
	if err := s.store.UpdateMonitor(ctx, m); err != nil {
		s.log.Warn("intel monitor update", "monitor", m.ID, "err", err)
	}
	return run, searchErr
}

func (s *IntelMonitorService) search(ctx context.Context, m *monitor.Monitor) ([]monitor.Item, int, error) {
	switch m.Kind {
	case monitor.KindGitHub:
		if s.github == nil {
			return nil, 0, fmt.Errorf("github search is not configured")
		}
		res, err := s.github.Search(ctx, m.Query, 100)
		if err != nil {
			return nil, 0, err
		}
		out := make([]monitor.Item, 0, len(res.Items))
		for _, it := range res.Items {
			sum := sha256.Sum256([]byte(it.Repo + "|" + it.Path + "|" + it.SHA))
			out = append(out, monitor.Item{
				Fingerprint: hex.EncodeToString(sum[:]), Title: it.Repo + "/" + it.Path, URL: it.HTMLURL,
				Severity: "LEAK", Description: it.Name,
			})
		}
		return out, res.Total, nil
	case monitor.KindCVE:
		if s.cve == nil {
			return nil, 0, fmt.Errorf("cve search is not configured")
		}
		res, err := s.cve.Search(ctx, m.Query, 100)
		if err != nil {
			return nil, 0, err
		}
		out := make([]monitor.Item, 0, len(res.Items))
		for _, it := range res.Items {
			out = append(out, monitor.Item{
				Fingerprint: it.ID, Title: it.ID, URL: it.URL, Severity: it.Severity, Description: it.Description,
			})
		}
		return out, res.Total, nil
	default:
		return nil, 0, fmt.Errorf("unsupported monitor kind %q", m.Kind)
	}
}
