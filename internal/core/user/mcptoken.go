// Package user defines the XLens account model, its roles, the persisted
// MCP agent credentials, and the persistence contracts consumed by the auth
// service (REST login/registration, MCP token issuance) and the CLI user
// manager. The storage layer provides SQLite and in-memory implementations.
package user

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"
)

// MCPTokenPrefix marks console-issued MCP agent tokens so the gate can route
// them to the store lookup (the static master token has no prefix).
const MCPTokenPrefix = "xlens_"

// MCPToken is a non-interactive agent credential for the /mcp endpoint. Only
// the SHA-256 hash is persisted; the plaintext is returned exactly once at
// issuance and never recoverable afterwards.
type MCPToken struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	CreatedAt    time.Time  `json:"created_at"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	AllowedTools []string   `json:"allowed_tools"` // nil = all tools; non-nil empty = deny all
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	Disabled     bool       `json:"disabled"`
}

// MCPTokenPolicyStore is an optional extension for per-token authorization.
type MCPTokenPolicyStore interface {
	UpdateMCPTokenPolicy(ctx context.Context, id string, allowedTools []string, expiresAt *time.Time, disabled bool) error
}

// ErrMCPTokenNotFound is returned when a token id/hash does not exist.
var ErrMCPTokenNotFound = errors.New("mcp token not found")

// MCPTokenStore is the persistence surface for MCP agent credentials.
type MCPTokenStore interface {
	// CreateMCPToken persists a token row (id, name, hash, created_at).
	CreateMCPToken(ctx context.Context, id, name, tokenHash string, createdAt time.Time) error
	// ListMCPTokens returns all tokens, newest first (never the hash).
	ListMCPTokens(ctx context.Context) ([]*MCPToken, error)
	// DeleteMCPToken removes a token by id.
	DeleteMCPToken(ctx context.Context, id string) error
	// TouchMCPToken records the last-used time for a hash (best-effort).
	TouchMCPToken(ctx context.Context, tokenHash string, at time.Time) error
	// CountMCPTokens returns the number of issued tokens.
	CountMCPTokens(ctx context.Context) (int, error)
	// ValidateMCPToken resolves a token hash to its row (the /mcp gate path).
	ValidateMCPToken(ctx context.Context, tokenHash string) (*MCPToken, error)
}

// NewMCPToken mints a fresh plaintext token and its SHA-256 hash. The token
// is URL-safe base64 of 24 random bytes prefixed with MCPTokenPrefix.
func NewMCPToken() (plaintext, hash string, err error) {
	raw := make([]byte, 24)
	if _, err = rand.Read(raw); err != nil {
		return "", "", err
	}
	plaintext = MCPTokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	return plaintext, HashMCPToken(plaintext), nil
}

// HashMCPToken returns the hex-encoded SHA-256 of a plaintext token.
func HashMCPToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// IsMCPTokenHash reports whether s looks like a stored token hash (64 hex
// chars) — used by the in-memory store to keep lookups simple.
func IsMCPTokenHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
