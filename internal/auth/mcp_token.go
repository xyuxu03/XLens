package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/user"
)

// ErrMCPDisabled is returned by the /mcp gate when an operator has switched
// the MCP service off from the console.
var ErrMCPDisabled = errors.New("MCP service is disabled")

// SettingMCPEnabled is the shared runtime-settings key for the global MCP
// switch. The token service (existing REST gate) and tool policy middleware
// deliberately use the same key so either management path updates both.
const SettingMCPEnabled = "mcp.enabled"

// mcpSettingsStore is the subset of service.SettingsStore needed here. Keeping
// the local interface avoids an auth → service dependency while allowing the
// existing DB/memory settings stores to be reused directly.
type mcpSettingsStore interface {
	GetSetting(ctx context.Context, key string) (value string, set bool, err error)
	SetSetting(ctx context.Context, key, value string) error
}

// MCPTokenService issues and validates console-minted MCP agent credentials
// and owns the MCP on/off switch. User JWTs stay valid independently
// (architecture §11 "同一 Bearer").
type MCPTokenService struct {
	store    user.MCPTokenStore
	settings mcpSettingsStore
	// enabled is the runtime switch; nil store means token issuance is off
	// (account system or DB unavailable).
	mu      sync.RWMutex
	enabled bool
	now     func() time.Time
}

// NewMCPTokenService builds the service over the token store. enabled starts
// true (the platform ships with MCP available, as before).
func NewMCPTokenService(store user.MCPTokenStore) *MCPTokenService {
	s := &MCPTokenService{store: store, enabled: true, now: time.Now}
	if settings, ok := store.(mcpSettingsStore); ok {
		s.settings = settings
	}
	return s
}

// Available reports whether token persistence is wired.
func (s *MCPTokenService) Available() bool { return s != nil && s.store != nil }

// Enabled reports the current MCP service switch (defaults true when the
// service is not wired, preserving the pre-toggle behaviour). A settings value
// is read on each check so policy updates made through another service
// instance take effect without a restart; the in-memory value is the fallback
// if persistence is temporarily unavailable.
func (s *MCPTokenService) Enabled() bool {
	if s == nil {
		return true
	}
	if s.settings != nil {
		if raw, set, err := s.settings.GetSetting(context.Background(), SettingMCPEnabled); err == nil && set {
			if persisted, parseErr := strconv.ParseBool(raw); parseErr == nil {
				s.mu.Lock()
				s.enabled = persisted
				s.mu.Unlock()
			}
		}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.enabled
}

// SetEnabled flips the MCP service switch and persists it when the token store
// also implements the shared settings interface. The historical no-result API
// is retained: the runtime switch still changes if the best-effort write fails.
func (s *MCPTokenService) SetEnabled(v bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.enabled = v
	s.mu.Unlock()
	if s.settings != nil {
		_ = s.settings.SetSetting(context.Background(), SettingMCPEnabled, strconv.FormatBool(v))
	}
}

// IssuedToken is the one-time plaintext result of issuance.
type IssuedToken struct {
	// ID is the persisted token row id (audit object reference, revocation).
	ID        string
	Name      string
	Plaintext string
}

// Issue mints a new token for name and persists only its hash.
func (s *MCPTokenService) Issue(ctx context.Context, name string) (*IssuedToken, error) {
	if !s.Available() {
		return nil, errors.New("mcp token store not configured")
	}
	if name == "" {
		name = "mcp"
	}
	plaintext, hash, err := user.NewMCPToken()
	if err != nil {
		return nil, fmt.Errorf("mint token: %w", err)
	}
	id := "mcptok_" + uuid.NewString()
	if err := s.store.CreateMCPToken(ctx, id, name, hash, s.now().UTC()); err != nil {
		return nil, err
	}
	return &IssuedToken{ID: id, Name: name, Plaintext: plaintext}, nil
}

// IssueOptions constrains a new agent credential. AllowedTools nil inherits
// the global tool policy; a non-nil empty list denies every tool.
type IssueOptions struct {
	AllowedTools []string
	ExpiresAt    *time.Time
}

// MCPTokenPolicyPatch carries the optional fields a PATCH may update. A nil
// field means "leave the stored value untouched"; a non-nil field means
// "update to this value" (including clearing it: AllowedTools = &[]string{}
// narrows the token to zero tools, ExpiresAt = nil-pointer is not
// representable here — use a far-future zero to clear expiry explicitly).
//
// This distinguishes "field absent from the request" from "field present and
// empty/null" — the distinction UpdatePolicy could not make, which let a
// partial PATCH silently re-enable a token or wipe its tool allowlist.
type MCPTokenPolicyPatch struct {
	AllowedTools *[]string
	ExpiresAt    *time.Time
	Disabled     *bool
}

func (s *MCPTokenService) IssueWithOptions(ctx context.Context, name string, options IssueOptions) (*IssuedToken, error) {
	if options.ExpiresAt != nil && !options.ExpiresAt.After(s.now()) {
		return nil, errors.New("token expiry must be in the future")
	}
	issued, err := s.Issue(ctx, name)
	if err != nil {
		return nil, err
	}
	if store, ok := s.store.(user.MCPTokenPolicyStore); ok {
		if err := store.UpdateMCPTokenPolicy(ctx, issued.ID, options.AllowedTools, options.ExpiresAt, false); err != nil {
			_ = s.store.DeleteMCPToken(ctx, issued.ID)
			return nil, err
		}
	}
	return issued, nil
}

func (s *MCPTokenService) UpdatePolicy(ctx context.Context, id string, options IssueOptions, disabled bool) error {
	if options.ExpiresAt != nil && !options.ExpiresAt.After(s.now()) {
		return errors.New("token expiry must be in the future")
	}
	store, ok := s.store.(user.MCPTokenPolicyStore)
	if !ok {
		return errors.New("mcp token policy store not configured")
	}
	return store.UpdateMCPTokenPolicy(ctx, id, options.AllowedTools, options.ExpiresAt, disabled)
}

// PatchPolicy applies a partial update: only fields present in the patch are
// written, so a PATCH that sets allowed_tools does not also clear the
// token's expiry or re-enable it. See MCPTokenPolicyPatch for the semantics.
func (s *MCPTokenService) PatchPolicy(ctx context.Context, id string, patch MCPTokenPolicyPatch) error {
	if patch.ExpiresAt != nil && !patch.ExpiresAt.After(s.now()) {
		return errors.New("token expiry must be in the future")
	}
	patchStore, ok := s.store.(MCPTokenPolicyPatchStore)
	if ok {
		return patchStore.PatchMCPTokenPolicy(ctx, id, patch.AllowedTools, patch.ExpiresAt, patch.Disabled)
	}
	// Compatibility fallback: read the current row, apply the patch in
	// memory, then write the full row back via UpdateMCPTokenPolicy.
	current, err := s.store.ListMCPTokens(ctx)
	if err != nil {
		return err
	}
	var token *user.MCPToken
	for _, t := range current {
		if t.ID == id {
			token = t
			break
		}
	}
	if token == nil {
		return user.ErrMCPTokenNotFound
	}
	allowed := token.AllowedTools
	if patch.AllowedTools != nil {
		allowed = *patch.AllowedTools
	}
	expires := token.ExpiresAt
	if patch.ExpiresAt != nil {
		expires = patch.ExpiresAt
	}
	disabled := token.Disabled
	if patch.Disabled != nil {
		disabled = *patch.Disabled
	}
	store, ok := s.store.(user.MCPTokenPolicyStore)
	if !ok {
		return errors.New("mcp token policy store not configured")
	}
	return store.UpdateMCPTokenPolicy(ctx, id, allowed, expires, disabled)
}

// MCPTokenPolicyPatchStore is implemented by stores that can apply a partial
// policy update in one statement. Stores that do not implement it fall back
// to the read-merge-write path in PatchPolicy.
type MCPTokenPolicyPatchStore interface {
	PatchMCPTokenPolicy(ctx context.Context, id string, allowedTools *[]string, expiresAt *time.Time, disabled *bool) error
}

// List returns issued tokens (never the hash).
func (s *MCPTokenService) List(ctx context.Context) ([]*user.MCPToken, error) {
	if !s.Available() {
		return nil, nil
	}
	return s.store.ListMCPTokens(ctx)
}

// Revoke deletes a token by id.
func (s *MCPTokenService) Revoke(ctx context.Context, id string) error {
	if !s.Available() {
		return user.ErrMCPTokenNotFound
	}
	return s.store.DeleteMCPToken(ctx, id)
}

// Authorize validates a plaintext console-issued token (xlens_ prefix) and
// refreshes its last-used stamp. Returns the token name on success.
func (s *MCPTokenService) Authorize(ctx context.Context, plaintext string) (string, bool) {
	token, ok := s.AuthorizeToken(ctx, plaintext)
	if !ok {
		return "", false
	}
	return token.Name, true
}

// AuthorizeToken returns the full policy row after checking revocation,
// disablement and expiry. The plaintext itself is never persisted.
func (s *MCPTokenService) AuthorizeToken(ctx context.Context, plaintext string) (*user.MCPToken, bool) {
	if !s.Available() || plaintext == "" {
		return nil, false
	}
	hash := user.HashMCPToken(plaintext)
	t, err := s.store.ValidateMCPToken(ctx, hash)
	if err != nil || t == nil || t.Disabled {
		return nil, false
	}
	if t.ExpiresAt != nil && !t.ExpiresAt.After(s.now()) {
		return nil, false
	}
	_ = s.store.TouchMCPToken(ctx, hash, s.now().UTC())
	return t, true
}

// looks like a console token?
func looksLikeConsoleMCPToken(token string) bool {
	return len(token) > len(user.MCPTokenPrefix) && token[:len(user.MCPTokenPrefix)] == user.MCPTokenPrefix
}
