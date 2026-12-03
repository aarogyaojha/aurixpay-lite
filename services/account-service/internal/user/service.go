package user

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth"
)

// TokenIssuer abstracts JWT creation so user service tests do not couple to token internals.
type TokenIssuer interface {
	Issue(userID, role string) (string, int64, error)
}

// Service implements authentication and user profile use cases.
type Service struct {
	repo   Repository
	tokens TokenIssuer
}

// NewService constructs a user Service backed by repo and tokens.
func NewService(repo Repository, tokens TokenIssuer) *Service {
	return &Service{
		repo:   repo,
		tokens: tokens,
	}
}

// Login verifies email and password credentials and returns a signed Bearer JWT.
func (s *Service) Login(ctx context.Context, email, password string) (*LoginResult, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))

	u, err := s.repo.FindByEmail(ctx, normalizedEmail)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// Run a full bcrypt comparison against a dummy hash even when the email does
			// not exist so response timing does not leak which emails are registered.
			auth.VerifyDummyPassword(password)
			return nil, ErrInvalidCredentials
		}
		return nil, fmt.Errorf("find user by email: %w", err)
	}

	if err := auth.VerifyPassword(u.PasswordHash, password); err != nil {
		if errors.Is(err, auth.ErrPasswordMismatch) {
			return nil, ErrInvalidCredentials
		}
		return nil, fmt.Errorf("verify password: %w", err)
	}

	token, expiresIn, err := s.tokens.Issue(u.ID, u.Role)
	if err != nil {
		return nil, fmt.Errorf("issue access token: %w", err)
	}

	return &LoginResult{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   expiresIn,
		User:        u.ToPublic(),
	}, nil
}

// GetCurrentUser returns the public profile for the authenticated user ID.
func (s *Service) GetCurrentUser(ctx context.Context, userID string) (*PublicUser, error) {
	u, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("find user by id: %w", err)
	}

	pub := u.ToPublic()
	return &pub, nil
}
