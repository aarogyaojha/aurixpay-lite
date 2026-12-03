// Package user implements user lookup, credential verification, and authentication HTTP handlers.
package user

import (
	"errors"
	"time"
)

var (
	// ErrNotFound indicates no user record matched the requested identifier.
	ErrNotFound = errors.New("user not found")

	// ErrInvalidCredentials is returned for both unknown emails and wrong passwords
	// so callers cannot distinguish between the two failure modes.
	ErrInvalidCredentials = errors.New("invalid email or password")
)

// User represents a row in the users table.
type User struct {
	ID           string
	Email        string
	FullName     string
	PasswordHash string
	Role         string
	CreatedAt    time.Time
}

// PublicUser is the safe user representation returned in HTTP responses without PasswordHash.
type PublicUser struct {
	ID       string `json:"id"`
	FullName string `json:"fullName"`
	Email    string `json:"email"`
	Role     string `json:"role"`
}

// LoginResult is the payload returned after a successful login.
type LoginResult struct {
	AccessToken string     `json:"accessToken"`
	TokenType   string     `json:"tokenType"`
	ExpiresIn   int64      `json:"expiresIn"`
	User        PublicUser `json:"user"`
}

// ToPublic maps a domain User to its public API projection.
func (u *User) ToPublic() PublicUser {
	return PublicUser{
		ID:       u.ID,
		FullName: u.FullName,
		Email:    u.Email,
		Role:     u.Role,
	}
}
