package orchestration

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/cronexpr"
	"github.com/xyuxu/xlens/internal/discovery"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// ScheduleService manages periodic scans (M11): a schedule fires a normal
// scan.ScanService.Create — the full planner/scheduler/scope path — on its cron.
type ScheduleService struct {
	store    model.ScheduleStore
	projects asset.ProjectStore
	scans    *scan.ScanService
	log      *slog.Logger
	now      func() time.Time
}

// scheduleFireStore is implemented by the storage repository. Keeping this as
// an optional extension preserves small third-party ScheduleStore test doubles
// while the production path always uses the pre-create CAS claim.
type scheduleFireStore interface {
	ClaimScheduleRun(ctx context.Context, id string, expectedRunCount int, expectedNext *time.Time, lastRun time.Time, nextRun *time.Time) (bool, error)
	CompleteScheduleRun(ctx context.Context, id string, runCount int, scanID, errMsg string) (bool, error)
}

// NewScheduleService builds the schedule service.
func NewScheduleService(store model.ScheduleStore, projects asset.ProjectStore, log *slog.Logger) *ScheduleService {
	if log == nil {
		log = slog.Default()
	}
	return &ScheduleService{store: store, projects: projects, log: log, now: time.Now}
}

// WithScans attaches the scan service used to fire schedules.
func (s *ScheduleService) WithScans(scans *scan.ScanService) *ScheduleService {
	s.scans = scans
	return s
}

// WithClock overrides the clock (tests).
func (s *ScheduleService) WithClock(now func() time.Time) *ScheduleService { s.now = now; return s }

// CreateScheduleRequest is the schedule create/update payload.
type CreateScheduleRequest struct {
	Name      string     `json:"name"`
	ProjectID string     `json:"project_id"`
	Strategy  string     `json:"strategy,omitempty"`
	Pipeline  string     `json:"pipeline,omitempty"`
	Preset    string     `json:"preset,omitempty"`
	Targets   []string   `json:"targets"`
	Kind      string     `json:"kind,omitempty"`
	Cron      string     `json:"cron,omitempty"`
	RunAt     *time.Time `json:"run_at,omitempty"`
	Enabled   *bool      `json:"enabled,omitempty"`
}

// Create validates and persists a schedule.
func (s *ScheduleService) Create(ctx context.Context, req CreateScheduleRequest) (*model.Schedule, error) {
	sc, err := s.normalize(ctx, req)
	if err != nil {
		return nil, err
	}
	now := s.now()
	sc.ID = "sched_" + uuid.NewString()
	sc.CreatedAt = now
	sc.UpdatedAt = now
	if err := s.store.CreateSchedule(ctx, sc); err != nil {
		return nil, err
	}
	return sc, nil
}

// Update replaces a schedule definition.
func (s *ScheduleService) Update(ctx context.Context, ref string, req CreateScheduleRequest) (*model.Schedule, error) {
	cur, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	if cur.Kind == "once" && cur.RunCount > 0 {
		return nil, contract.Invalid("an executed one-shot schedule cannot be edited")
	}
	next, err := s.normalize(ctx, req)
	if err != nil {
		return nil, err
	}
	next.ID = cur.ID
	next.Seq = cur.Seq
	next.CreatedAt = cur.CreatedAt
	next.CreatedBy = cur.CreatedBy
	next.UpdatedAt = s.now()
	if err := s.store.UpdateSchedule(ctx, next); err != nil {
		return nil, err
	}
	return next, nil
}

// Get returns a schedule by id/seq.
func (s *ScheduleService) Get(ctx context.Context, ref string) (*model.Schedule, error) {
	return s.Resolve(ctx, ref)
}

// List returns schedules (optionally project-filtered).
func (s *ScheduleService) List(ctx context.Context, projectID string) ([]*model.Schedule, error) {
	return s.store.ListSchedules(ctx, projectID)
}

// ListDue returns enabled schedules due at or before now (indexed query).
func (s *ScheduleService) ListDue(ctx context.Context, now time.Time) ([]*model.Schedule, error) {
	return s.store.ListDueSchedules(ctx, now)
}

// Recover resumes schedules that claimed a run but never completed it —
// the window left open by a crash or request cancellation between
// ClaimScheduleRun and CompleteScheduleRun. Each incomplete schedule gets
// a fresh scan-creation attempt; success completes the run, failure
// records the error so the schedule is not silently lost (XL-P1 finding).
// Call Recover once at startup before the regular due-tick loop.
func (s *ScheduleService) Recover(ctx context.Context) error {
	if s.scans == nil {
		return nil
	}
	incomplete, err := s.store.ListIncompleteSchedules(ctx)
	if err != nil {
		return err
	}
	for _, sc := range incomplete {
		s.log.Warn("recovering incomplete schedule run", "schedule", sc.ID, "name", sc.Name, "run_count", sc.RunCount)
		if err := s.completeIncompleteRun(ctx, sc); err != nil {
			s.log.Error("schedule recovery failed", "schedule", sc.ID, "err", err)
		}
	}
	return nil
}

// completeIncompleteRun re-attempts scan creation for a schedule whose last
// fire claimed a run but never recorded a scan ID. It does not re-claim
// (the claim already advanced run_count); it creates the scan and completes
// the pending run.
func (s *ScheduleService) completeIncompleteRun(ctx context.Context, sc *model.Schedule) error {
	res, err := s.scans.Create(ctx, scan.CreateScanRequest{
		ProjectID:  sc.ProjectID,
		Name:       sc.Name,
		Targets:    sc.Targets,
		Preset:     sc.Preset,
		Strategy:   sc.Strategy,
		Pipeline:   sc.Pipeline,
		ScheduleID: sc.ID,
		Confirm:    true,
	})
	scanID := ""
	errMsg := ""
	if res != nil && res.Scan != nil {
		scanID = res.Scan.ID
	}
	if err != nil {
		errMsg = err.Error()
	}
	if store, ok := s.store.(scheduleFireStore); ok {
		_, cerr := store.CompleteScheduleRun(ctx, sc.ID, sc.RunCount, scanID, errMsg)
		return cerr
	}
	return s.store.RecordRun(ctx, sc.ID, s.now(), nil, scanID, errMsg)
}

// SetEnabled toggles a schedule, recomputing the next run when enabling.
func (s *ScheduleService) SetEnabled(ctx context.Context, ref string, enabled bool) (*model.Schedule, error) {
	sc, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	var next *time.Time
	if enabled {
		if sc.Kind == "once" && (sc.RunCount > 0 || sc.RunAt == nil || !sc.RunAt.After(s.now())) {
			return nil, contract.Invalid("an executed or expired one-shot schedule cannot be re-enabled")
		}
		n, err := s.nextFor(sc, s.now())
		if err != nil {
			return nil, err
		}
		next = n
	}
	if err := s.store.SetScheduleEnabled(ctx, sc.ID, enabled, next); err != nil {
		return nil, err
	}
	return s.Resolve(ctx, sc.ID)
}

// Delete removes a schedule.
func (s *ScheduleService) Delete(ctx context.Context, ref string) error {
	sc, err := s.Resolve(ctx, ref)
	if err != nil {
		return err
	}
	return s.store.DeleteSchedule(ctx, sc.ID)
}

// RunNow fires a schedule immediately (regardless of enabled), recording the
// run and advancing next_run.
func (s *ScheduleService) RunNow(ctx context.Context, ref string) (*model.Schedule, error) {
	sc, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	if ferr := s.Fire(ctx, sc); ferr != nil {
		return nil, ferr
	}
	return s.Resolve(ctx, sc.ID)
}

// Fire creates the scan for a schedule and records the run. It is used by the
// runner (due schedules) and RunNow. Production storage claims the run with
// CAS before scan creation; scan-creation errors are recorded as last_error.
func (s *ScheduleService) Fire(ctx context.Context, sc *model.Schedule) error {
	if s.scans == nil {
		return contract.Invalid("schedule runner is not wired")
	}
	next, nerr := s.nextFor(sc, s.now())
	if nerr != nil {
		return nerr
	}
	create := func() (string, error) {
		res, err := s.scans.Create(ctx, scan.CreateScanRequest{
			ProjectID: sc.ProjectID,
			Name:      sc.Name,
			Targets:   sc.Targets,
			Preset:    sc.Preset,
			Strategy:  sc.Strategy,
			Pipeline:  sc.Pipeline,
			// The schedule link lets the monitor diff compare this run with
			// the previous one. A schedule is a pre-authorized recurring job.
			ScheduleID: sc.ID,
			Confirm:    true,
		})
		if res != nil && res.Scan != nil {
			return res.Scan.ID, err
		}
		return "", err
	}

	if store, ok := s.store.(scheduleFireStore); ok {
		lastRun := s.now()
		claimed, err := store.ClaimScheduleRun(ctx, sc.ID, sc.RunCount, sc.NextRunAt, lastRun, next)
		if err != nil {
			return err
		}
		if !claimed {
			return contract.Conflict("schedule was already fired or modified")
		}
		scanID, createErr := create()
		errMsg := ""
		if createErr != nil {
			errMsg = createErr.Error()
		}
		completed, err := store.CompleteScheduleRun(ctx, sc.ID, sc.RunCount+1, scanID, errMsg)
		if err != nil {
			return err
		}
		if !completed {
			return contract.Conflict("schedule run claim was lost")
		}
		if createErr != nil {
			s.log.Warn("schedule fired with error", "schedule", sc.ID, "err", createErr)
		}
		return nil
	}

	// Compatibility path for external model.ScheduleStore implementations.
	scanID, err := create()
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	if rerr := s.store.RecordRun(ctx, sc.ID, s.now(), next, scanID, errMsg); rerr != nil {
		return rerr
	}
	if err != nil {
		s.log.Warn("schedule fired with error", "schedule", sc.ID, "err", err)
	}
	return nil
}

// nextRun computes the next fire time of a cron expression after `from`.
func (s *ScheduleService) nextRun(cron string, from time.Time) (time.Time, error) {
	sc, err := cronexpr.Parse(cron)
	if err != nil {
		return time.Time{}, contract.Invalid("cron: " + err.Error())
	}
	n := sc.Next(from)
	if n.IsZero() {
		return time.Time{}, contract.Invalid("cron: no fire time within 5 years")
	}
	return n, nil
}

// nextFor returns nil after a one-shot schedule fires; cron and monitor rows
// continue on their expression.
func (s *ScheduleService) nextFor(sc *model.Schedule, from time.Time) (*time.Time, error) {
	if sc.Kind == "once" {
		return nil, nil
	}
	n, err := s.nextRun(sc.Cron, from)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// normalize validates a schedule request.
func (s *ScheduleService) normalize(ctx context.Context, req CreateScheduleRequest) (*model.Schedule, error) {
	if strings.TrimSpace(req.ProjectID) == "" {
		return nil, contract.Invalid("project_id is required")
	}
	proj, err := contract.ResolveProjectRef(ctx, s.projects, req.ProjectID)
	if err != nil {
		return nil, err
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = "cron"
	}
	if kind != "cron" && kind != "once" && kind != "monitor" {
		return nil, contract.Invalid("kind must be cron, once or monitor")
	}
	if kind == "once" {
		if req.RunAt == nil {
			return nil, contract.Invalid("run_at is required for a one-shot schedule")
		}
		if !req.RunAt.After(s.now()) {
			return nil, contract.Invalid("run_at must be in the future")
		}
	} else {
		if strings.TrimSpace(req.Cron) == "" {
			return nil, contract.Invalid("cron is required")
		}
		if _, err := cronexpr.Parse(req.Cron); err != nil {
			return nil, contract.Invalid("cron: " + err.Error())
		}
	}
	// Exactly one scan source.
	strategy := strings.TrimSpace(req.Strategy)
	pipelineName := strings.TrimSpace(req.Pipeline)
	switch {
	case strategy != "" && pipelineName != "":
		return nil, contract.Invalid("set strategy or pipeline, not both")
	case strategy == "" && pipelineName == "":
		return nil, contract.Invalid("strategy or pipeline is required")
	}
	if strategy != "" && !discovery.IsStrategy(strategy) {
		return nil, contract.Invalid(fmt.Sprintf("unknown strategy %q", strategy))
	}
	// Pipelines are limited to the product entry-point catalog: custom
	// pipelines were removed with the mutable-DAG executor and the legacy
	// multi-stage template names are no longer accepted either, so a
	// schedule must reference a template that can actually fire.
	if pipelineName != "" {
		if _, builtin := pipeline.TemplateByName(pipelineName); !builtin || !rules.IsProductPipeline(pipelineName) {
			return nil, contract.Invalid(fmt.Sprintf("unknown pipeline %q", pipelineName))
		}
	}
	if len(req.Targets) == 0 {
		return nil, contract.Invalid("targets is empty")
	}
	preset := strings.TrimSpace(req.Preset)
	if preset == "" {
		preset = "normal"
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	sc := &model.Schedule{
		Name:      strings.TrimSpace(req.Name),
		ProjectID: proj.ID,
		Strategy:  strategy,
		Pipeline:  pipelineName,
		Preset:    preset,
		Targets:   append([]string(nil), req.Targets...),
		Kind:      kind,
		Cron:      req.Cron,
		RunAt:     req.RunAt,
		Enabled:   enabled,
	}
	if sc.Name == "" {
		sc.Name = strategy + pipelineName
	}
	if enabled {
		if kind == "once" {
			next := *req.RunAt
			sc.NextRunAt = &next
		} else {
			next, err := s.nextRun(sc.Cron, s.now())
			if err != nil {
				return nil, err
			}
			sc.NextRunAt = &next
		}
	}
	return sc, nil
}

// Resolve finds a schedule by id or public seq.
func (s *ScheduleService) Resolve(ctx context.Context, ref string) (*model.Schedule, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, contract.Invalid("schedule reference is empty")
	}
	if strings.HasPrefix(ref, "sched_") {
		sc, err := s.store.GetSchedule(ctx, ref)
		if err != nil {
			return nil, contract.NotFound("schedule not found")
		}
		return sc, nil
	}
	if n, err := strconv.Atoi(ref); err == nil {
		sc, err := s.store.GetScheduleBySeq(ctx, n)
		if err != nil {
			return nil, contract.NotFound("schedule not found")
		}
		return sc, nil
	}
	return nil, contract.Invalid("schedule must be an id or seq")
}
