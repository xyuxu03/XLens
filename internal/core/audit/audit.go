// Package audit records security-relevant operations (批次 5): who did what
// to which object, when, from where. The write path is fire-and-forget — a
// failed audit record never fails the audited operation. Reading and selected
// deletion are system_admin-only (REST /audit-logs + console page).
//
// Actor attribution: the REST auth middleware and the /mcp gate stash the
// principal into the request context (WithActor); service-level records read
// it back (ActorFrom), so the same service call is attributed correctly from
// the console (JWT user), the agent (static token / MCP token), or falls
// back to "system" (stdio MCP, background jobs).
package audit

import (
	"context"
	"time"
)

// Actor kinds.
const (
	KindUser   = "user"
	KindAgent  = "agent"
	KindSystem = "system"
)

// Actions. Kept as flat strings (grep-friendly) rather than an enum.
const (
	ActionLoginSuccess = "login_success"
	ActionLoginFailed  = "login_failed"
	ActionRegistered   = "registered"
	ActionUserCreated  = "user_created"
	ActionUserUpdated  = "user_updated"
	ActionUserDeleted  = "user_deleted"
	// MCP agent-token lifecycle. Names carry "Token" so gosec flags them;
	// they are action strings, not credentials.
	ActionMCPTokenIssued   = "mcp_token_issued"   // #nosec G101 -- action name, not a credential
	ActionMCPTokenRevoked  = "mcp_token_revoked"  // #nosec G101 -- action name, not a credential
	ActionMCPTokensToggled = "mcp_tokens_toggled" // #nosec G101 -- action name, not a credential
	ActionMCPToolCall      = "mcp_tool_call"

	ActionScopeUpdated   = "project_scope_updated"
	ActionEgressUpdated  = "project_egress_updated"
	ActionAuthUpdated    = "project_auth_updated"
	ActionProjectCreated = "project_created"
	ActionProjectDeleted = "project_deleted"
	ActionScanCreated    = "scan_created"
	ActionScanDeleted    = "scan_deleted"

	ActionChannelCreated = "channel_created"
	ActionChannelUpdated = "channel_updated"
	ActionChannelDeleted = "channel_deleted"

	ActionProxyCreated        = "proxy_created"
	ActionProxyUpdated        = "proxy_updated"
	ActionProxyDeleted        = "proxy_deleted"
	ActionProxyDefaultUpdated = "proxy_default_updated"
	ActionCaptureUpdated      = "capture_updated" // #nosec G101 -- action name, not a credential
	ActionAuditLogsDeleted    = "audit_logs_deleted"
)

// Entry is one audit record.
type Entry struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	Actor      string    `json:"actor"`
	ActorKind  string    `json:"actor_kind"`
	Action     string    `json:"action"`
	ObjectType string    `json:"object_type,omitempty"`
	ObjectID   string    `json:"object_id,omitempty"`
	// Detail is a compact human-readable note (subject name, changed
	// fields, channel kind). Not a full request dump — audit is a signal,
	// not a payload archive.
	Detail string `json:"detail,omitempty"`
	IP     string `json:"ip,omitempty"`
}

// Query filters the audit log read path.
type Query struct {
	Action     string
	Actor      string
	ObjectType string
	ObjectID   string
	Since      *time.Time
	Until      *time.Time
	Limit      int
	Offset     int
}

// Store persists audit entries.
type Store interface {
	RecordAudit(ctx context.Context, e *Entry) error
	ListAudit(ctx context.Context, q Query) ([]*Entry, error)
	CountAudit(ctx context.Context, q Query) (int, error)
	// DeleteAudit removes only the explicitly selected entries.
	DeleteAudit(ctx context.Context, ids []string) (int64, error)
	// PruneAudit deletes entries older than the cutoff (rides the
	// events.retention_days janitor) and returns the removed count.
	PruneAudit(ctx context.Context, before time.Time) (int64, error)
}

type actorKey struct{}

// WithActor returns a context carrying the audit actor.
func WithActor(ctx context.Context, actor, kind string) context.Context {
	if actor == "" {
		return ctx
	}
	if kind == "" {
		kind = KindUser
	}
	return context.WithValue(ctx, actorKey{}, [2]string{actor, kind})
}

// ActorFrom extracts the actor from the context: (name, kind). Falls back
// to ("system", KindSystem) for unattributed calls (stdio MCP, background).
func ActorFrom(ctx context.Context) (string, string) {
	if ctx != nil {
		if v, ok := ctx.Value(actorKey{}).([2]string); ok && v[0] != "" {
			return v[0], v[1]
		}
	}
	return "system", KindSystem
}
