// Package ai implements XLens' optional, evidence-driven exposure-analysis
// features. It deliberately has no scanner, task-engine or multi-agent logic.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
)

const (
	KindServiceInsight   = "service_insight"
	PromptVersion        = "service-insight-v1"
	VerificationInferred = "inferred"
)

var (
	ErrDisabled       = errors.New("ai is disabled or not configured")
	ErrInvalidInput   = errors.New("invalid ai input")
	ErrInvalidModel   = errors.New("invalid model response")
	ErrEvidenceNeeded = errors.New("model response has no valid evidence reference")
)

type RunStatus string

const (
	RunPending         RunStatus = "pending"
	RunRunning         RunStatus = "running"
	RunWaitingApproval RunStatus = "waiting_approval"
	RunWaitingAction   RunStatus = "waiting_action"
	RunCompleted       RunStatus = "completed"
	RunFailed          RunStatus = "failed"
	RunCancelled       RunStatus = "cancelled"
	RunInterrupted     RunStatus = "interrupted"
)

type Run struct {
	ID            string     `json:"id"`
	ProjectID     string     `json:"project_id"`
	ScanID        string     `json:"scan_id,omitempty"`
	AssetID       string     `json:"asset_id,omitempty"`
	Kind          string     `json:"kind"`
	Mode          string     `json:"mode"`
	Status        RunStatus  `json:"status"`
	Provider      string     `json:"provider"`
	Model         string     `json:"model"`
	PromptVersion string     `json:"prompt_version"`
	ActionRound   int        `json:"action_round"`
	Summary       string     `json:"summary,omitempty"`
	ModelCalls    int        `json:"model_calls"`
	InputTokens   int        `json:"input_tokens"`
	OutputTokens  int        `json:"output_tokens"`
	CacheHit      bool       `json:"cache_hit"`
	Error         string     `json:"error,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
}

type Insight struct {
	ID            string          `json:"id"`
	RunID         string          `json:"run_id"`
	ProjectID     string          `json:"project_id"`
	AssetID       string          `json:"asset_id"`
	Kind          string          `json:"kind"`
	Summary       string          `json:"summary"`
	Labels        []string        `json:"labels"`
	Confidence    string          `json:"confidence"`
	Verification  string          `json:"verification"`
	EvidenceRefs  []string        `json:"evidence_refs"`
	Payload       json.RawMessage `json:"payload"`
	Provider      string          `json:"provider"`
	Model         string          `json:"model"`
	PromptVersion string          `json:"prompt_version"`
	EvidenceHash  string          `json:"evidence_hash"`
	CreatedAt     time.Time       `json:"created_at"`
}

type RunQuery struct {
	ProjectID string
	AssetID   string
	Limit     int
	Offset    int
}

type InsightQuery struct {
	ProjectID string
	AssetID   string
	Limit     int
	Offset    int
}

type Store interface {
	CreateRun(context.Context, *Run) error
	GetRun(context.Context, string) (*Run, error)
	UpdateRun(context.Context, *Run) error
	ListRuns(context.Context, RunQuery) ([]*Run, error)
	CreateInsight(context.Context, *Insight) error
	GetInsight(context.Context, string) (*Insight, error)
	ListInsights(context.Context, InsightQuery) ([]*Insight, error)
	FindCachedInsight(ctx context.Context, projectID, assetID, evidenceHash, provider, model, promptVersion string) (*Insight, error)
	FindCachedInsightKind(ctx context.Context, projectID, assetID, kind, evidenceHash, provider, model, promptVersion string) (*Insight, error)
}

type SettingsStore interface {
	GetSetting(ctx context.Context, key string) (value string, set bool, err error)
	SetSetting(ctx context.Context, key, value string) error
}

type AssetReader interface {
	GetAsset(ctx context.Context, id string) (*asset.Asset, error)
}

type CompletionRequest struct {
	System          string `json:"system"`
	Input           string `json:"input"`
	MaxOutputTokens int    `json:"max_output_tokens"`
}

type CompletionResult struct {
	Content      string `json:"content"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}

type Completer interface {
	Complete(ctx context.Context, req CompletionRequest) (CompletionResult, error)
}

type ModelFactory func(Config) (Completer, error)

type AnalyzeResult struct {
	Run     *Run     `json:"run"`
	Insight *Insight `json:"insight"`
}
