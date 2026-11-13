package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/platform"
)

const toolEnabledSettingPrefix = "mcp.tool."

var (
	// ErrMCPDisabled is shared with the existing HTTP gate.
	ErrMCPDisabled    = auth.ErrMCPDisabled
	ErrToolDisabled   = errors.New("mcp tool is disabled")
	ErrViewerReadOnly = errors.New("viewer role is read-only")
	ErrUnknownTool    = errors.New("unknown mcp tool")
)

// ToolPolicy combines immutable catalog metadata with the current per-tool
// switch. Enabled is independent of the global switch.
type ToolPolicy struct {
	ToolDescriptor
	Enabled bool `json:"enabled"`
}

// PolicyConfig is the public Go/REST-friendly representation of MCP policy.
type PolicyConfig struct {
	Enabled    bool         `json:"enabled"`
	Persistent bool         `json:"persistent"`
	Tools      []ToolPolicy `json:"tools"`
}

// Policy owns the global switch, per-tool switches and call-level audit. It
// reuses contract.SettingsStore and platform.AuditService; without persistence
// it retains process-local state so minimal embedders keep working.
type Policy struct {
	store contract.SettingsStore
	audit *platform.AuditService

	mu      sync.RWMutex
	enabled bool
	tools   map[string]bool
}

// NewPolicy builds policy over the settings and audit services already wired
// into svc. Real DB-backed Services persist all switches; minimal services
// degrade to process-local state.
func NewPolicy(svc *service.Services) *Policy {
	if svc == nil {
		return NewPolicyWithStore(nil, nil)
	}
	return NewPolicyWithStore(svc.RuntimeSettings(), svc.Audit)
}

// NewPolicyWithStore is the explicit injection form for embedders and tests.
// store may be nil; auditService may be nil (auditing then becomes a no-op).
func NewPolicyWithStore(store contract.SettingsStore, auditService *platform.AuditService) *Policy {
	p := &Policy{store: store, audit: auditService, enabled: true, tools: make(map[string]bool, len(toolCatalog))}
	for _, tool := range toolCatalog {
		p.tools[tool.Name] = tool.DefaultEnabled
	}
	return p
}

// Persistent reports whether switches survive process restarts.
func (p *Policy) Persistent() bool { return p != nil && p.store != nil }

// Enabled returns the effective global switch, falling back to the last local
// value if the settings store cannot be read.
func (p *Policy) Enabled(ctx context.Context) bool {
	if p == nil {
		return true
	}
	p.mu.RLock()
	fallback := p.enabled
	p.mu.RUnlock()
	enabled, _ := p.readBool(ctx, auth.SettingMCPEnabled, fallback)
	return enabled
}

// SetEnabled updates the global switch. When persistence is available, local
// state changes only after the settings write succeeds.
func (p *Policy) SetEnabled(ctx context.Context, enabled bool) error {
	if p == nil {
		return nil
	}
	if p.store != nil {
		if err := p.store.SetSetting(ctx, auth.SettingMCPEnabled, strconv.FormatBool(enabled)); err != nil {
			return fmt.Errorf("persist MCP enabled policy: %w", err)
		}
	}
	p.mu.Lock()
	p.enabled = enabled
	p.mu.Unlock()
	return nil
}

// SetToolEnabled updates one catalogued tool switch.
func (p *Policy) SetToolEnabled(ctx context.Context, name string, enabled bool) error {
	if p == nil {
		return ErrUnknownTool
	}
	if _, ok := LookupTool(name); !ok {
		return fmt.Errorf("%w: %s", ErrUnknownTool, bounded(name, 128))
	}
	if p.store != nil {
		if err := p.store.SetSetting(ctx, toolEnabledSettingPrefix+name+".enabled", strconv.FormatBool(enabled)); err != nil {
			return fmt.Errorf("persist MCP tool policy: %w", err)
		}
	}
	p.mu.Lock()
	p.tools[name] = enabled
	p.mu.Unlock()
	return nil
}

// Config returns global and per-tool configuration for management routes.
// Unlike the enforcement path, it surfaces persistence errors to the caller.
func (p *Policy) Config(ctx context.Context) (PolicyConfig, error) {
	if p == nil {
		return PolicyConfig{}, nil
	}
	p.mu.RLock()
	fallback := p.enabled
	p.mu.RUnlock()
	enabled, err := p.readBool(ctx, auth.SettingMCPEnabled, fallback)
	if err != nil {
		return PolicyConfig{}, fmt.Errorf("read MCP enabled policy: %w", err)
	}
	cfg := PolicyConfig{Enabled: enabled, Persistent: p.Persistent(), Tools: make([]ToolPolicy, 0, len(toolCatalog))}
	for _, descriptor := range toolCatalog {
		p.mu.RLock()
		fallback = p.tools[descriptor.Name]
		p.mu.RUnlock()
		toolEnabled, readErr := p.readBool(ctx, toolEnabledSettingPrefix+descriptor.Name+".enabled", fallback)
		if readErr != nil {
			return PolicyConfig{}, fmt.Errorf("read MCP tool policy %s: %w", descriptor.Name, readErr)
		}
		cfg.Tools = append(cfg.Tools, ToolPolicy{ToolDescriptor: descriptor, Enabled: toolEnabled})
	}
	return cfg, nil
}

func (p *Policy) readBool(ctx context.Context, key string, fallback bool) (bool, error) {
	if p.store == nil {
		return fallback, nil
	}
	raw, set, err := p.store.GetSetting(ctx, key)
	if err != nil {
		return fallback, err
	}
	if !set {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback, fmt.Errorf("invalid boolean setting %s: %w", key, err)
	}
	return value, nil
}

func (p *Policy) toolEnabled(ctx context.Context, name string) bool {
	p.mu.RLock()
	fallback, ok := p.tools[name]
	p.mu.RUnlock()
	if !ok {
		fallback = false
	}
	enabled, _ := p.readBool(ctx, toolEnabledSettingPrefix+name+".enabled", fallback)
	return enabled
}

// Middleware returns the single go-sdk receiving interceptor for tools/call.
// It centralizes global/per-tool enablement, viewer read-only enforcement,
// outcome/duration measurement and audit; individual tool handlers have no
// duplicated policy code.
func (p *Policy) Middleware() sdkmcp.Middleware {
	return func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
		return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			call, ok := req.(*sdkmcp.CallToolRequest)
			if !ok || call.Params == nil {
				return next(ctx, method, req)
			}

			started := time.Now()
			name := bounded(call.Params.Name, 128)
			paramsHash, projectID := safeArgumentMetadata(call.Params.Arguments)
			outcome := audit.OutcomeError
			reason := ""
			defer func() {
				sessionID := ""
				// CallToolRequest.Session is a typed pointer; using the Session
				// interface alone would not detect its nil value in direct uses.
				if call.Session != nil {
					sessionID = bounded(call.Session.ID(), 256)
				}
				detail := audit.ToolCallDetail{
					Outcome: outcome, DurationMS: time.Since(started).Milliseconds(),
					Transport: transportFromContext(ctx), SessionID: sessionID, Reason: reason,
					ParamsSHA256: paramsHash, ProjectID: projectID,
				}
				p.recordCall(ctx, name, detail)
			}()

			if !p.Enabled(ctx) {
				outcome, reason = audit.OutcomeDenied, "global_disabled"
				return nil, fmt.Errorf("%w", ErrMCPDisabled)
			}
			descriptor, known := LookupTool(name)
			if known && !p.toolEnabled(ctx, name) {
				outcome, reason = audit.OutcomeDenied, "tool_disabled"
				return nil, fmt.Errorf("%w: %s", ErrToolDisabled, name)
			}
			if principal, present := auth.MCPPrincipalFromContext(ctx); present {
				if principal.Kind == user.RoleViewer && known && descriptor.Mutating {
					outcome, reason = audit.OutcomeDenied, "viewer_read_only"
					return nil, fmt.Errorf("%w: %s", ErrViewerReadOnly, name)
				}
				if principal.AllowedTools != nil {
					allowed := false
					for _, toolName := range principal.AllowedTools {
						if toolName == name {
							allowed = true
							break
						}
					}
					if !allowed {
						outcome, reason = audit.OutcomeDenied, "token_tool_denied"
						return nil, fmt.Errorf("%w: %s", ErrToolDisabled, name)
					}
				}
			}

			result, err := next(ctx, method, req)
			if err == nil {
				outcome = audit.OutcomeSuccess
				if callResult, ok := result.(*sdkmcp.CallToolResult); ok && callResult != nil && callResult.IsError {
					outcome = audit.OutcomeError
				}
			}
			return result, err
		}
	}
}

func (p *Policy) recordCall(ctx context.Context, name string, detail audit.ToolCallDetail) {
	if p == nil || p.audit == nil {
		return
	}
	p.audit.Record(ctx, audit.ActionMCPToolCall, "mcp_tool", name, detail.String())
}

// safeArgumentMetadata never returns the argument body. The SHA-256 digest is
// fixed size; project_id is explicitly allowlisted and length-bounded.
func safeArgumentMetadata(arguments json.RawMessage) (hash, projectID string) {
	if len(arguments) == 0 {
		return "", ""
	}
	digest := sha256.Sum256(arguments)
	hash = hex.EncodeToString(digest[:])
	var input struct {
		ProjectID string `json:"project_id"`
	}
	if json.Unmarshal(arguments, &input) == nil {
		projectID = bounded(input.ProjectID, 128)
	}
	return hash, projectID
}

func bounded(value string, maxRunes int) string {
	value = strings.TrimSpace(value)
	if len(value) <= maxRunes {
		return value
	}
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes])
}
