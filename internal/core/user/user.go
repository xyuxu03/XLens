// Package user defines the XLens account model: users, roles and the
// persistence contract consumed by the auth service (REST login/registration)
// and the CLI user manager. The storage layer provides SQLite and in-memory
// implementations.
package user

import (
	"context"
	"errors"
	"time"
)

// Role is the account role. system_admin owns user management and cannot be
// disabled or demoted; admin has full scan control; viewer is read-only
// (enforced at the REST middleware level).
type Role string

const (
	RoleSystemAdmin Role = "system_admin"
	RoleAdmin       Role = "admin"
	RoleViewer      Role = "viewer"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool {
	return r == RoleSystemAdmin || r == RoleAdmin || r == RoleViewer
}

// User is a console account. PasswordHash is an argon2id PHC string; the
// plaintext never leaves the auth service.
type User struct {
	ID             string     `json:"id"`
	Username       string     `json:"username"`
	PasswordHash   string     `json:"-"`
	Role           Role       `json:"role"`
	Disabled       bool       `json:"disabled"`
	SessionVersion int64      `json:"-"`
	CreatedAt      time.Time  `json:"created_at"`
	LastLoginAt    *time.Time `json:"last_login_at,omitempty"`
}

// Errors.
var (
	// ErrNotFound is returned when the requested user does not exist.
	ErrNotFound = errors.New("user not found")
	// ErrConflict is returned when the username is already taken.
	ErrConflict = errors.New("username already exists")
	// ErrRegistrationClosed rejects every self-registration after bootstrap.
	// The store enforces it in the same transaction as the first insert.
	ErrRegistrationClosed = errors.New("registration is closed: accounts are created by the system_admin")
)

// Store is the persistence surface for accounts.
type Store interface {
	CreateUser(ctx context.Context, u *User) error
	GetUser(ctx context.Context, id string) (*User, error)
	GetUserByName(ctx context.Context, username string) (*User, error)
	ListUsers(ctx context.Context) ([]*User, error)
	UpdateUserPassword(ctx context.Context, id, passwordHash string) error
	UpdateUserRole(ctx context.Context, id string, role Role) error
	SetUserDisabled(ctx context.Context, id string, disabled bool) error
	TouchLogin(ctx context.Context, id string, at time.Time) error
	CountUsers(ctx context.Context) (int, error)
	// RegisterUser inserts the first self-registered account and assigns its
	// system_admin role atomically in one transaction. Once a system_admin
	// exists it returns ErrRegistrationClosed without inserting an account.
	// The caller-provided Role is ignored and overwritten on success.
	RegisterUser(ctx context.Context, u *User) error
	// HasSystemAdmin reports whether a system_admin account exists (used for
	// first-boot setup detection).
	HasSystemAdmin(ctx context.Context) (bool, error)
}
