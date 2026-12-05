package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/user"
)

// Errors surfaced to the REST layer.
var (
	// ErrInvalidCredentials is returned on unknown user or wrong password.
	ErrInvalidCredentials = errors.New("invalid username or password")
	// ErrUserDisabled is returned when the account is disabled.
	ErrUserDisabled = errors.New("account is disabled")
	// ErrNoUsers is returned when the account table is empty.
	ErrNoUsers = errors.New("no accounts configured: open the web console to register the first account (it becomes system_admin)")
	// ErrProtected is returned when trying to disable or demote a
	// system_admin account (hard protection, ADR 0007 §6).
	ErrProtected = errors.New("system_admin account cannot be disabled or demoted")
	// ErrRegistrationClosed is returned when self-registration is disabled:
	// open registration exists only for the first-boot system_admin
	// bootstrap — afterwards accounts are created by the system_admin.
	ErrRegistrationClosed = user.ErrRegistrationClosed
)

// Service is the account system: login, session refresh and user management.
type Service struct {
	users  user.Store
	tokens *TokenManager
	log    *slog.Logger
	now    func() time.Time
}

// NewService builds the auth Service.
func NewService(users user.Store, tm *TokenManager, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{users: users, tokens: tm, log: log, now: time.Now}
}

// Session is the login result (frontend Api.Auth.LoginToken shape).
type Session struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refreshToken"`
}

// Register creates a self-registered account and mints a session. Open
// registration is the first-boot bootstrap ONLY: the first account atomically
// becomes system_admin; once one exists, registration is closed and further
// accounts are created by the system_admin (ADR 0007 §6 + product polish).
func (s *Service) Register(ctx context.Context, username, password string) (*Session, error) {
	if s.tokens == nil {
		return nil, errors.New("auth tokens not configured")
	}
	if ok, err := s.users.HasSystemAdmin(ctx); err != nil {
		return nil, err
	} else if ok {
		return nil, ErrRegistrationClosed
	}
	username = strings.TrimSpace(strings.ToLower(username))
	if username == "" {
		return nil, errBad("username is required")
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := &user.User{
		ID:           "usr_" + uuid.NewString(),
		Username:     username,
		PasswordHash: hash,
		CreatedAt:    s.now(),
	}
	if err := s.users.RegisterUser(ctx, u); err != nil {
		return nil, err
	}
	access, refresh, err := s.tokens.Mint(u)
	if err != nil {
		return nil, err
	}
	if err := s.users.TouchLogin(ctx, u.ID, s.now()); err != nil {
		s.log.Warn("touch login failed", "user", u.Username, "err", err)
	}
	return &Session{Token: access, RefreshToken: refresh}, nil
}

// Initialized reports whether a system_admin account exists (first-boot
// setup wizard detection).
func (s *Service) Initialized(ctx context.Context) (bool, error) {
	return s.users.HasSystemAdmin(ctx)
}

// BasicAuthPassword verifies an operator username/password without minting a
// session. The HTTP Basic gate uses the same account table and password hashes
// as the console login, so credentials are managed in exactly one place.
func (s *Service) BasicAuthPassword(ctx context.Context, username, password string) (bool, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" || password == "" {
		return false, nil
	}
	u, err := s.users.GetUserByName(ctx, username)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if u.Disabled || !VerifyPassword(u.PasswordHash, password) {
		return false, nil
	}
	return true, nil
}

// CountUsers reports whether the bootstrap console account exists. The HTTP
// Basic gate must stay open while the table is empty, otherwise the first
// registration can never be reached.
func (s *Service) CountUsers(ctx context.Context) (int, error) {
	return s.users.CountUsers(ctx)
}

// Login verifies credentials and mints a session. It also touches the
// user's last-login timestamp.
func (s *Service) Login(ctx context.Context, username, password string) (*Session, error) {
	if s.tokens == nil {
		return nil, errors.New("auth tokens not configured")
	}
	username = strings.TrimSpace(strings.ToLower(username))
	if username == "" || password == "" {
		return nil, ErrInvalidCredentials
	}
	n, err := s.users.CountUsers(ctx)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNoUsers
	}
	u, err := s.users.GetUserByName(ctx, username)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if !VerifyPassword(u.PasswordHash, password) {
		return nil, ErrInvalidCredentials
	}
	if u.Disabled {
		return nil, ErrUserDisabled
	}
	access, refresh, err := s.tokens.Mint(u)
	if err != nil {
		return nil, err
	}
	if err := s.users.TouchLogin(ctx, u.ID, s.now()); err != nil {
		s.log.Warn("touch login failed", "user", u.Username, "err", err)
	}
	return &Session{Token: access, RefreshToken: refresh}, nil
}

// Refresh exchanges a refresh token for a new session pair. Disabled users
// cannot refresh.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (*Session, error) {
	if s.tokens == nil {
		return nil, errors.New("auth tokens not configured")
	}
	claims, err := s.tokens.Parse(refreshToken, TokenTypeRefresh)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	u, err := s.sessionUser(ctx, claims)
	if err != nil {
		return nil, err
	}
	access, refresh, err := s.tokens.Mint(u)
	if err != nil {
		return nil, err
	}
	return &Session{Token: access, RefreshToken: refresh}, nil
}

// Principal is the authenticated identity attached to requests.
type Principal struct {
	Kind     user.Role // system_admin / admin / viewer
	IsAgent  bool      // true for agent credentials (console-issued MCP tokens)
	UserID   string
	Username string
	// Agent-token authorization metadata (nil AllowedTools = all tools).
	MCPTokenID   string
	AllowedTools []string
}

// Admin reports whether the principal may write (admin or system_admin).
func (p Principal) Admin() bool { return p.Kind == user.RoleAdmin || p.Kind == user.RoleSystemAdmin }

// CanManageUsers reports whether the principal owns user management
// (system_admin only; ADR 0007 §6).
func (p Principal) CanManageUsers() bool { return p.Kind == user.RoleSystemAdmin }

// VerifyAccess validates an access token and its current account state. It is
// kept for embedders without a request context; HTTP callers should use
// VerifyAccessContext so cancellation and deadlines reach the account lookup.
func (s *Service) VerifyAccess(token string) (*Principal, error) {
	return s.VerifyAccessContext(context.Background(), token)
}

// VerifyAccessContext rejects stale roles/session versions and disabled or
// deleted accounts immediately, rather than trusting claims until expiry.
func (s *Service) VerifyAccessContext(ctx context.Context, token string) (*Principal, error) {
	if s.tokens == nil {
		return nil, errors.New("auth tokens not configured")
	}
	claims, err := s.tokens.Parse(token, TokenTypeAccess)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	u, err := s.sessionUser(ctx, claims)
	if err != nil {
		return nil, err
	}
	return &Principal{Kind: u.Role, UserID: u.ID, Username: u.Username}, nil
}

func (s *Service) sessionUser(ctx context.Context, claims *Claims) (*user.User, error) {
	u, err := s.users.GetUser(ctx, claims.UserID)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	if u.Disabled {
		return nil, ErrUserDisabled
	}
	if u.SessionVersion != claims.SessionVersion || u.Role != claims.Role {
		return nil, ErrInvalidCredentials
	}
	return u, nil
}

// UserInfo is the frontend Api.Auth.UserInfo shape. Roles carry the real
// backend role names (system_admin / admin / viewer); the frontend maps
// system_admin to the static-route super role and derives capabilities.
type UserInfo struct {
	UserID   string   `json:"userId"`
	UserName string   `json:"userName"`
	Roles    []string `json:"roles"`
	Buttons  []string `json:"buttons"`
}

// UserInfoFor returns the frontend user info for a principal.
//
// Roles carry the real backend role names (system_admin / admin / viewer).
// The frontend's isStaticSuper maps system_admin to the static-route super
// role (VITE_STATIC_SUPER_ROLE), and useCapabilities derives canWrite /
// canManageSystem from the real names. Returning R_SUPER for every non-viewer
// role used to make a plain admin see system-management menus and buttons
// (the UI rendered them; the backend still rejected the calls with 403).
func (s *Service) UserInfoFor(p *Principal) UserInfo {
	name := p.Username
	if name == "" {
		name = "agent"
	}
	roles := []string{string(p.Kind)}
	return UserInfo{UserID: p.UserID, UserName: name, Roles: roles, Buttons: []string{}}
}

// ---------------------------------------------------------------------------
// User management (admin)
// ---------------------------------------------------------------------------

// CreateUser adds an account.
func (s *Service) CreateUser(ctx context.Context, username, password string, role user.Role) (*user.User, error) {
	username = strings.TrimSpace(strings.ToLower(username))
	if username == "" {
		return nil, errBad("username is required")
	}
	if !role.Valid() {
		return nil, errBad("role must be system_admin, admin or viewer")
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := &user.User{
		ID:           "usr_" + uuid.NewString(),
		Username:     username,
		PasswordHash: hash,
		Role:         role,
		CreatedAt:    s.now(),
	}
	if err := s.users.CreateUser(ctx, u); err != nil {
		return nil, err
	}
	return u, nil
}

// SetPassword replaces a password.
func (s *Service) SetPassword(ctx context.Context, id, password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	return s.users.UpdateUserPassword(ctx, id, hash)
}

// SetRole changes the role. system_admin accounts cannot be demoted (hard
// protection, ADR 0007 §6); promoting to system_admin is allowed.
func (s *Service) SetRole(ctx context.Context, id string, role user.Role) error {
	if !role.Valid() {
		return errBad("role must be system_admin, admin or viewer")
	}
	target, err := s.users.GetUser(ctx, id)
	if err != nil {
		return err
	}
	if target.Role == user.RoleSystemAdmin && role != user.RoleSystemAdmin {
		return ErrProtected
	}
	return s.users.UpdateUserRole(ctx, id, role)
}

// SetDisabled enables/disables an account. system_admin accounts cannot be
// disabled (hard protection, ADR 0007 §6).
func (s *Service) SetDisabled(ctx context.Context, id string, disabled bool) error {
	if disabled {
		target, err := s.users.GetUser(ctx, id)
		if err != nil {
			return err
		}
		if target.Role == user.RoleSystemAdmin {
			return ErrProtected
		}
	}
	return s.users.SetUserDisabled(ctx, id, disabled)
}

// List returns all accounts.
func (s *Service) List(ctx context.Context) ([]*user.User, error) {
	return s.users.ListUsers(ctx)
}

// Get returns one account.
func (s *Service) Get(ctx context.Context, id string) (*user.User, error) {
	return s.users.GetUser(ctx, id)
}

// GetByName returns one account by username.
func (s *Service) GetByName(ctx context.Context, username string) (*user.User, error) {
	return s.users.GetUserByName(ctx, username)
}

// Count returns the number of accounts.
func (s *Service) Count(ctx context.Context) (int, error) { return s.users.CountUsers(ctx) }

// LoadSecret returns the JWT signing secret. When configured it is used
// directly; otherwise a random 32-byte secret is generated once and
// persisted to <dataDir>/auth-secret so sessions survive restarts.
func LoadSecret(configured, dataDir string) ([]byte, error) {
	if configured != "" {
		if len(configured) < 32 {
			return nil, fmt.Errorf("auth.jwt_secret must be at least 32 characters")
		}
		return []byte(configured), nil
	}
	path := filepath.Join(dataDir, "auth-secret")
	if b, err := os.ReadFile(path); err == nil && len(b) >= 32 { //nolint:gosec // path derived from configured data_dir
		return b, nil
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("generate auth secret: %w", err)
	}
	sec := []byte(base64.RawStdEncoding.EncodeToString(raw))
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	if err := os.WriteFile(path, sec, 0o600); err != nil {
		return nil, fmt.Errorf("persist auth secret: %w", err)
	}
	return sec, nil
}

func validatePassword(pw string) error {
	if len(pw) < 8 {
		return errBad("password must be at least 8 characters")
	}
	if len(pw) > 128 {
		return errBad("password too long")
	}
	return nil
}

// BadRequestError marks management-level validation failures (HTTP 400/422).
type BadRequestError struct{ Msg string }

func (e *BadRequestError) Error() string { return e.Msg }

func errBad(msg string) error { return &BadRequestError{Msg: msg} }

// IsBadRequest reports whether err is a management validation error.
func IsBadRequest(err error) bool {
	var e *BadRequestError
	return errors.As(err, &e)
}
