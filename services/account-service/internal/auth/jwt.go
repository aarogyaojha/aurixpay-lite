package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// DefaultIssuer identifies tokens minted by account-service.
const DefaultIssuer = "aurixpay-account-service"

var (
	// ErrInvalidToken indicates that a JWT was malformed, expired, tampered with,
	// signed with an unexpected algorithm, or missing required claims.
	ErrInvalidToken = errors.New("invalid token")
)

// Claims defines the JWT payload carried by AurixPay Lite access tokens.
type Claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

// TokenManager issues and verifies HS256 JWT access tokens.
type TokenManager struct {
	secret []byte
	ttl    time.Duration
	issuer string
	nowFn  func() time.Time
}

// NewTokenManager creates a TokenManager after enforcing minimum secret and TTL invariants.
func NewTokenManager(secret string, ttl time.Duration) (*TokenManager, error) {
	if len(secret) < 32 {
		return nil, errors.New("jwt secret must be at least 32 characters")
	}
	if ttl <= 0 {
		return nil, errors.New("jwt ttl must be positive")
	}
	return &TokenManager{
		secret: []byte(secret),
		ttl:    ttl,
		issuer: DefaultIssuer,
		nowFn:  time.Now,
	}, nil
}

// Issue signs a new HS256 JWT containing sub, role, iat, exp, and iss claims,
// returning the serialized token and its lifetime in seconds.
func (m *TokenManager) Issue(userID, role string) (string, int64, error) {
	if userID == "" || role == "" {
		return "", 0, errors.New("userID and role are required")
	}

	now := m.nowFn().UTC()
	exp := now.Add(m.ttl)

	claims := Claims{
		Role: role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			Issuer:    m.issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", 0, fmt.Errorf("sign jwt: %w", err)
	}

	return signed, int64(m.ttl.Seconds()), nil
}

// Parse validates tokenStr using HS256 exclusively and verifies all required claims.
func (m *TokenManager) Parse(tokenStr string) (*Claims, error) {
	if tokenStr == "" {
		return nil, ErrInvalidToken
	}

	claims := &Claims{}
	parsed, err := jwt.ParseWithClaims(
		tokenStr,
		claims,
		func(token *jwt.Token) (any, error) {
			// Explicitly pin HS256 inside the key callback to defeat algorithm confusion
			// attacks (for example alg=none or forcing RS256 public-key verification as HMAC).
			if token.Method == nil || token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, ErrInvalidToken
			}
			return m.secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(m.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithTimeFunc(m.nowFn),
	)
	if err != nil || !parsed.Valid {
		return nil, ErrInvalidToken
	}

	if claims.Subject == "" || claims.Role == "" || claims.Issuer != m.issuer || claims.IssuedAt == nil || claims.ExpiresAt == nil {
		return nil, ErrInvalidToken
	}

	return claims, nil
}
