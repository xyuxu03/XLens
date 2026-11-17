package ai

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
)

const (
	KindReconPlanner    = "recon_planner"
	ModeAnalyze         = "analyze"
	ModeAssist          = "assist"
	ReconPromptVersion  = "bounded-recon-v1"
	MaxAssistRounds     = 2
	MaxAssistTargets    = 8
	MaxAssistModelCalls = 20
	MaxAssistTokens     = 100000
)

var (
	ErrInvalidAction  = errors.New("invalid recon action")
	ErrActionConflict = errors.New("recon action is not awaiting approval")
	ErrActionExists   = errors.New("equivalent recon action already exists")
	ErrOutOfScope     = errors.New("recon action is outside the authorized scope")
	ErrBudgetExceeded = errors.New("ai run budget exceeded")
)

type ActionStatus string

const (
	ActionProposed  ActionStatus = "proposed"
	ActionApproved  ActionStatus = "approved"
	ActionRunning   ActionStatus = "running"
	ActionDone      ActionStatus = "done"
	ActionFailed    ActionStatus = "failed"
	ActionRejected  ActionStatus = "rejected"
	ActionCancelled ActionStatus = "cancelled"
)

type ActionProposal struct {
	Capability   string   `json:"capability" jsonschema:"subdomain|resolve|port|web|tls|crawl"`
	Targets      []string `json:"targets" jsonschema:"at most eight explicit authorized targets; CIDR ranges and ASNs are forbidden"`
	Rate         string   `json:"rate,omitempty" jsonschema:"slow|normal; default normal"`
	Reason       string   `json:"reason" jsonschema:"short evidence-based coverage-gap explanation"`
	EvidenceRefs []string `json:"evidence_refs" jsonschema:"asset evidence references supporting this proposal"`
}

type Action struct {
	ID            string          `json:"id"`
	RunID         string          `json:"run_id"`
	ProjectID     string          `json:"project_id"`
	Round         int             `json:"round"`
	Capability    string          `json:"capability"`
	Targets       []string        `json:"targets"`
	Rate          string          `json:"rate"`
	Reason        string          `json:"reason"`
	EvidenceRefs  []string        `json:"evidence_refs"`
	Status        ActionStatus    `json:"status"`
	ReconRunID    string          `json:"recon_run_id,omitempty"`
	ResultSummary json.RawMessage `json:"result_summary,omitempty"`
	Error         string          `json:"error,omitempty"`
	DedupeKey     string          `json:"dedupe_key"`
	InterruptID   string          `json:"-"`
	// Chat tool approvals reuse the existing action API. ToolArgs contains the
	// executable arguments and is never serialized; Preview is redacted for UI.
	UserID     string          `json:"-"`
	ToolName   string          `json:"tool_name,omitempty"`
	ToolArgs   json.RawMessage `json:"-"`
	Preview    json.RawMessage `json:"preview,omitempty"`
	Version    int             `json:"-"`
	CreatedAt  time.Time       `json:"created_at"`
	DecidedAt  *time.Time      `json:"decided_at,omitempty"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
}

type ActionAsset struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

type ActionResult struct {
	ScanID      string         `json:"scan_id"`
	Status      string         `json:"status"`
	AssetTotal  int            `json:"asset_total"`
	AssetCounts map[string]int `json:"asset_counts"`
	Assets      []ActionAsset  `json:"assets"`
}

type ActionQuery struct {
	RunID     string
	ProjectID string
	Status    ActionStatus
	Limit     int
	Offset    int
}

type AssistStore interface {
	Store
	CreateAction(context.Context, *Action) error
	GetAction(context.Context, string) (*Action, error)
	UpdateAction(context.Context, *Action) error
	ListActions(context.Context, ActionQuery) ([]*Action, error)
	FindActionByDedupeKey(context.Context, string, string) (*Action, error)
}

// CheckpointStore deliberately mirrors only the small persistence contract
// needed by the Eino adapter. It contains no Eino types.
type CheckpointStore interface {
	Get(ctx context.Context, checkpointID string) ([]byte, bool, error)
	Set(ctx context.Context, checkpointID string, checkpoint []byte) error
	Delete(ctx context.Context, checkpointID string) error
}

// ReconRunner is implemented by the existing scan service adapter. Validate
// performs the same entry-level scope/planner checks as Start without creating
// a scan. Wait only observes an existing scan and never calls a model.
type ReconRunner interface {
	Validate(ctx context.Context, action *Action) error
	Start(ctx context.Context, action *Action) (scanID string, err error)
	Wait(ctx context.Context, action *Action) (*ActionResult, error)
	Cancel(ctx context.Context, scanID string) error
}

// AssistTools is bound to one server-side AIRun. Implementations must ignore
// any project/run identifier supplied by the model and use the bound run.
type AssistTools interface {
	GetAsset(ctx context.Context, assetID string) (*asset.Asset, error)
	Propose(ctx context.Context, proposal ActionProposal) (*Action, error)
	ResolveProposal(ctx context.Context, actionID string, approved bool) (*Action, error)
}

type AssistTurn struct {
	Output          string
	PendingActionID string
	InterruptID     string
	ModelCalls      int
	InputTokens     int
	OutputTokens    int
}

type AssistAgent interface {
	Run(ctx context.Context, input string) (AssistTurn, error)
	Resume(ctx context.Context, interruptID string, approved bool) (AssistTurn, error)
}

type AssistAgentRequest struct {
	RunID           string
	Config          Config
	Tools           AssistTools
	Checkpoint      CheckpointStore
	RemainingCalls  int
	RemainingTokens int
}

type AssistAgentFactory func(context.Context, AssistAgentRequest) (AssistAgent, error)

type AssistRunResult struct {
	Run     *Run      `json:"run"`
	Actions []*Action `json:"actions"`
}
