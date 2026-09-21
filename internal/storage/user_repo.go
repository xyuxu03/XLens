package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/xyuxu/xlens/internal/core/user"
)

// UserRepo persists accounts in SQLite.
type UserRepo struct {
	db *sql.DB
}

func NewUserRepo(db *sql.DB) *UserRepo { return &UserRepo{db: db} }

func (r *UserRepo) CreateUser(ctx context.Context, u *user.User) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO xlens_user (id, username, password_hash, role, disabled, created_at, last_login_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.PasswordHash, string(u.Role), u.Disabled, formatTime(u.CreatedAt), nullableTime(u.LastLoginAt))
	if isUniqueViolation(err) {
		return user.ErrConflict
	}
	return err
}

const userSelect = `SELECT id, username, password_hash, role, disabled, created_at, last_login_at FROM xlens_user`

func scanUser(row *sql.Rows) (*user.User, error) {
	var u user.User
	var role string
	var createdRaw []byte
	var lastLogin sql.NullString
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &role, &u.Disabled, &createdRaw, &lastLogin); err != nil {
		return nil, err
	}
	u.Role = user.Role(role)
	u.CreatedAt = parseTime(createdRaw)
	u.LastLoginAt = scanTimePtr(lastLogin)
	return &u, nil
}

func (r *UserRepo) GetUser(ctx context.Context, id string) (*user.User, error) {
	rows, err := r.db.QueryContext(ctx, userSelect+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	users, err := collect(rows, scanUser)
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, user.ErrNotFound
	}
	return users[0], nil
}

func (r *UserRepo) GetUserByName(ctx context.Context, username string) (*user.User, error) {
	rows, err := r.db.QueryContext(ctx, userSelect+" WHERE username = ?", username)
	if err != nil {
		return nil, err
	}
	users, err := collect(rows, scanUser)
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, user.ErrNotFound
	}
	return users[0], nil
}

func (r *UserRepo) ListUsers(ctx context.Context) ([]*user.User, error) {
	rows, err := r.db.QueryContext(ctx, userSelect+" ORDER BY created_at")
	if err != nil {
		return nil, err
	}
	return collect(rows, scanUser)
}

func (r *UserRepo) UpdateUserPassword(ctx context.Context, id, passwordHash string) error {
	return r.updateUser(ctx, id, `UPDATE xlens_user SET password_hash = ? WHERE id = ?`, passwordHash, id)
}

func (r *UserRepo) UpdateUserRole(ctx context.Context, id string, role user.Role) error {
	return r.updateUser(ctx, id, `UPDATE xlens_user SET role = ? WHERE id = ?`, string(role), id)
}

func (r *UserRepo) SetUserDisabled(ctx context.Context, id string, disabled bool) error {
	return r.updateUser(ctx, id, `UPDATE xlens_user SET disabled = ? WHERE id = ?`, disabled, id)
}

func (r *UserRepo) TouchLogin(ctx context.Context, id string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE xlens_user SET last_login_at = ? WHERE id = ?`, formatTime(at), id)
	return err
}

func (r *UserRepo) CountUsers(ctx context.Context) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM xlens_user`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (r *UserRepo) updateUser(ctx context.Context, id, query string, args ...any) error {
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return user.ErrNotFound
	}
	return nil
}

// isUniqueViolation reports a SQLite unique-constraint error (SQLITE_CONSTRAINT_UNIQUE).
func isUniqueViolation(err error) bool {
	var sqliteErr interface{ Code() int }
	if errors.As(err, &sqliteErr) {
		return sqliteErr.Code() == 2067
	}
	return false
}
