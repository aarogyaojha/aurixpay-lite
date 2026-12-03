// Package transaction implements atomic fund transfers with outbox events and paginated history.
package transaction

import (
	"errors"
	"time"
)

const (
	// OutboxEventTransferCompleted is emitted into outbox_events when a transfer succeeds.
	OutboxEventTransferCompleted = "transfer.completed"

	// StatusCompleted marks a transfer settled immediately without manual review.
	StatusCompleted = "completed"
)

var (
	// ErrAccountNotFound indicates the caller does not own an account row.
	ErrAccountNotFound = errors.New("account not found")

	// ErrBeneficiaryNotFound indicates the beneficiary does not exist or belongs to another user.
	ErrBeneficiaryNotFound = errors.New("beneficiary not found")

	// ErrInsufficientFunds indicates the sender's balance is lower than the transfer amount.
	ErrInsufficientFunds = errors.New("insufficient funds")

	// ErrDuplicateReference indicates a generated transaction reference collided with an existing row.
	ErrDuplicateReference = errors.New("duplicate transaction reference")
)

// Transaction represents an outgoing transfer returned by the API.
type Transaction struct {
	ID                       string    `json:"id"`
	Reference                string    `json:"reference"`
	FromAccountID            string    `json:"fromAccountId"`
	BeneficiaryID            *string   `json:"beneficiaryId"`
	BeneficiaryName          string    `json:"beneficiaryName"`
	BeneficiaryAccountNumber string    `json:"beneficiaryAccountNumber"`
	Amount                   string    `json:"amount"`
	Note                     *string   `json:"note"`
	Status                   string    `json:"status"`
	CreatedAt                time.Time `json:"createdAt"`
}

// AccountSnapshot holds locked sender account state read inside a transfer transaction.
type AccountSnapshot struct {
	ID           string
	BalancePaisa int64
	Currency     string
}

// BeneficiarySnapshot holds recipient details copied onto the transaction ledger row.
type BeneficiarySnapshot struct {
	ID            string
	Name          string
	AccountNumber string
}

// InsertTransactionParams contains fields persisted to transactions on transfer execution.
type InsertTransactionParams struct {
	Reference                string
	FromAccountID            string
	BeneficiaryID            string
	BeneficiaryName          string
	BeneficiaryAccountNumber string
	AmountPaisa              int64
	Note                     *string
	Status                   string
}

// TransferCompletedPayload is the versioned JSON payload written to outbox_events.
type TransferCompletedPayload struct {
	Version                  int    `json:"version"`
	TransactionID            string `json:"transactionId"`
	Reference                string `json:"reference"`
	UserID                   string `json:"userId"`
	FromAccountID            string `json:"fromAccountId"`
	BeneficiaryName          string `json:"beneficiaryName"`
	BeneficiaryAccountNumber string `json:"beneficiaryAccountNumber"`
	Amount                   string `json:"amount"`
	Currency                 string `json:"currency"`
	Status                   string `json:"status"`
	CreatedAt                string `json:"createdAt"`
}

// HistoryPage holds a paginated slice of customer transactions.
type HistoryPage struct {
	Items    []Transaction `json:"items"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
	Total    int           `json:"total"`
}
