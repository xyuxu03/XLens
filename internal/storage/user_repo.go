package storage

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/core/user"
)

// UserRepo persists accounts in PostgreSQL.
type UserRepo struct {
	db *pgxpool.Pool
}

func NewUserRepo(db *pgxpool.Pool) *UserRepo { return &UserRepo{db: db} }

func (r *UserRepo) CreateUser(ctx context.Context, u *user.User) error {
	_, err := r.db.Exec(ctx, `
INSERT INTO xlens_user (id, username, password_hash, role, disabled, created_at, last_login_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		u.ID, u.Username, u.PasswordHash, string(u.Role), u.Disabled, u.CreatedAt, u.LastLoginAt)
	if isUniqueViolation(err) {
		return user.ErrConflict
	}
	return err
}

const userSelect = `SELECT id, username, password_hash, role, disabled, created_at, last_login_at FROM xlens_user`

func scanUser(row pgx.CollectableRow) (*user.User, error) {
	var u user.User
	var role string
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &role, &u.Disabled, &u.CreatedAt, &u.LastLoginAt); err != nil {
		return nil, err
	}
	u.Role = user.Role(role)
	return &u, nil
}

func (r *UserRepo) GetUser(ctx context.Context, id string) (*user.User, error) {
	rows, err := r.db.Query(ctx, userSelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	u, err := pgx.CollectOneRow(rows, scanUser)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, user.ErrNotFound
		}
		return nil, err
	}
	return u, nil
}

func (r *UserRepo) GetUserByName(ctx context.Context, username string) (*user.User, error) {
	rows, err := r.db.Query(ctx, userSelect+" WHERE username = $1", username)
	if err != nil {
		return nil, err
	}
	u, err := pgx.CollectOneRow(rows, scanUser)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, user.ErrNotFound
		}
		return nil, err
	}
	return u, nil
}

func (r *UserRepo) ListUsers(ctx context.Context) ([]*user.User, error) {
	rows, err := r.db.Query(ctx, userSelect+" ORDER BY created_at")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanUser)
}

func (r *UserRepo) UpdateUserPassword(ctx context.Context, id, passwordHash string) error {
	tag, err := r.db.Exec(ctx, `UPDATE xlens_user SET password_hash = $2 WHERE id = $1`, id, passwordHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return user.ErrNotFound
	}
	return nil
}

func (r *UserRepo) UpdateUserRole(ctx context.Context, id string, role user.Role) error {
	tag, err := r.db.Exec(ctx, `UPDATE xlens_user SET role = $2 WHERE id = $1`, id, string(role))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return user.ErrNotFound
	}
	return nil
}

func (r *UserRepo) SetUserDisabled(ctx context.Context, id string, disabled bool) error {
	tag, err := r.db.Exec(ctx, `UPDATE xlens_user SET disabled = $2 WHERE id = $1`, id, disabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return user.ErrNotFound
	}
	return nil
}

func (r *UserRepo) TouchLogin(ctx context.Context, id string, at time.Time) error {
	_, err := r.db.Exec(ctx, `UPDATE xlens_user SET last_login_at = $2 WHERE id = $1`, id, at)
	return err
}

func (r *UserRepo) CountUsers(ctx context.Context) (int, error) {
	var n int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM xlens_user`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}
