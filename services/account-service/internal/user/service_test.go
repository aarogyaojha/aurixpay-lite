package user

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth"
)

type fakeRepo struct {
	usersByEmail map[string]*User
	usersByID    map[string]*User
}

func (f *fakeRepo) FindByEmail(_ context.Context, email string) (*User, error) {
	u, ok := f.usersByEmail[email]
	if !ok {
		return nil, ErrNotFound
	}
	return u, nil
}

func (f *fakeRepo) FindByID(_ context.Context, id string) (*User, error) {
	u, ok := f.usersByID[id]
	if !ok {
		return nil, ErrNotFound
	}
	return u, nil
}

func TestService_Login(t *testing.T) {
	hash, err := auth.HashPassword("correct-password")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}

	alice := &User{
		ID:           "11111111-1111-1111-1111-111111111111",
		Email:        "alice@aurix.test",
		FullName:     "Alice Shrestha",
		PasswordHash: hash,
		Role:         "customer",
	}

	repo := &fakeRepo{
		usersByEmail: map[string]*User{alice.Email: alice},
		usersByID:    map[string]*User{alice.ID: alice},
	}

	tokens, err := auth.NewTokenManager("0123456789abcdef0123456789abcdef", time.Hour)
	if err != nil {
		t.Fatalf("NewTokenManager: %v", err)
	}

	svc := NewService(repo, tokens)

	t.Run("login success", func(t *testing.T) {
		res, err := svc.Login(context.Background(), "Alice@aurix.test", "correct-password")
		if err != nil {
			t.Fatalf("Login failed: %v", err)
		}
		if res.TokenType != "Bearer" {
			t.Fatalf("expected Bearer tokenType, got %q", res.TokenType)
		}
		if res.ExpiresIn != 3600 {
			t.Fatalf("expected expiresIn 3600, got %d", res.ExpiresIn)
		}
		if res.User.Email != alice.Email || res.User.ID != alice.ID || res.User.Role != "customer" {
			t.Fatalf("unexpected user payload: %+v", res.User)
		}
		claims, err := tokens.Parse(res.AccessToken)
		if err != nil {
			t.Fatalf("Parse issued token: %v", err)
		}
		if claims.Subject != alice.ID || claims.Role != alice.Role {
			t.Fatalf("unexpected token claims: %+v", claims)
		}
	})

	t.Run("wrong password and unknown email return identical error", func(t *testing.T) {
		_, errWrongPass := svc.Login(context.Background(), "alice@aurix.test", "wrong-password")
		_, errUnknownEmail := svc.Login(context.Background(), "nobody@aurix.test", "wrong-password")

		if !errors.Is(errWrongPass, ErrInvalidCredentials) {
			t.Fatalf("expected ErrInvalidCredentials for wrong password, got %v", errWrongPass)
		}
		if !errors.Is(errUnknownEmail, ErrInvalidCredentials) {
			t.Fatalf("expected ErrInvalidCredentials for unknown email, got %v", errUnknownEmail)
		}
		if errWrongPass.Error() != errUnknownEmail.Error() {
			t.Fatalf("expected identical error messages, got %q vs %q", errWrongPass.Error(), errUnknownEmail.Error())
		}
	})
}
