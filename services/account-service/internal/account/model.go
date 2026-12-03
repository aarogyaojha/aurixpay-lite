// Package account implements customer account balance lookup and cached dashboard reads.
package account

import (
	"errors"
	"time"
)

// ErrAccountNotFound indicates the authenticated user does not own an account record.
var ErrAccountNotFound = errors.New("account not found")

// RecentTransaction is a summary item shown in the customer dashboard feed.
type RecentTransaction struct {
	ID                       string    `json:"id"`
	Reference                string    `json:"reference"`
	BeneficiaryID            *string   `json:"beneficiaryId"`
	BeneficiaryName          string    `json:"beneficiaryName"`
	BeneficiaryAccountNumber string    `json:"beneficiaryAccountNumber"`
	Amount                   string    `json:"amount"`
	Note                     *string   `json:"note"`
	Status                   string    `json:"status"`
	CreatedAt                time.Time `json:"createdAt"`
}

// Dashboard holds the customer's account summary and latest 5 transactions.
type Dashboard struct {
	AccountNumber      string              `json:"accountNumber"`
	Currency           string              `json:"currency"`
	Balance            string              `json:"balance"`
	RecentTransactions []RecentTransaction `json:"recentTransactions"`
}
