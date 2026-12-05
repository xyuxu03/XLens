package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/xyuxu/xlens/internal/core/user"
)

// UserRepo persists accounts in PostgreSQL.
type UserRepo struct {
	db *sql.DB
}

func NewUserRepo(db *sql.DB) *UserRepo { return &UserRepo{db: db} }

func (r *UserRepo) CreateUser(ctx context.Context, u *user.User) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO xlens_user (id, username, password_hash, role, disabled, created_at, last_login_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		u.ID, u.Username, u.PasswordHash, string(u.Role), u.Disabled, formatTime(u.CreatedAt), nullableTime(u.LastLoginAt))
	if isUniqueViolation(err) {
		return user.ErrConflict
	}
	return err
}

// RegisterUser inserts the bootstrap account in one transaction guarded by a
// PostgreSQL advisory lock. The same transaction closes registration as soon as a
// system_admin exists, so concurrent first registrations cannot create a
// second (viewer) account.
func (r *UserRepo) RegisterUser(ctx context.Context, u *user.User) error {
	return withTx(ctx, r.db, func(conn *sql.Tx) error {
		// Serialize first-registration attempts across processes: the
		// advisory lock is scoped to this database and released at commit.
		if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('xlens-register-user')::bigint)`); err != nil {
			return err
		}
		var sysAdmins int
		if err := conn.QueryRowContext(ctx,
			`SELECT count(*) FROM xlens_user WHERE role = 'system_admin'`).Scan(&sysAdmins); err != nil {
			return err
		}
		if sysAdmins > 0 {
			return user.ErrRegistrationClosed
		}
		u.Role = user.RoleSystemAdmin
		_, err := conn.ExecContext(ctx, `
INSERT INTO xlens_user (id, username, password_hash, role, disabled, created_at, last_login_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			u.ID, u.Username, u.PasswordHash, string(u.Role), u.Disabled, formatTime(u.CreatedAt), nullableTime(u.LastLoginAt))
		if isUniqueViolation(err) {
			return user.ErrConflict
		}
		return err
	})
}

// HasSystemAdmin reports whether a system_admin account exists (first-boot
// setup detection).
func (r *UserRepo) HasSystemAdmin(ctx context.Context) (bool, error) {
	var one int
	err := r.db.QueryRowContext(ctx,
		`SELECT 1 FROM xlens_user WHERE role = 'system_admin' LIMIT 1`).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

const userSelect = `SELECT id, username, password_hash, role, disabled, session_version, created_at, last_login_at FROM xlens_user`

func scanUser(row *sql.Rows) (*user.User, error) {
	var u user.User
	var role string
	var createdRaw []byte
	var lastLogin sql.NullString
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &role, &u.Disabled, &u.SessionVersion, &createdRaw, &lastLogin); err != nil {
		return nil, err
	}
	u.Role = user.Role(role)
	u.CreatedAt = parseTime(createdRaw)
	u.LastLoginAt = scanTimePtr(lastLogin)
	return &u, nil
}

func (r *UserRepo) GetUser(ctx context.Context, id string) (*user.User, error) {
	rows, err := r.db.QueryContext(ctx, userSelect+" WHERE id = $1", id)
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
	rows, err := r.db.QueryContext(ctx, userSelect+" WHERE username = $1", username)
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
	return r.updateUser(ctx, id, `UPDATE xlens_user SET password_hash = $1, session_version = session_version + 1 WHERE id = $2`, passwordHash, id)
}

func (r *UserRepo) UpdateUserRole(ctx context.Context, id string, role user.Role) error {
	return r.updateUser(ctx, id, `UPDATE xlens_user SET role = $1, session_version = session_version + 1 WHERE id = $2`, string(role), id)
}

func (r *UserRepo) SetUserDisabled(ctx context.Context, id string, disabled bool) error {
	return r.updateUser(ctx, id, `UPDATE xlens_user SET disabled = $1, session_version = session_version + 1 WHERE id = $2`, disabled, id)
}

func (r *UserRepo) TouchLogin(ctx context.Context, id string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE xlens_user SET last_login_at = $1 WHERE id = $2`, formatTime(at), id)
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
