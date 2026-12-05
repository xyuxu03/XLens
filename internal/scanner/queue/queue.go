// Package queue provides the worker-facing job queue on top of the persistent
// model.JobStore: deterministic dedup keys, typed batch enqueue and the lease
// reaper. Leasing itself lives in the store (FOR UPDATE SKIP LOCKED in PG).
package queue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// Store is the persistence surface the queue needs.
type Store interface {
	EnqueueJob(ctx context.Context, j *model.Job) (bool, error)
	EnqueueJobs(ctx context.Context, jobs []*model.Job) (int, error)
	LeaseJob(ctx context.Context, capability, owner string, ttl time.Duration) (*model.Job, error)
	MarkJobRunning(ctx context.Context, jobID, owner, leaseToken string) error
	Heartbeat(ctx context.Context, jobID, owner, leaseToken string, ttl time.Duration) error
	CompleteJob(ctx context.Context, jobID, owner, leaseToken string) error
	FailJob(ctx context.Context, jobID, owner, leaseToken, errMsg string, retry bool) error
	RequeueExpired(ctx context.Context) (int, error)
	CancelJobsByScan(ctx context.Context, scanID string) (int, error)
	ListQueuedCapabilities(ctx context.Context) ([]string, error)
}

// Defaults for queue semantics.
const (
	DefaultLeaseTTL     = 60 * time.Second
	DefaultMaxAttempts  = 3
	DefaultReapInterval = 20 * time.Second
)

// Queue wraps a store with job building and lease lifecycle defaults.
type Queue struct {
	store          Store
	ttl            time.Duration
	maxAttempts    int
	capMaxAttempts map[string]int
	now            func() time.Time
	newID          func() string
}

// Option customizes a Queue.
type Option func(*Queue)

// WithLeaseTTL sets the lease TTL used by Lease.
func WithLeaseTTL(d time.Duration) Option { return func(q *Queue) { q.ttl = d } }

// WithMaxAttempts sets the default job max attempts.
func WithMaxAttempts(n int) Option { return func(q *Queue) { q.maxAttempts = n } }

// WithCapabilityMaxAttempts sets runtime fallbacks per capability. A stage's
// explicit retry policy still takes precedence in JobSpec.MaxAttempts.
func WithCapabilityMaxAttempts(values map[string]int) Option {
	return func(q *Queue) {
		q.capMaxAttempts = make(map[string]int, len(values))
		for capability, attempts := range values {
			if attempts > 0 {
				q.capMaxAttempts[capability] = attempts
			}
		}
	}
}

// WithClock injects a clock (tests).
func WithClock(now func() time.Time) Option { return func(q *Queue) { q.now = now } }

// WithIDs injects an id generator (tests).
func WithIDs(f func() string) Option { return func(q *Queue) { q.newID = f } }

// New builds a Queue.
func New(store Store, opts ...Option) *Queue {
	q := &Queue{
		store:       store,
		ttl:         DefaultLeaseTTL,
		maxAttempts: DefaultMaxAttempts,
		now:         time.Now,
		newID:       newUUID,
	}
	for _, o := range opts {
		o(q)
	}
	return q
}

// JobSpec describes a batch job to enqueue.
type JobSpec struct {
	ScanID      string
	StageID     string
	Capability  string
	InputKind   string
	Records     []any
	MaxAttempts int
	// Policy is the stage policy snapshot (execution + proxy, ADR 0008).
	Policy json.RawMessage
}

// Enqueue builds a job from the spec with a deterministic dedup key
// hash(stage_id, canonical(records)) and enqueues it idempotently.
func (q *Queue) Enqueue(ctx context.Context, spec JobSpec) (bool, error) {
	job, err := q.buildJob(spec)
	if err != nil {
		return false, err
	}
	return q.store.EnqueueJob(ctx, job)
}

// EnqueueBatch builds one job per spec (identical canonicalization, dedup and
// max-attempt resolution as Enqueue) and inserts them in a single
// transaction. It returns the number of jobs actually created, so dedup
// against existing jobs behaves like Enqueue.
func (q *Queue) EnqueueBatch(ctx context.Context, specs []JobSpec) (int, error) {
	if len(specs) == 0 {
		return 0, nil
	}
	jobs := make([]*model.Job, 0, len(specs))
	for _, spec := range specs {
		job, err := q.buildJob(spec)
		if err != nil {
			return 0, err
		}
		jobs = append(jobs, job)
	}
	return q.store.EnqueueJobs(ctx, jobs)
}

// buildJob validates a spec and materializes the durable job row.
func (q *Queue) buildJob(spec JobSpec) (*model.Job, error) {
	if spec.StageID == "" || spec.Capability == "" {
		return nil, fmt.Errorf("job spec requires stage_id and capability")
	}
	if len(spec.Records) == 0 {
		return nil, fmt.Errorf("job spec requires at least one record")
	}
	inputs, key, err := canonicalize(spec.Records)
	if err != nil {
		return nil, err
	}
	maxAttempts := spec.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = q.capMaxAttempts[spec.Capability]
	}
	if maxAttempts <= 0 {
		maxAttempts = q.maxAttempts
	}
	return &model.Job{
		ID:          q.newID(),
		ScanID:      spec.ScanID,
		StageID:     spec.StageID,
		Capability:  spec.Capability,
		InputKind:   spec.InputKind,
		Inputs:      inputs,
		DedupKey:    dedupKey(spec.StageID, key),
		Policy:      spec.Policy,
		Status:      model.JobQueued,
		MaxAttempts: maxAttempts,
		CreatedAt:   q.now(),
	}, nil
}

// Lease claims the oldest queued job for a capability and stamps it leased
// (claimed but not yet executing).
func (q *Queue) Lease(ctx context.Context, capability, owner string) (*model.Job, error) {
	j, err := q.store.LeaseJob(ctx, capability, owner, q.ttl)
	if err != nil {
		return nil, err
	}
	return j, nil
}

// MarkRunning moves a leased job to running once the worker actually starts
// executing it. Without this the lease window showed as `leased=N, running=0`
// for the whole job lifetime, which reads like a stalled stage.
func (q *Queue) MarkRunning(ctx context.Context, jobID, owner, leaseToken string) error {
	return q.store.MarkJobRunning(ctx, jobID, owner, leaseToken)
}

// Heartbeat renews a lease.
func (q *Queue) Heartbeat(ctx context.Context, jobID, owner, leaseToken string) error {
	return q.store.Heartbeat(ctx, jobID, owner, leaseToken, q.ttl)
}

// Complete marks a job done.
func (q *Queue) Complete(ctx context.Context, jobID, owner, leaseToken string) error {
	return q.store.CompleteJob(ctx, jobID, owner, leaseToken)
}

// Fail marks a job failed, requeueing when retry is true and attempts remain.
func (q *Queue) Fail(ctx context.Context, jobID, owner, leaseToken, errMsg string, retry bool) error {
	return q.store.FailJob(ctx, jobID, owner, leaseToken, errMsg, retry)
}

// Reap reclaims expired leases once.
func (q *Queue) Reap(ctx context.Context) (int, error) {
	return q.store.RequeueExpired(ctx)
}

// CancelScan cancels all non-terminal jobs of a scan.
func (q *Queue) CancelScan(ctx context.Context, scanID string) (int, error) {
	return q.store.CancelJobsByScan(ctx, scanID)
}

// QueuedCapabilities lists capabilities with queued work.
func (q *Queue) QueuedCapabilities(ctx context.Context) ([]string, error) {
	return q.store.ListQueuedCapabilities(ctx)
}

// RunReaper reaps expired leases every interval until ctx is done.
func (q *Queue) RunReaper(ctx context.Context, interval time.Duration, log *slog.Logger) {
	if interval <= 0 {
		interval = DefaultReapInterval
	}
	if log == nil {
		log = slog.Default()
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := q.Reap(ctx); err != nil {
				if ctx.Err() == nil {
					log.Warn("reaper requeue expired failed", "err", err)
				}
			} else if n > 0 {
				log.Info("reaper requeued expired jobs", "count", n)
			}
		}
	}
}

// canonicalize marshals records deterministically: each record is JSON-marshalled
// (encoding/json sorts map keys), the results are sorted and NUL-joined. It
// returns the canonical JSON array and the canonical string used for the hash.
func canonicalize(records []any) (inputs json.RawMessage, canonical string, err error) {
	enc := make([]string, 0, len(records))
	for _, r := range records {
		b, err := json.Marshal(r)
		if err != nil {
			return nil, "", fmt.Errorf("marshal record: %w", err)
		}
		enc = append(enc, string(b))
	}
	sort.Strings(enc)
	out := make([]json.RawMessage, 0, len(enc))
	for _, s := range enc {
		out = append(out, json.RawMessage(s))
	}
	arr, err := json.Marshal(out)
	if err != nil {
		return nil, "", fmt.Errorf("marshal inputs: %w", err)
	}
	return arr, joinWithNUL(enc), nil
}

func joinWithNUL(parts []string) string {
	n := 0
	for _, p := range parts {
		n += len(p) + 1
	}
	buf := make([]byte, 0, n)
	for _, p := range parts {
		buf = append(buf, p...)
		buf = append(buf, 0)
	}
	return string(buf)
}

func dedupKey(stageID, canonical string) string {
	sum := sha256.Sum256([]byte(stageID + "\x00" + canonical))
	return hex.EncodeToString(sum[:])
}
