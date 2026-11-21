package model

import (
	"context"
	"errors"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

var (
	// ErrNotFound is returned when the requested record does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict is returned when a unique constraint is violated.
	ErrConflict = errors.New("conflict")
	// ErrLeaseLost is returned when a job operation is attempted by a worker
	// that no longer holds the job lease.
	ErrLeaseLost = errors.New("lease lost")
	// ErrInvalidState marks scan lifecycle requests that do not fit the
	// current scan state (e.g. pausing a completed scan); mapped to HTTP 409.
	ErrInvalidState = errors.New("invalid scan state")
	// ErrScheduleAlreadyRunning marks a scheduled run that was rejected because
	// the schedule still has a non-terminal scan. The cron runner and RunNow
	// used to race here and create two scans for the same schedule.
	ErrScheduleAlreadyRunning = errors.New("schedule already has an active scan")
)

// IsNotFound reports whether err wraps ErrNotFound.
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

// ---------------------------------------------------------------------------
// Query filters
// ---------------------------------------------------------------------------

type ScanQuery struct {
	ProjectID string
	Statuses  []ScanStatus
	// Pipelines filters by the scan's pipeline/strategy name (discovery
	// runs carry the strategy name there, ADR 0009).
	Pipelines []string
	// Search is a free-text filter matched against the scan's pipeline and
	// the linked target_set name (the UI shows #seq · name). The match is
	// case-insensitive substring.
	Search string
	// BatchID filters scans belonging to a batch (multi-target run).
	BatchID string
	// ScheduleID filters scans fired by a schedule (monitor diff history).
	ScheduleID string
	Limit      int
	Offset     int
}

type ObservationQuery struct {
	ScanID       string
	StageID      string
	Capability   string
	SubjectType  string
	SubjectValue string
	Since        time.Time
	Limit        int
	Offset       int
}

// EndpointQuery is the structured endpoint filter behind search_endpoints.
// The recon-intelligence query surface: agents narrow by host, path pattern,
// auth requirement and parameter name instead of paging through a raw list.
type EndpointQuery struct {
	ProjectID string
	Method    string
	Search    string
	Source    string
	// Host matches the scheme://host prefix (port included when present).
	Host string
	// Path matches anywhere in the URL path (substring, e.g. "admin").
	Path string
	// StatusCode filters on an exact observed status (e.g. 401).
	StatusCode int
	// AuthRequired is tri-state: nil = any, true = demands auth (401/403),
	// false = public or unknown.
	AuthRequired *bool
	// Param matches a parameter name inside the params JSON.
	Param  string
	Limit  int
	Offset int
}

// JobCounts is a per-stage job tally used for progress reporting.
type JobCounts struct {
	Total     int
	Queued    int
	Leased    int
	Running   int
	Done      int
	Failed    int
	Cancelled int
	Dead      int
}

// Active returns the number of jobs still able to make progress.
func (c *JobCounts) Active() int { return c.Queued + c.Leased + c.Running }

// ---------------------------------------------------------------------------
// Store
// ---------------------------------------------------------------------------

// Store is the complete persistence surface required by the scanner core.
// Implementation: storage.Store (SQLite). Tests use storage/storagetest.
// Project persistence is provided separately by asset.ProjectStore.
type Store interface {
	ScanStore
	StageStore
	JobStore
	TargetStore
	ObservationStore
	EndpointStore
	EventStore
	OutputStore
	CursorStore
}

// ScanStore persists Scan headers and their aggregate progress.
type ScanStore interface {
	CreateScan(ctx context.Context, s *Scan) error
	// CreateScanAggregate creates the target set, the scan header and all of
	// its stages atomically. A failure anywhere leaves no partial rows behind,
	// so a retried create cannot produce a duplicate or orphaned scan.
	CreateScanAggregate(ctx context.Context, ts *TargetSet, targets []*Target, s *Scan, stages []*Stage) error
	GetScan(ctx context.Context, id string) (*Scan, error)
	// GetScanBySeq resolves the public integer ID (dual addressing).
	GetScanBySeq(ctx context.Context, seq int) (*Scan, error)
	ListScans(ctx context.Context, q ScanQuery) ([]*Scan, error)
	// CountScans returns the total matching a scan query (server-driven paging).
	CountScans(ctx context.Context, q ScanQuery) (int, error)
	ListActiveScans(ctx context.Context) ([]*Scan, error)
	UpdateScanStatus(ctx context.Context, id string, status ScanStatus, errMsg string) error
	// UpdateScanStatusIfCurrent prevents a stale scheduler pass from
	// overwriting a newer lifecycle transition such as cancel or retry.
	UpdateScanStatusIfCurrent(ctx context.Context, id string, expected, status ScanStatus, errMsg string) (bool, error)
	UpdateScanProgress(ctx context.Context, id string, p ScanProgress) error
	// SettleScan atomically finalizes a scan: CAS scan to terminal status,
	// marks the target set done, and writes the final progress snapshot in
	// one transaction. Returns whether this call settled the scan and the
	// final progress snapshot. The old per-step settle left the scan
	// terminal but target/progress stale on a mid-sequence DB error, with
	// no recovery (ListActiveScans no longer returned it).
	SettleScan(ctx context.Context, scanID, targetSetID string, expected, status ScanStatus, errMsg string, progress ScanProgress) (bool, ScanProgress, error)
	// AcquireScheduler serializes one evaluation pass across processes. The
	// token is unique per pass; ReleaseScheduler is a no-op for stale owners.
	AcquireScheduler(ctx context.Context, scanID, owner, token string, ttl time.Duration) (bool, error)
	ReleaseScheduler(ctx context.Context, scanID, token string) error
	// DeleteScan removes a scan and its scan-attributed records (stages,
	// jobs, events, observations, outputs — FK cascade). Discovered assets
	// are project-level and survive. Only called for terminal scans.
	DeleteScan(ctx context.Context, id string) error
}

// StageStore persists Stage instances of a Scan.
type StageStore interface {
	CreateStage(ctx context.Context, st *Stage) error
	GetStage(ctx context.Context, id string) (*Stage, error)
	ListStages(ctx context.Context, scanID string) ([]*Stage, error)
	UpdateStageStatus(ctx context.Context, id string, status StageStatus, errMsg string) error
	UpdateStageProgress(ctx context.Context, id string, total, done, failed, findings int) error
	// UpdateStageFeedback advances the feedback round and budget counters of a
	// stage (SAN feedback loop, architecture §5.4).
	UpdateStageFeedback(ctx context.Context, id string, round, budgetUsed int) error
}

// JobStore persists the durable job queue and its lease lifecycle.
// Lease and reaper operations are transactional and safe under concurrency.
type JobStore interface {
	// EnqueueJob inserts a job. It returns created=false when a job with the
	// same (stage_id, dedup_key) already exists (idempotent enqueue).
	EnqueueJob(ctx context.Context, j *Job) (created bool, err error)
	// EnqueueJobs inserts a batch idempotently and returns the number created.
	EnqueueJobs(ctx context.Context, jobs []*Job) (created int, err error)
	GetJob(ctx context.Context, id string) (*Job, error)
	ListJobsByStage(ctx context.Context, stageID string) ([]*Job, error)
	CountJobsByStage(ctx context.Context, stageID string) (*JobCounts, error)
	// LeaseJob atomically claims the oldest queued job for a capability.
	// It returns ErrNotFound when no job is available.
	LeaseJob(ctx context.Context, capability, owner string, ttl time.Duration) (*Job, error)
	// MarkJobRunning moves a leased job to running once its worker starts
	// executing it (observability: leased != executing).
	MarkJobRunning(ctx context.Context, jobID, owner, leaseToken string) error
	// Heartbeat renews a lease and returns ErrLeaseLost if the lease expired
	// or was taken over by another worker.
	Heartbeat(ctx context.Context, jobID, owner, leaseToken string, ttl time.Duration) error
	CompleteJob(ctx context.Context, jobID, owner, leaseToken string) error
	// FailJob marks a job failed. If retry is true and attempts remain, it is
	// requeued instead.
	FailJob(ctx context.Context, jobID, owner, leaseToken, errMsg string, retry bool) error
	// RequeueExpired reclaims jobs whose lease expired and returns how many
	// were requeued (or marked dead when attempts are exhausted).
	RequeueExpired(ctx context.Context) (int, error)
	// CancelJobsByScan cancels all non-terminal jobs of a scan.
	CancelJobsByScan(ctx context.Context, scanID string) (int, error)
	// CountJobStatusByScan tallies jobs of a scan grouped by status.
	CountJobStatusByScan(ctx context.Context, scanID string) (*JobCounts, error)
	// RequeueFailedByScan requeues failed/dead jobs of a scan with attempt
	// reset to 0 (retry_scan semantics, ADR 0006).
	RequeueFailedByScan(ctx context.Context, scanID string) (int, error)
	// LeadQueuedCapabilities returns the set of capabilities that currently
	// have at least one queued job.
	ListQueuedCapabilities(ctx context.Context) ([]string, error)
}

// TargetStore persists TargetSets and their Target rows.
type TargetStore interface {
	CreateTargetSet(ctx context.Context, ts *TargetSet, targets []*Target) error
	GetTargetSet(ctx context.Context, id string) (*TargetSet, error)
	ListTargetSets(ctx context.Context, projectID string, limit int) ([]*TargetSet, error)
	ListTargets(ctx context.Context, targetSetID string, fromSeq int64, limit int) ([]*Target, error)
	CountTargetsByType(ctx context.Context, targetSetID string) (map[TargetType]int, error)
	UpdateTargetState(ctx context.Context, id, state string) error
	UpdateTargetSetState(ctx context.Context, targetSetID, state string) error
	AppendTargets(ctx context.Context, targetSetID string, targets []*Target) error
}

// ObservationStore persists the append-only observation timeline.
type ObservationStore interface {
	// RecordObservation upserts by the idempotency key
	// (scan_id, stage_id, subject_type, subject_value, state).
	RecordObservation(ctx context.Context, o *Observation) error
	ListObservations(ctx context.Context, q ObservationQuery) ([]*Observation, error)
	// CountObservationsByType returns the distinct subject count per asset
	// type observed by a scan (scan overview / dashboard counts).
	CountObservationsByType(ctx context.Context, scanID string) (map[asset.Type]int, error)
}

// EndpointStore persists discovered web/API endpoints.
type EndpointStore interface {
	UpsertEndpoint(ctx context.Context, e *Endpoint) error
	GetEndpoint(ctx context.Context, id string) (*Endpoint, error)
	ListEndpoints(ctx context.Context, q EndpointQuery) ([]*Endpoint, error)
	// CountEndpoints returns the total for the same query (M5.1).
	CountEndpoints(ctx context.Context, q EndpointQuery) (int, error)
	// AI-inferred candidates live in a separate table; only deterministic
	// parsers write Endpoint facts.
	UpsertEndpointCandidates(ctx context.Context, c *EndpointCandidate) error
	ListEndpointCandidates(ctx context.Context, q EndpointCandidateQuery) ([]*EndpointCandidate, error)
	CountEndpointCandidates(ctx context.Context, q EndpointCandidateQuery) (int, error)
}

// EventStore persists scan events for replay/audit.
type EventStore interface {
	AppendEvent(ctx context.Context, ev *ScanEvent) (int64, error)
	ListEvents(ctx context.Context, scanID string, sinceSeq int64, limit int) ([]*ScanEvent, error)
	// ListEventsByType returns events of one type after sinceSeq — the
	// dense cursor for sparse feeds (asset_discovered, M5.1).
	ListEventsByType(ctx context.Context, scanID string, sinceSeq int64, evType string, limit int) ([]*ScanEvent, error)
	// ListEventsSince returns events across ALL scans after the global seq
	// cursor (the notification worker's feed, M11).
	ListEventsSince(ctx context.Context, seq int64, limit int) ([]*ScanEvent, error)
	// PruneEvents deletes events older than the cutoff (retention, ADR 0007)
	// and returns the number of removed rows.
	PruneEvents(ctx context.Context, before time.Time) (int64, error)
}

// OutputStore persists strongly typed stage output records (consumed by
// downstream stages). seq is monotonic per stage.
type OutputStore interface {
	AppendStageOutput(ctx context.Context, o *StageOutput) (int64, error)
	ListStageOutputs(ctx context.Context, stageID string, sinceSeq int64, limit int) ([]*StageOutput, error)
}

// CursorStore persists per-(stage, source) materialization cursors so batch
// slicing is restart-safe.
type CursorStore interface {
	// GetStageCursor returns the last materialized seq, or 0 if absent.
	GetStageCursor(ctx context.Context, stageID, source string) (int64, error)
	SetStageCursor(ctx context.Context, stageID, source string, seq int64) error
}

// compile-time documentation of the expected shape of a Store implementation.
var _ = func(s Store) {
	var _ ScanStore = s
	var _ StageStore = s
	var _ JobStore = s
	var _ TargetStore = s
	var _ ObservationStore = s
	var _ EndpointStore = s
	var _ EventStore = s
	var _ OutputStore = s
	var _ CursorStore = s
}
