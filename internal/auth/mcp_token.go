package auth

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/user"
)

// ErrMCPDisabled is returned by the /mcp gate when an operator has switched
// the MCP service off from the console.
var ErrMCPDisabled = errors.New("MCP service is disabled")

// MCPTokenService issues and validates console-minted MCP agent credentials
// and owns the MCP on/off switch. The static master token and user JWTs stay
// valid independently (architecture §11 "同一 Bearer").
type MCPTokenService struct {
	store user.MCPTokenStore
	// enabled is the runtime switch; nil store means token issuance is off
	// (account system or DB unavailable) and the legacy static token governs.
	mu      sync.RWMutex
	enabled bool
	now     func() time.Time
}

// NewMCPTokenService builds the service over the token store. enabled starts
// true (the platform ships with MCP available, as before).
func NewMCPTokenService(store user.MCPTokenStore) *MCPTokenService {
	return &MCPTokenService{store: store, enabled: true, now: time.Now}
}

// Available reports whether token persistence is wired.
func (s *MCPTokenService) Available() bool { return s != nil && s.store != nil }

// Enabled reports the current MCP service switch (defaults true when the
// service is not wired, preserving the pre-toggle behaviour).
func (s *MCPTokenService) Enabled() bool {
	if s == nil {
		return true
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.enabled
}

// SetEnabled flips the MCP service switch.
func (s *MCPTokenService) SetEnabled(v bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled = v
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
	if !s.Available() || plaintext == "" {
		return "", false
	}
	hash := user.HashMCPToken(plaintext)
	t, err := s.store.ValidateMCPToken(ctx, hash)
	if err != nil || t == nil {
		return "", false
	}
	_ = s.store.TouchMCPToken(ctx, hash, s.now().UTC())
	return t.Name, true
}

// looks like a console token?
func looksLikeConsoleMCPToken(token string) bool {
	return len(token) > len(user.MCPTokenPrefix) && token[:len(user.MCPTokenPrefix)] == user.MCPTokenPrefix
}
