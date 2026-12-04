// Package auth handles bcrypt password hashing and HS256 JWT issuance and validation.
package auth

import (
	"errors"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// BcryptCost balances brute-force resistance against acceptable login latency on
// CPU-constrained containers (cost 12 takes roughly 200ms per check).
const BcryptCost = 12

var (
	// ErrPasswordMismatch indicates that a candidate password did not match the stored hash.
	ErrPasswordMismatch = errors.New("password mismatch")

	dummyHashOnce sync.Once
	dummyHash     []byte
)

func getDummyHash() []byte {
	dummyHashOnce.Do(func() {
		// Generate at runtime rather than hardcoding a hash literal in source control.
		h, err := bcrypt.GenerateFromPassword([]byte("aurixpay-dummy-timing-guard"), BcryptCost)
		if err != nil {
			panic("auth: failed to generate dummy bcrypt hash: " + err.Error())
		}
		dummyHash = h
	})
	return dummyHash
}

// WarmDummyHash creates the dummy bcrypt hash before authentication traffic arrives.
func WarmDummyHash() {
	_ = getDummyHash()
}

// HashPassword derives a salted bcrypt hash using BcryptCost.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// VerifyPassword compares a stored bcrypt hash against a plaintext password.
func VerifyPassword(hash, password string) error {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	if err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return ErrPasswordMismatch
		}
		return err
	}
	return nil
}

// VerifyDummyPassword performs a full bcrypt comparison against a dummy hash when
// a login email does not exist, keeping response latency uniform to prevent user enumeration.
func VerifyDummyPassword(password string) {
	_ = bcrypt.CompareHashAndPassword(getDummyHash(), []byte(password))
}
