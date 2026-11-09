package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/xyuxu/xlens/internal/core/user"
)

// MCPTokenRepo persists console-issued MCP agent credentials in SQLite.
// Only the SHA-256 hash is stored — the plaintext never touches the database.
type MCPTokenRepo struct {
	db *sql.DB
}

func NewMCPTokenRepo(db *sql.DB) *MCPTokenRepo { return &MCPTokenRepo{db: db} }

func (r *MCPTokenRepo) CreateMCPToken(ctx context.Context, id, name, tokenHash string, createdAt time.Time) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO xlens_mcp_token (id, name, token_hash, created_at)
VALUES (?, ?, ?, ?)`,
		id, name, tokenHash, formatTime(createdAt))
	return err
}

const mcpTokenSelect = `SELECT id, name, created_at, last_used_at, allowed_tools, expires_at, disabled FROM xlens_mcp_token` //nolint:gosec // SQL column list, not a credential

func scanMCPToken(row *sql.Rows) (*user.MCPToken, error) {
	var t user.MCPToken
	var createdRaw []byte
	var lastUsed, expiresAt, allowedRaw sql.NullString
	if err := row.Scan(&t.ID, &t.Name, &createdRaw, &lastUsed, &allowedRaw, &expiresAt, &t.Disabled); err != nil {
		return nil, err
	}
	t.CreatedAt = parseTime(createdRaw)
	t.LastUsedAt = scanTimePtr(lastUsed)
	t.ExpiresAt = scanTimePtr(expiresAt)
	if allowedRaw.Valid {
		var tools []string
		if err := json.Unmarshal([]byte(allowedRaw.String), &tools); err == nil {
			t.AllowedTools = tools
		}
	}
	return &t, nil
}

func (r *MCPTokenRepo) ListMCPTokens(ctx context.Context) ([]*user.MCPToken, error) {
	rows, err := r.db.QueryContext(ctx, mcpTokenSelect+" ORDER BY created_at DESC, id DESC")
	if err != nil {
		return nil, err
	}
	return collect(rows, scanMCPToken)
}

func (r *MCPTokenRepo) DeleteMCPToken(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM xlens_mcp_token WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return user.ErrMCPTokenNotFound
	}
	return nil
}

// TouchMCPToken records the last-used time for a hash. Missing rows are not
// an error (the token may have been revoked between authenticate and touch).
func (r *MCPTokenRepo) TouchMCPToken(ctx context.Context, tokenHash string, at time.Time) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE xlens_mcp_token SET last_used_at = ? WHERE token_hash = ?`, formatTime(at), tokenHash)
	return err
}

func (r *MCPTokenRepo) CountMCPTokens(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM xlens_mcp_token`).Scan(&n)
	return n, err
}

// ValidateMCPToken resolves a plaintext token to its name/hash row. It is the
// gate's lookup path: hash once, then seek by the unique hash index.
func (r *MCPTokenRepo) ValidateMCPToken(ctx context.Context, tokenHash string) (*user.MCPToken, error) {
	rows, err := r.db.QueryContext(ctx, mcpTokenSelect+" WHERE token_hash = ?", tokenHash)
	if err != nil {
		return nil, err
	}
	tokens, err := collect(rows, scanMCPToken)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, user.ErrMCPTokenNotFound
	}
	return tokens[0], nil
}

func (r *MCPTokenRepo) UpdateMCPTokenPolicy(ctx context.Context, id string, allowedTools []string, expiresAt *time.Time, disabled bool) error {
	var allowed any
	if allowedTools != nil {
		raw, err := json.Marshal(allowedTools)
		if err != nil {
			return err
		}
		allowed = string(raw)
	}
	res, err := r.db.ExecContext(ctx, `UPDATE xlens_mcp_token SET allowed_tools = ?, expires_at = ?, disabled = ? WHERE id = ?`, allowed, nullableTime(expiresAt), disabled, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return user.ErrMCPTokenNotFound
	}
	return nil
}
