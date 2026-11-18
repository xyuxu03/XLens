package auth

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/xyuxu/xlens/internal/core/user"
)

// Token types carried in the "typ" claim.
const (
	TokenTypeAccess  = "access"
	TokenTypeRefresh = "refresh"
)

// Claims is the XLens session token payload.
type Claims struct {
	UserID         string    `json:"uid"`
	Username       string    `json:"name"`
	Role           user.Role `json:"role"`
	SessionVersion int64     `json:"sv"`
	Type           string    `json:"typ"`
	jwt.RegisteredClaims
}

// TokenManager mints and verifies HMAC session tokens.
type TokenManager struct {
	secret     []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
	now        func() time.Time
}

// NewTokenManager builds a TokenManager. secret must be at least 32 bytes.
func NewTokenManager(secret []byte, accessTTL, refreshTTL time.Duration) (*TokenManager, error) {
	if len(secret) < 32 {
		return nil, fmt.Errorf("jwt secret must be at least 32 bytes, got %d", len(secret))
	}
	if accessTTL <= 0 {
		accessTTL = 2 * time.Hour
	}
	if refreshTTL <= 0 {
		refreshTTL = 7 * 24 * time.Hour
	}
	return &TokenManager{secret: secret, accessTTL: accessTTL, refreshTTL: refreshTTL, now: time.Now}, nil
}

// Mint issues an access/refresh token pair for a user.
func (t *TokenManager) Mint(u *user.User) (access, refresh string, err error) {
	now := t.now()
	access, err = t.sign(u, TokenTypeAccess, now.Add(t.accessTTL), now)
	if err != nil {
		return "", "", err
	}
	refresh, err = t.sign(u, TokenTypeRefresh, now.Add(t.refreshTTL), now)
	if err != nil {
		return "", "", err
	}
	return access, refresh, nil
}

func (t *TokenManager) sign(u *user.User, typ string, exp, nbf time.Time) (string, error) {
	claims := Claims{
		UserID:         u.ID,
		Username:       u.Username,
		Role:           u.Role,
		SessionVersion: u.SessionVersion,
		Type:           typ,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID,
			IssuedAt:  jwt.NewNumericDate(nbf),
			NotBefore: jwt.NewNumericDate(nbf),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.secret)
}

// Parse verifies a token of the expected type and returns its claims.
func (t *TokenManager) Parse(token, wantType string) (*Claims, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(token, &claims, func(tk *jwt.Token) (any, error) {
		if _, ok := tk.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", tk.Header["alg"])
		}
		return t.secret, nil
	}, jwt.WithTimeFunc(t.now), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	if claims.Type != wantType {
		return nil, fmt.Errorf("token type %q, want %q", claims.Type, wantType)
	}
	return &claims, nil
}
