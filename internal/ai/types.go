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
	ErrMaxTurns       = errors.New("max_turns_exceeded")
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
	ID               string     `json:"id"`
	ProjectID        string     `json:"project_id"`
	ScanID           string     `json:"scan_id,omitempty"`
	AssetID          string     `json:"asset_id,omitempty"`
	Kind             string     `json:"kind"`
	Mode             string     `json:"mode"`
	Status           RunStatus  `json:"status"`
	Provider         string     `json:"provider"`
	Model            string     `json:"model"`
	PromptVersion    string     `json:"prompt_version"`
	ActionRound      int        `json:"action_round"`
	Summary          string     `json:"summary,omitempty"`
	ModelCalls       int        `json:"model_calls"`
	InputTokens      int        `json:"input_tokens"`
	OutputTokens     int        `json:"output_tokens"`
	CacheHit         bool       `json:"cache_hit"`
	Error            string     `json:"error,omitempty"`
	TokenUsageSource string     `json:"token_usage_source,omitempty"`
	Version          int        `json:"-"`
	UserID           string     `json:"-"`
	CreatedAt        time.Time  `json:"created_at"`
	StartedAt        *time.Time `json:"started_at,omitempty"`
	FinishedAt       *time.Time `json:"finished_at,omitempty"`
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

	// Chat transcript: the console reloads it on mount so a refresh no longer
	// loses the conversation. Only an explicit clear removes it.
	AppendChatMessage(ctx context.Context, m *StoredChatMessage) error
	ListChatMessages(ctx context.Context, conversationID string, limit int) ([]*StoredChatMessage, error)
	ClearChatMessages(ctx context.Context, conversationID string) (int, error)
}

// OwnedChatStore binds transcripts to the authenticated principal and the
// immutable chat project scope. Legacy Store implementations remain useful in
// unit tests and unauthenticated local embeddings; authenticated API traffic
// requires this interface.
type OwnedChatStore interface {
	AppendOwnedChatMessage(ctx context.Context, m *StoredChatMessage) error
	ListOwnedChatMessages(ctx context.Context, userID, projectID, conversationID string, limit int) ([]*StoredChatMessage, error)
	ClearOwnedChatMessages(ctx context.Context, userID, projectID, conversationID string) (int, error)
}

// RunCompletionStore makes result creation and terminal Run CAS one SQLite
// transaction. Implementations must reject completion of a cancelled run.
type AtomicJSEndpointSink interface {
	JSEndpointSink
	AtomicJSEndpointSink()
}

type RunCompletionStore interface {
	CompleteInsightRun(ctx context.Context, run *Run, insight *Insight) error
	CompleteJSRun(ctx context.Context, run *Run, insight *Insight, endpoints []JSEndpoint) (int, error)
	CompleteCachedJSRun(ctx context.Context, run *Run, endpoints []JSEndpoint) (int, error)
	ReplayJSRun(ctx context.Context, run *Run, endpoints []JSEndpoint) (int, error)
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

// CompletionStream is an incremental model response. Recv returns io.EOF when
// the stream is exhausted; Close is always safe to call.
type CompletionStream interface {
	Recv() (CompletionResult, error)
	Close()
}

// Streamer is implemented by completers that can deliver tokens as they are
// generated. Chat falls back to Complete when a completer does not implement
// it, so streaming stays an optimisation rather than a requirement.
type Streamer interface {
	Stream(ctx context.Context, req CompletionRequest) (CompletionStream, error)
}

// ChatEventType tags one server-sent event of a streaming chat turn.
type ChatEventType string

const (
	// ChatEventDelta carries newly generated answer text.
	ChatEventDelta ChatEventType = "delta"
	// ChatEventTool reports one tool call that has finished executing.
	ChatEventTool ChatEventType = "tool"
	// ChatEventDone is terminal: it carries the complete response.
	ChatEventDone ChatEventType = "done"
	// ChatEventError is terminal: the turn failed.
	ChatEventError ChatEventType = "error"
)

// ChatEvent is one event pushed to the console while a chat turn runs. The
// transport (SSE) is the API layer's concern; this type is transport-neutral.
type ChatEvent struct {
	Type     ChatEventType `json:"type"`
	Text     string        `json:"text,omitempty"`
	ToolCall *ChatToolCall `json:"tool_call,omitempty"`
	Response *ChatResponse `json:"response,omitempty"`
	Error    string        `json:"error,omitempty"`
}

type ModelFactory func(Config) (Completer, error)

type AnalyzeResult struct {
	Run     *Run     `json:"run"`
	Insight *Insight `json:"insight"`
}
