// Package beneficiary implements saved recipient CRUD scoped to the authenticated customer.
package beneficiary

import (
	"errors"
	"time"
)

var (
	// ErrNotFound indicates the beneficiary does not exist or is not owned by the caller.
	ErrNotFound = errors.New("beneficiary not found")

	// ErrDuplicate indicates the user already saved a beneficiary with the same account number.
	ErrDuplicate = errors.New("beneficiary account number already exists")
)

// Beneficiary represents a saved transfer recipient owned by a customer.
type Beneficiary struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	AccountNumber string    `json:"accountNumber"`
	BankName      string    `json:"bankName"`
	CreatedAt     time.Time `json:"createdAt"`
}

// CreateInput holds normalized fields for creating a new beneficiary.
type CreateInput struct {
	Name          string
	AccountNumber string
	BankName      string
}
