// Package model defines the XLens Scanner Core data model: Scan, TargetSet,
// Stage, Job, Observation and related value types. It is the single source of
// truth shared by scheduler, queue, worker, storage and service layers.
//
// The package depends only on core/asset (the asset model) and never on
// ProjectDiscovery types.
package model

import (
	"context"
	"encoding/json"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// ---------------------------------------------------------------------------
// Enums
// ---------------------------------------------------------------------------

type ExecutionMode string

const (
	// ExecutionDAG retains the legacy arbitrary dependency-graph behavior for
	// advanced/custom pipelines and historical scans.
	ExecutionDAG ExecutionMode = "dag"
	// ExecutionRecipe runs persisted stages strictly in ordinal order. It is
	// the product default for recon: one bounded phase at a time, no feedback
	// re-opening and no unrelated downstream stages starting early.
	ExecutionRecipe ExecutionMode = "recipe"
)

type ScanStatus string

const (
	ScanPending    ScanStatus = "pending"
	ScanRunning    ScanStatus = "running"
	ScanPausing    ScanStatus = "pausing"
	ScanPaused     ScanStatus = "paused"
	ScanCancelling ScanStatus = "cancelling"
	ScanCompleted  ScanStatus = "completed"
	ScanFailed     ScanStatus = "failed"
	ScanCancelled  ScanStatus = "cancelled"
)

func (s ScanStatus) Terminal() bool {
	switch s {
	case ScanCompleted, ScanFailed, ScanCancelled:
		return true
	}
	return false
}

// Active reports whether the scan can still make progress.
func (s ScanStatus) Active() bool {
	switch s {
	case ScanPending, ScanRunning, ScanPausing, ScanCancelling:
		return true
	}
	return false
}

// Valid reports whether s is a known scan status.
func (s ScanStatus) Valid() bool {
	switch s {
	case ScanPending, ScanRunning, ScanPausing, ScanPaused, ScanCancelling,
		ScanCompleted, ScanFailed, ScanCancelled:
		return true
	}
	return false
}

type StageStatus string

const (
	StagePending   StageStatus = "pending"
	StageRunning   StageStatus = "running"
	StageDone      StageStatus = "done"
	StageFailed    StageStatus = "failed"
	StageCancelled StageStatus = "cancelled"
)

func (s StageStatus) Terminal() bool {
	switch s {
	case StageDone, StageFailed, StageCancelled:
		return true
	}
	return false
}

type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobLeased    JobStatus = "leased"
	JobRunning   JobStatus = "running"
	JobDone      JobStatus = "done"
	JobFailed    JobStatus = "failed"
	JobCancelled JobStatus = "cancelled"
	JobDead      JobStatus = "dead"
)

func (s JobStatus) Terminal() bool {
	switch s {
	case JobDone, JobFailed, JobCancelled, JobDead:
		return true
	}
	return false
}

type TargetType string

const (
	TargetDomain    TargetType = "domain"
	TargetSubdomain TargetType = "subdomain"
	TargetIP        TargetType = "ip"
	TargetIPRange   TargetType = "ip_range"
	TargetCIDR      TargetType = "cidr"
	TargetASN       TargetType = "asn"
	TargetURL       TargetType = "url"
)

func (t TargetType) Valid() bool {
	switch t {
	case TargetDomain, TargetSubdomain, TargetIP, TargetIPRange, TargetCIDR, TargetASN, TargetURL:
		return true
	}
	return false
}

// Expansive reports whether a target type must be expanded into smaller units
// (which requires an expansion estimate before scanning).
func (t TargetType) Expansive() bool {
	switch t {
	case TargetIPRange, TargetCIDR, TargetASN:
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Scan / Stage / Job
// ---------------------------------------------------------------------------

type ScanProgress struct {
	TotalJobs int `json:"total_jobs"`
	Queued    int `json:"queued"`
	Leased    int `json:"leased"`
	Running   int `json:"running"`
	Done      int `json:"done"`
	Failed    int `json:"failed"`
	Dead      int `json:"dead"`
	Cancelled int `json:"cancelled"`
	Findings  int `json:"findings"`
}

func (p ScanProgress) Settled() int { return p.Done + p.Failed + p.Dead + p.Cancelled }

type Scan struct {
	ID string `json:"id"`
	// Seq is the human-friendly display sequence (#1, #2, …) — stable key
	// remains the ID; the UI shows Seq (ADR 0009 product polish).
	Seq         int    `json:"seq"`
	ProjectID   string `json:"project_id"`
	TargetSetID string `json:"target_set_id"`
	// BatchID groups independent per-target scans created from one
	// multi-target submission (empty for single scans).
	BatchID string `json:"batch_id,omitempty"`
	// ScheduleID links a monitor/cron scan to its schedule (used by the
	// asset-change diff).
	ScheduleID string `json:"schedule_id,omitempty"`
	// Name/Targets are read-model decorations from the immutable target set;
	// they are not duplicated into the scan table.
	Name          string          `json:"name,omitempty"`
	Targets       []string        `json:"targets,omitempty"`
	Pipeline      string          `json:"pipeline"`
	ExecutionMode ExecutionMode   `json:"execution_mode"`
	Policy        json.RawMessage `json:"policy_snapshot,omitempty"`
	// Spec is the resolved pipeline spec snapshot for custom pipelines (ADR
	// 0010): replay/clone/review without re-resolving a mutable definition.
	Spec       json.RawMessage `json:"spec_snapshot,omitempty"`
	Status     ScanStatus      `json:"status"`
	Progress   ScanProgress    `json:"progress"`
	Error      string          `json:"error,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	StartedAt  *time.Time      `json:"started_at,omitempty"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
}

func (s *Scan) ProgressMap() map[string]any {
	b, _ := json.Marshal(s.Progress)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

// StageInput connects a stage to an input source: the scan's target set
// ("target_set") or an upstream stage name, through an explicit converter
// (empty = identity, kinds must match). It is self-describing so appended
// stages carry their own edges (ADR 0004 / 0006).
//
// A Feedback edge is only consumed when the stage re-opens for a feedback
// round (e.g. certificate SANs → DNS re-resolve); it never gates the stage's
// first materialization and is excluded from Deps.
type StageInput struct {
	From     string `json:"from"`
	Convert  string `json:"convert,omitempty"`
	Feedback bool   `json:"feedback,omitempty"`
}

// StageFeedback controls a stage's re-evaluation loop (architecture §5.4):
// when a feedback edge yields new records after the stage settled, the stage
// re-opens for another round until MaxRounds or Budget (jobs enqueued across
// feedback rounds) is exhausted.
type StageFeedback struct {
	Enabled   bool `json:"enabled"`
	MaxRounds int  `json:"max_rounds,omitempty"`
	Budget    int  `json:"budget,omitempty"`
}

// Stage is one execution of a pipeline node inside a scan. Deps holds the
// names of stages this stage depends on; a stage becomes runnable when all of
// its dependencies are terminal.
type Stage struct {
	ID         string `json:"id"`
	ScanID     string `json:"scan_id"`
	Name       string `json:"name"`
	Capability string `json:"capability"`
	// Ordinal is the stable recipe position (1-based). DAG scans may leave it
	// zero; recipe scans persist it so restart/recovery never depends on map or
	// timestamp ordering.
	Ordinal  int            `json:"ordinal"`
	Status   StageStatus    `json:"status"`
	Round    int            `json:"round"`
	Deps     []string       `json:"deps,omitempty"`
	Inputs   []StageInput   `json:"inputs,omitempty"`
	Feedback *StageFeedback `json:"feedback,omitempty"`
	Optional bool           `json:"optional,omitempty"`
	// OnFailure: "abort" (default) cancels dependents when this stage fails;
	// "continue" lets dependents run with whatever outputs exist (ADR 0010).
	OnFailure  string          `json:"on_failure,omitempty"`
	Batch      int             `json:"batch,omitempty"`
	Policy     json.RawMessage `json:"policy_snapshot,omitempty"`
	TotalJobs  int             `json:"total_jobs"`
	DoneJobs   int             `json:"done_jobs"`
	FailedJobs int             `json:"failed_jobs"`
	Findings   int             `json:"findings"`
	BudgetUsed int             `json:"budget_used"`
	Error      string          `json:"error,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	StartedAt  *time.Time      `json:"started_at,omitempty"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
}

// StageOutput is one strongly typed record produced by a stage, consumed by
// downstream stages via converters. Records are read with a seq cursor so
// materialization is incremental and restart-safe.
type StageOutput struct {
	Seq         int64  `json:"seq"`
	StageID     string `json:"stage_id"`
	ScanID      string `json:"scan_id"`
	JobID       string `json:"job_id,omitempty"`
	Attempt     int    `json:"attempt,omitempty"`
	ProducerSeq int64  `json:"producer_seq,omitempty"`
	// LeaseToken is used only to reject writes from a stale producer; it is
	// neither persisted nor exposed through the JSON read model.
	LeaseToken string          `json:"-"`
	Record     json.RawMessage `json:"record"`
	CreatedAt  time.Time       `json:"created_at"`
}

// Job is the durable unit of work. Inputs is a JSON array of strongly typed
// records whose shape is determined by InputKind (see the capability Contract).
type Job struct {
	ID         string          `json:"id"`
	ScanID     string          `json:"scan_id"`
	StageID    string          `json:"stage_id"`
	Capability string          `json:"capability"`
	InputKind  string          `json:"input_kind"`
	Inputs     json.RawMessage `json:"inputs"`
	DedupKey   string          `json:"-"`
	// Policy is the stage's policy snapshot (execution + proxy, ADR 0008),
	// stamped at materialization so the worker plane needs no store access.
	Policy      json.RawMessage `json:"policy_snapshot,omitempty"`
	Status      JobStatus       `json:"status"`
	Attempt     int             `json:"attempt"`
	MaxAttempts int             `json:"max_attempts"`
	Error       string          `json:"error,omitempty"`
	// Lease fields are queue-internal and not part of the public JSON view.
	LeaseOwner     string     `json:"-"`
	LeaseToken     string     `json:"-"`
	LeaseExpiresAt *time.Time `json:"-"`
	HeartbeatAt    *time.Time `json:"-"`
	CreatedAt      time.Time  `json:"created_at"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
}

// ---------------------------------------------------------------------------
// Targets
// ---------------------------------------------------------------------------

type TargetSet struct {
	ID        string         `json:"id"`
	ProjectID string         `json:"project_id"`
	Name      string         `json:"name"`
	Origin    string         `json:"origin"` // inline|file|asset_query
	Count     int            `json:"count"`
	ByType    map[string]int `json:"by_type,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

type Target struct {
	ID           string     `json:"id"`
	TargetSetID  string     `json:"target_set_id"`
	Seq          int        `json:"seq"`
	Type         TargetType `json:"type"`
	Value        string     `json:"value"`
	State        string     `json:"state"` // pending|expanded|done|skipped
	ExpandedFrom string     `json:"expanded_from,omitempty"`
}

const (
	TargetStatePending  = "pending"
	TargetStateExpanded = "expanded"
	TargetStateDone     = "done"
	TargetStateSkipped  = "skipped"
)

// ---------------------------------------------------------------------------
// Observations / endpoints / events
// ---------------------------------------------------------------------------

// Observation is an append-only record of what a scan observed about a subject
// at a point in time. Assets hold the latest state; observations hold the
// timeline used for rescan diffing and change detection.
type Observation struct {
	ID           string         `json:"id"`
	ScanID       string         `json:"scan_id"`
	StageID      string         `json:"stage_id"`
	Capability   string         `json:"capability"`
	SubjectType  asset.Type     `json:"subject_type"`
	SubjectValue string         `json:"subject_value"`
	State        string         `json:"state"` // open|closed|alive|dead|new|gone|present
	Attrs        map[string]any `json:"attrs,omitempty"`
	ObservedAt   time.Time      `json:"observed_at"`
}

type Endpoint struct {
	ID          string  `json:"id"`
	ProjectID   string  `json:"project_id"`
	Method      string  `json:"method"`
	URL         string  `json:"url"`
	Params      []Param `json:"params,omitempty"`
	ContentType string  `json:"content_type,omitempty"`
	StatusCode  int     `json:"status_code,omitempty"`
	// AuthRequired marks endpoints that demand authentication (observed
	// 401/403). Agents use it to skip unauthenticated endpoints or to focus
	// auth-bypass testing; false means unknown or public.
	AuthRequired bool      `json:"auth_required,omitempty"`
	Source       string    `json:"source"`     // openapi|graphql|katana|js|form|response|manual
	Confidence   string    `json:"confidence"` // authoritative|candidate|weak
	From         string    `json:"from,omitempty"`
	FirstSeen    time.Time `json:"first_seen"`
	LastSeen     time.Time `json:"last_seen"`
}

type Param struct {
	Name string `json:"name"`
	In   string `json:"in,omitempty"` // query|path|body|header
	Type string `json:"type,omitempty"`
}

type ScanEvent struct {
	Seq       int64          `json:"seq"`
	ScanID    string         `json:"scan_id"`
	Type      string         `json:"type"`
	Payload   map[string]any `json:"payload,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// ---------------------------------------------------------------------------
// Capability execution contract
// ---------------------------------------------------------------------------

// EmitFunc streams a finding into the asset/observation pipeline.
type EmitFunc func(ctx context.Context, f asset.Finding) error

// Executor runs a single Job. Capability names the executor; the executor is
// responsible for decoding Job.Inputs according to Job.InputKind.
type Executor interface {
	Capability() string
	Execute(ctx context.Context, job *Job, emit EmitFunc) error
}
