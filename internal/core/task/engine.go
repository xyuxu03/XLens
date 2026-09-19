package task

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
)

type EmitFunc func(ctx context.Context, f asset.Finding) error

type Executor interface {
	Capability() string
	Execute(ctx context.Context, job *Job, emit EmitFunc) error
}

type Graph interface {
	Ingest(ctx context.Context, projectID, taskID string, f asset.Finding) (*asset.Asset, error)
}

type EventPublisher interface {
	Publish(ev event.Event)
}

type CapabilityConfig struct {
	Concurrency int
	Timeout     time.Duration
	MaxAttempts int
}

type Config struct {
	DefaultConcurrency int
	DefaultTimeout     time.Duration
	DefaultMaxAttempts int
	QueueSize          int
	Capabilities       map[string]CapabilityConfig
}

func (c *Config) For(capability string) CapabilityConfig {
	if cc, ok := c.Capabilities[capability]; ok {
		if cc.Concurrency == 0 {
			cc.Concurrency = c.DefaultConcurrency
		}
		if cc.Timeout == 0 {
			cc.Timeout = c.DefaultTimeout
		}
		if cc.MaxAttempts == 0 {
			cc.MaxAttempts = c.DefaultMaxAttempts
		}
		return cc
	}
	return CapabilityConfig{
		Concurrency: c.DefaultConcurrency,
		Timeout:     c.DefaultTimeout,
		MaxAttempts: c.DefaultMaxAttempts,
	}
}

var (
	ErrNotFound            = errors.New("not found")
	ErrBadRequest          = errors.New("bad request")
	ErrInvalidStatus       = errors.New("invalid task status")
	ErrEngineClosed        = errors.New("engine closed")
	ErrDuplicateCapability = errors.New("duplicate capability")
	ErrBadCapability       = errors.New("empty capability")
)

type runningTask struct {
	mu       sync.Mutex
	task     *Task
	jobs     map[string]*Job
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	doneOnce sync.Once
}

func (rt *runningTask) snapshotTask() *Task {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	cp := *rt.task
	return &cp
}

func (rt *runningTask) jobCounts() (done, failed, cancelled int) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.jobCountsLocked()
}

func (rt *runningTask) jobCountsLocked() (done, failed, cancelled int) {
	for _, j := range rt.jobs {
		switch j.Status {
		case JobDone:
			done++
		case JobFailed:
			failed++
		case JobCancelled:
			cancelled++
		}
	}
	return
}

type Engine struct {
	cfg    Config
	store  Store
	graph  Graph
	events EventPublisher
	log    *slog.Logger

	mu        sync.Mutex
	executors map[string]Executor
	queues    map[string]chan *Job
	tasks     map[string]*runningTask

	ctx    context.Context
	stop   context.CancelFunc
	wg     sync.WaitGroup
	closed atomic.Bool
}

func New(cfg Config, store Store, graph Graph, events EventPublisher, log *slog.Logger) *Engine {
	if cfg.DefaultConcurrency < 1 {
		cfg.DefaultConcurrency = 4
	}
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = 15 * time.Minute
	}
	if cfg.DefaultMaxAttempts < 1 {
		cfg.DefaultMaxAttempts = 3
	}
	if cfg.QueueSize < 16 {
		cfg.QueueSize = 1024
	}
	if log == nil {
		log = slog.Default()
	}
	return &Engine{
		cfg:       cfg,
		store:     store,
		graph:     graph,
		events:    events,
		log:       log,
		executors: map[string]Executor{},
		queues:    map[string]chan *Job{},
		tasks:     map[string]*runningTask{},
	}
}

func (e *Engine) Register(ex Executor) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	name := ex.Capability()
	if name == "" {
		return ErrBadCapability
	}
	if _, dup := e.executors[name]; dup {
		return ErrDuplicateCapability
	}
	e.executors[name] = ex
	return nil
}

func (e *Engine) executorFor(capability string) (Executor, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ex, ok := e.executors[capability]
	return ex, ok
}

func (e *Engine) Registered() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, 0, len(e.executors))
	for name := range e.executors {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (e *Engine) Start(ctx context.Context) error {
	e.ctx, e.stop = context.WithCancel(ctx)
	return e.recover()
}

func (e *Engine) recover() error {
	actives, err := e.store.ListActiveTasks(e.ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, t := range actives {
		t.Status = TaskFailed
		t.Error = "interrupted by restart"
		t.PartialOK = true
		t.FinishedAt = now
		if err := e.store.SaveTask(e.ctx, t); err != nil {
			return err
		}
		jobs, err := e.store.ListJobsByTask(e.ctx, t.ID)
		if err != nil {
			return err
		}
		for _, j := range jobs {
			if !j.Status.Terminal() {
				j.Status = JobFailed
				j.Error = "interrupted by restart"
				j.FinishedAt = now
				if err := e.store.SaveJob(e.ctx, j); err != nil {
					return err
				}
			}
		}
		e.log.Info("recovered interrupted task", "task_id", t.ID, "jobs", len(jobs))
	}
	return nil
}

func (e *Engine) SubmitTask(ctx context.Context, t *Task, jobs []*Job) error {
	if e.closed.Load() {
		return ErrEngineClosed
	}
	if t == nil || t.ProjectID == "" || len(jobs) == 0 {
		return ErrBadRequest
	}
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now()
	}
	if t.Status == "" {
		t.Status = TaskPending
	}
	if t.Status != TaskPending && t.Status != TaskPlanning && t.Status != TaskRunning {
		return ErrInvalidStatus
	}
	now := time.Now()
	t.Status = TaskRunning
	t.StartedAt = now
	t.Progress = Progress{TotalJobs: len(jobs)}
	for _, j := range jobs {
		if j == nil || j.Capability == "" {
			return ErrBadRequest
		}
		if j.ID == "" {
			j.ID = uuid.NewString()
		}
		j.TaskID = t.ID
		cc := e.cfg.For(j.Capability)
		if j.MaxAttempts == 0 {
			j.MaxAttempts = cc.MaxAttempts
		}
		j.Status = JobPending
		j.CreatedAt = now
	}
	if err := e.store.SaveTask(ctx, t); err != nil {
		return err
	}
	rt := &runningTask{task: t, jobs: map[string]*Job{}, done: make(chan struct{})}
	rt.ctx, rt.cancel = context.WithCancel(e.ctx)
	for _, j := range jobs {
		rt.jobs[j.ID] = j
		if err := e.store.SaveJob(ctx, j); err != nil {
			rt.cancel()
			return err
		}
	}
	e.mu.Lock()
	e.tasks[t.ID] = rt
	e.mu.Unlock()
	e.publish(t.ID, event.TypeTaskStatus, map[string]any{
		"status": t.Status, "partial_ok": t.PartialOK, "error": t.Error,
	})
	for _, j := range jobs {
		e.enqueue(j)
	}
	return nil
}

func (e *Engine) enqueue(j *Job) {
	e.mu.Lock()
	q, ok := e.queues[j.Capability]
	if !ok {
		q = make(chan *Job, e.cfg.QueueSize)
		e.queues[j.Capability] = q
		n := e.cfg.For(j.Capability).Concurrency
		for i := 0; i < n; i++ {
			e.wg.Add(1)
			go e.worker(q)
		}
	}
	e.mu.Unlock()
	select {
	case q <- j:
	case <-e.ctx.Done():
	}
}

func (e *Engine) worker(q chan *Job) {
	defer e.wg.Done()
	for {
		select {
		case <-e.ctx.Done():
			return
		case j, ok := <-q:
			if !ok {
				return
			}
			e.runJob(j)
		}
	}
}

func (e *Engine) getTask(taskID string) *runningTask {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tasks[taskID]
}

func (e *Engine) runJob(j *Job) {
	rt := e.getTask(j.TaskID)
	if rt == nil {
		e.log.Warn("job for unknown task dropped", "job_id", j.ID, "task_id", j.TaskID)
		return
	}
	rt.mu.Lock()
	if cur, ok := rt.jobs[j.ID]; ok && cur.Status.Terminal() {
		rt.mu.Unlock()
		return
	}
	rt.jobs[j.ID] = j
	if rt.task.Status == TaskCancelling || rt.task.Status == TaskCancelled {
		rt.mu.Unlock()
		e.finishJob(rt, j, JobCancelled, "task cancelled")
		return
	}
	rt.mu.Unlock()

	exec, ok := e.executorFor(j.Capability)
	if !ok {
		e.finishJob(rt, j, JobFailed, "no executor registered for capability "+j.Capability)
		return
	}
	cc := e.cfg.For(j.Capability)

	j.Attempt++
	rt.mu.Lock()
	j.Status = JobRunning
	j.Error = ""
	if j.StartedAt.IsZero() {
		j.StartedAt = time.Now()
	}
	rt.mu.Unlock()
	if err := e.store.SaveJob(e.ctx, j); err != nil {
		e.log.Error("save job failed", "job_id", j.ID, "err", err)
	}
	e.publish(j.TaskID, event.TypeJobStatus, map[string]any{
		"job_id": j.ID, "capability": j.Capability, "status": j.Status, "attempt": j.Attempt,
	})

	jctx, cancel := context.WithTimeout(rt.ctx, cc.Timeout)
	defer cancel()

	emit := func(ectx context.Context, f asset.Finding) error {
		if ectx == nil {
			ectx = jctx
		}
		a, err := e.graph.Ingest(ectx, rt.task.ProjectID, rt.task.ID, f)
		if err != nil {
			if errors.Is(err, asset.ErrInvalidValue) {
				e.log.Warn("invalid finding skipped", "task_id", j.TaskID, "job_id", j.ID, "type", f.Type, "value", f.Value)
				return nil
			}
			return err
		}
		rt.mu.Lock()
		rt.task.Progress.Findings++
		rt.mu.Unlock()
		e.publish(j.TaskID, event.TypeFinding, map[string]any{
			"asset_id": a.ID, "type": a.Type, "value": a.Value, "job_id": j.ID,
		})
		return nil
	}

	err := exec.Execute(jctx, j, emit)
	cancel()

	rt.mu.Lock()
	cancelled := rt.task.Status == TaskCancelling || rt.task.Status == TaskCancelled
	rt.mu.Unlock()

	switch {
	case cancelled:
		e.finishJob(rt, j, JobCancelled, "task cancelled")
	case err == nil:
		e.finishJob(rt, j, JobDone, "")
	default:
		if IsTransient(err) && j.Attempt < j.MaxAttempts {
			rt.mu.Lock()
			j.Status = JobPending
			j.Error = err.Error()
			rt.mu.Unlock()
			if err := e.store.SaveJob(e.ctx, j); err != nil {
				e.log.Error("save job failed", "job_id", j.ID, "err", err)
			}
			e.publish(j.TaskID, event.TypeJobStatus, map[string]any{
				"job_id": j.ID, "capability": j.Capability, "status": "retrying", "attempt": j.Attempt, "error": j.Error,
			})
			e.scheduleRetry(j)
			return
		}
		e.finishJob(rt, j, JobFailed, err.Error())
	}
}

func (e *Engine) scheduleRetry(j *Job) {
	time.AfterFunc(Backoff(j.Attempt), func() {
		if e.closed.Load() || e.ctx == nil || e.ctx.Err() != nil {
			return
		}
		rt := e.getTask(j.TaskID)
		if rt == nil {
			return
		}
		rt.mu.Lock()
		status := rt.task.Status
		rt.mu.Unlock()
		if status != TaskRunning {
			e.finishJob(rt, j, JobCancelled, "task cancelled during retry")
			return
		}
		e.enqueue(j)
	})
}

func (e *Engine) finishJob(rt *runningTask, j *Job, status JobStatus, msg string) {
	rt.mu.Lock()
	j.Status = status
	j.Error = msg
	j.FinishedAt = time.Now()
	rt.jobs[j.ID] = j
	rt.mu.Unlock()
	if err := e.store.SaveJob(e.ctx, j); err != nil {
		e.log.Error("save job failed", "job_id", j.ID, "err", err)
	}
	e.publish(j.TaskID, event.TypeJobStatus, map[string]any{
		"job_id": j.ID, "capability": j.Capability, "status": status, "attempt": j.Attempt, "error": msg,
	})
	e.updateProgress(rt)
	e.finalize(rt)
}

func (e *Engine) updateProgress(rt *runningTask) {
	done, failed, cancelled := rt.jobCounts()
	rt.mu.Lock()
	rt.task.Progress.DoneJobs = done
	rt.task.Progress.FailedJobs = failed
	rt.task.Progress.CancelledJobs = cancelled
	findings := rt.task.Progress.Findings
	taskID := rt.task.ID
	total := rt.task.Progress.TotalJobs
	rt.mu.Unlock()
	if err := e.store.SaveTask(e.ctx, rt.snapshotTask()); err != nil {
		e.log.Error("save task failed", "task_id", taskID, "err", err)
	}
	e.publish(taskID, event.TypeProgress, map[string]any{
		"total": total, "done": done, "failed": failed, "cancelled": cancelled, "findings": findings,
	})
}

func (e *Engine) finalize(rt *runningTask) {
	rt.mu.Lock()
	terminal := true
	for _, j := range rt.jobs {
		if !j.Status.Terminal() {
			terminal = false
			break
		}
	}
	if !terminal {
		rt.mu.Unlock()
		return
	}
	t := rt.task
	switch t.Status {
	case TaskRunning:
		done, failed, cancelled := rt.jobCountsLocked()
		switch {
		case done > 0:
			t.Status = TaskCompleted
			t.PartialOK = failed+cancelled > 0
		case failed > 0:
			t.Status = TaskFailed
			t.Error = "all jobs failed"
		default:
			t.Status = TaskCancelled
		}
	case TaskCancelling:
		t.Status = TaskCancelled
	}
	t.FinishedAt = time.Now()
	rt.mu.Unlock()

	if err := e.store.SaveTask(e.ctx, rt.snapshotTask()); err != nil {
		e.log.Error("save task failed", "task_id", t.ID, "err", err)
	}
	e.publish(t.ID, event.TypeTaskStatus, map[string]any{
		"status": t.Status, "partial_ok": t.PartialOK, "error": t.Error,
	})
	rt.doneOnce.Do(func() { close(rt.done) })
}

func (e *Engine) AppendJobs(ctx context.Context, taskID string, jobs []*Job) error {
	if len(jobs) == 0 {
		return nil
	}
	if e.closed.Load() {
		return ErrEngineClosed
	}
	rt := e.getTask(taskID)
	if rt == nil {
		return ErrNotFound
	}
	now := time.Now()
	rt.mu.Lock()
	if rt.task.Status.Terminal() || rt.task.Status == TaskCancelling {
		rt.mu.Unlock()
		return ErrInvalidStatus
	}
	for _, j := range jobs {
		if j == nil || j.Capability == "" {
			rt.mu.Unlock()
			return ErrBadRequest
		}
		if j.ID == "" {
			j.ID = uuid.NewString()
		}
		j.TaskID = taskID
		cc := e.cfg.For(j.Capability)
		if j.MaxAttempts == 0 {
			j.MaxAttempts = cc.MaxAttempts
		}
		j.Status = JobPending
		j.CreatedAt = now
		rt.jobs[j.ID] = j
		rt.task.Progress.TotalJobs++
	}
	rt.mu.Unlock()
	for _, j := range jobs {
		if err := e.store.SaveJob(e.ctx, j); err != nil {
			e.log.Error("save job failed", "job_id", j.ID, "err", err)
		}
	}
	if err := e.store.SaveTask(e.ctx, rt.snapshotTask()); err != nil {
		e.log.Error("save task failed", "task_id", taskID, "err", err)
	}
	e.publish(taskID, event.TypeProgress, map[string]any{
		"total": rt.snapshotTask().Progress.TotalJobs,
	})
	for _, j := range jobs {
		e.enqueue(j)
	}
	return nil
}

func (e *Engine) publish(taskID string, typ event.Type, payload any) {
	if e.events == nil {
		return
	}
	e.events.Publish(event.Event{TaskID: taskID, Type: typ, Payload: payload})
}

func (e *Engine) CancelTask(ctx context.Context, taskID string) error {
	rt := e.getTask(taskID)
	if rt == nil {
		return ErrNotFound
	}
	rt.mu.Lock()
	if rt.task.Status.Terminal() || rt.task.Status == TaskCancelling {
		rt.mu.Unlock()
		return nil
	}
	rt.task.Status = TaskCancelling
	rt.mu.Unlock()
	rt.cancel()
	snap := rt.snapshotTask()
	if err := e.store.SaveTask(ctx, snap); err != nil {
		e.log.Error("save task failed", "task_id", taskID, "err", err)
	}
	e.publish(taskID, event.TypeTaskStatus, map[string]any{
		"status": TaskCancelling, "partial_ok": snap.PartialOK, "error": snap.Error,
	})
	return nil
}

func (e *Engine) Wait(ctx context.Context, taskID string) error {
	rt := e.getTask(taskID)
	if rt == nil {
		return ErrNotFound
	}
	select {
	case <-rt.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *Engine) Shutdown(ctx context.Context) error {
	e.closed.Store(true)
	if e.stop != nil {
		e.stop()
	}
	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
