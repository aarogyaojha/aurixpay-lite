package auth

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const testJWTSecret = "0123456789abcdef0123456789abcdef"

func TestWarmDummyHashIsIdempotentAndUsesConfiguredCost(t *testing.T) {
	WarmDummyHash()
	first := append([]byte(nil), getDummyHash()...)
	WarmDummyHash()
	WarmDummyHash()
	second := getDummyHash()

	if !bytes.Equal(first, second) {
		t.Fatal("dummy hash changed after repeated warmup")
	}
	cost, err := bcrypt.Cost(second)
	if err != nil {
		t.Fatalf("read dummy hash cost: %v", err)
	}
	if cost != BcryptCost {
		t.Fatalf("dummy hash cost = %d, want %d", cost, BcryptCost)
	}
}

func TestPasswordHashAndVerify(t *testing.T) {
	password := "super-secret-pass"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if hash == password {
		t.Fatalf("hash must not equal plaintext password")
	}

	if err := VerifyPassword(hash, password); err != nil {
		t.Fatalf("VerifyPassword failed for valid password: %v", err)
	}

	if err := VerifyPassword(hash, "wrong-password"); !errors.Is(err, ErrPasswordMismatch) {
		t.Fatalf("expected ErrPasswordMismatch, got %v", err)
	}

	// Ensure dummy timing guard executes cleanly without error.
	VerifyDummyPassword("wrong-password")
}

func TestTokenManager_IssueAndParse(t *testing.T) {
	mgr, err := NewTokenManager(testJWTSecret, 30*time.Minute)
	if err != nil {
		t.Fatalf("NewTokenManager failed: %v", err)
	}

	tok, expiresIn, err := mgr.Issue("user-123", "customer")
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if expiresIn != 1800 {
		t.Fatalf("expected expiresIn 1800, got %d", expiresIn)
	}

	claims, err := mgr.Parse(tok)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if claims.Subject != "user-123" {
		t.Fatalf("expected sub user-123, got %q", claims.Subject)
	}
	if claims.Role != "customer" {
		t.Fatalf("expected role customer, got %q", claims.Role)
	}
	if claims.Issuer != DefaultIssuer {
		t.Fatalf("expected iss %q, got %q", DefaultIssuer, claims.Issuer)
	}
	if claims.IssuedAt == nil || claims.ExpiresAt == nil {
		t.Fatalf("expected iat and exp claims to be populated")
	}
}

func TestTokenManager_RejectsInvalidTokens(t *testing.T) {
	baseTime := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	mgr, err := NewTokenManager(testJWTSecret, 15*time.Minute)
	if err != nil {
		t.Fatalf("NewTokenManager failed: %v", err)
	}
	mgr.nowFn = func() time.Time { return baseTime }

	validToken, _, err := mgr.Issue("user-123", "customer")
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}

	expiredToken := func() string {
		claims := Claims{
			Role: "customer",
			RegisteredClaims: jwt.RegisteredClaims{
				Subject:   "user-123",
				Issuer:    DefaultIssuer,
				IssuedAt:  jwt.NewNumericDate(baseTime.Add(-2 * time.Hour)),
				ExpiresAt: jwt.NewNumericDate(baseTime.Add(-1 * time.Hour)),
			},
		}
		tok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testJWTSecret))
		return tok
	}()

	hs384Token := func() string {
		claims := Claims{
			Role: "customer",
			RegisteredClaims: jwt.RegisteredClaims{
				Subject:   "user-123",
				Issuer:    DefaultIssuer,
				IssuedAt:  jwt.NewNumericDate(baseTime),
				ExpiresAt: jwt.NewNumericDate(baseTime.Add(time.Hour)),
			},
		}
		tok, _ := jwt.NewWithClaims(jwt.SigningMethodHS384, claims).SignedString([]byte(testJWTSecret))
		return tok
	}()

	noneToken := func() string {
		claims := Claims{
			Role: "customer",
			RegisteredClaims: jwt.RegisteredClaims{
				Subject:   "user-123",
				Issuer:    DefaultIssuer,
				IssuedAt:  jwt.NewNumericDate(baseTime),
				ExpiresAt: jwt.NewNumericDate(baseTime.Add(time.Hour)),
			},
		}
		tok, _ := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
		return tok
	}()

	rs256Token := func() string {
		priv, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatalf("generate rsa key: %v", err)
		}
		claims := Claims{
			Role: "customer",
			RegisteredClaims: jwt.RegisteredClaims{
				Subject:   "user-123",
				Issuer:    DefaultIssuer,
				IssuedAt:  jwt.NewNumericDate(baseTime),
				ExpiresAt: jwt.NewNumericDate(baseTime.Add(time.Hour)),
			},
		}
		tok, _ := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(priv)
		return tok
	}()

	signCustom := func(c Claims) string {
		tok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(testJWTSecret))
		return tok
	}

	tests := []struct {
		name  string
		token string
	}{
		{name: "empty token", token: ""},
		{name: "expired token", token: expiredToken},
		{name: "tampered token", token: validToken + "tamper"},
		{name: "wrong signing method HS384", token: hs384Token},
		{name: "wrong signing method none", token: noneToken},
		{name: "wrong signing method RS256", token: rs256Token},
		{
			name: "missing sub claim",
			token: signCustom(Claims{
				Role: "customer",
				RegisteredClaims: jwt.RegisteredClaims{
					Issuer:    DefaultIssuer,
					IssuedAt:  jwt.NewNumericDate(baseTime),
					ExpiresAt: jwt.NewNumericDate(baseTime.Add(time.Hour)),
				},
			}),
		},
		{
			name: "missing role claim",
			token: signCustom(Claims{
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:   "user-123",
					Issuer:    DefaultIssuer,
					IssuedAt:  jwt.NewNumericDate(baseTime),
					ExpiresAt: jwt.NewNumericDate(baseTime.Add(time.Hour)),
				},
			}),
		},
		{
			name: "missing exp claim",
			token: signCustom(Claims{
				Role: "customer",
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:  "user-123",
					Issuer:   DefaultIssuer,
					IssuedAt: jwt.NewNumericDate(baseTime),
				},
			}),
		},
		{
			name: "missing iat claim",
			token: signCustom(Claims{
				Role: "customer",
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:   "user-123",
					Issuer:    DefaultIssuer,
					ExpiresAt: jwt.NewNumericDate(baseTime.Add(time.Hour)),
				},
			}),
		},
		{
			name: "wrong issuer claim",
			token: signCustom(Claims{
				Role: "customer",
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:   "user-123",
					Issuer:    "other-service",
					IssuedAt:  jwt.NewNumericDate(baseTime),
					ExpiresAt: jwt.NewNumericDate(baseTime.Add(time.Hour)),
				},
			}),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mgr.Parse(tc.token); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("expected ErrInvalidToken, got %v", err)
			}
		})
	}
}
