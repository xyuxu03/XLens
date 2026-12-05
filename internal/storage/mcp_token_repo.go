package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/core/user"
)

// MCPTokenRepo persists console-issued MCP agent credentials in PostgreSQL.
// Only the SHA-256 hash is stored — the plaintext never touches the database.
type MCPTokenRepo struct {
	db *sql.DB
}

func NewMCPTokenRepo(db *sql.DB) *MCPTokenRepo { return &MCPTokenRepo{db: db} }

func (r *MCPTokenRepo) CreateMCPToken(ctx context.Context, id, name, tokenHash string, createdAt time.Time) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO xlens_mcp_token (id, name, token_hash, created_at)
VALUES ($1, $2, $3, $4)`,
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
	res, err := r.db.ExecContext(ctx, `DELETE FROM xlens_mcp_token WHERE id = $1`, id)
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
		`UPDATE xlens_mcp_token SET last_used_at = $1 WHERE token_hash = $2`, formatTime(at), tokenHash)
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
	rows, err := r.db.QueryContext(ctx, mcpTokenSelect+" WHERE token_hash = $1", tokenHash)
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
	res, err := r.db.ExecContext(ctx, `UPDATE xlens_mcp_token SET allowed_tools = $1, expires_at = $2, disabled = $3 WHERE id = $4`, allowed, nullableTime(expiresAt), disabled, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return user.ErrMCPTokenNotFound
	}
	return nil
}

// PatchMCPTokenPolicy applies a partial update: only non-nil fields are
// written. This is the storage-side counterpart to MCPTokenService.PatchPolicy
// — a PATCH that only sets allowed_tools no longer wipes the token's expiry
// or re-enables it. A nil allowedTools pointer preserves the stored list; a
// non-nil pointer (including &[]string{}) replaces it.
func (r *MCPTokenRepo) PatchMCPTokenPolicy(ctx context.Context, id string, allowedTools *[]string, expiresAt *time.Time, disabled *bool) error {
	set := make([]string, 0, 3)
	args := make([]any, 0, 4)
	if allowedTools != nil {
		raw, err := json.Marshal(*allowedTools)
		if err != nil {
			return err
		}
		args = append(args, string(raw))
		set = append(set, "allowed_tools = $"+itoa(len(args)))
	}
	if expiresAt != nil {
		args = append(args, expiresAt)
		set = append(set, "expires_at = $"+itoa(len(args)))
	}
	if disabled != nil {
		args = append(args, *disabled)
		set = append(set, "disabled = $"+itoa(len(args)))
	}
	if len(set) == 0 {
		// Nothing to update; verify the token exists so the caller gets
		// the right error rather than a silent 200.
		var dummy string
		err := r.db.QueryRowContext(ctx, `SELECT id FROM xlens_mcp_token WHERE id = $1`, id).Scan(&dummy)
		if err != nil {
			return user.ErrMCPTokenNotFound
		}
		return nil
	}
	args = append(args, id)
	q := `UPDATE xlens_mcp_token SET ` + strings.Join(set, ", ") + ` WHERE id = $` + itoa(len(args))
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return user.ErrMCPTokenNotFound
	}
	return nil
}
