// Package staff implements staff transaction review listing and status updates.
package staff

import (
	"errors"
	"time"
)

const (
	// StatusCompleted marks a settled transaction.
	StatusCompleted = "completed"

	// StatusFlagged marks a transaction flagged for review by staff.
	StatusFlagged = "flagged"

	// StatusApproved marks a transaction approved by staff.
	StatusApproved = "approved"
)

var (
	// ErrTransactionNotFound indicates the requested transaction id does not exist.
	ErrTransactionNotFound = errors.New("transaction not found")

	// ErrStatusConflict indicates the transaction already has the requested status.
	ErrStatusConflict = errors.New("transaction already has the requested status")
)

// StaffTransaction represents a transaction row enriched with customer details for staff review.
type StaffTransaction struct {
	ID                       string     `json:"id"`
	Reference                string     `json:"reference"`
	CustomerName             string     `json:"customerName"`
	CustomerEmail            string     `json:"customerEmail"`
	BeneficiaryName          string     `json:"beneficiaryName"`
	BeneficiaryAccountNumber string     `json:"beneficiaryAccountNumber"`
	Amount                   string     `json:"amount"`
	Status                   string     `json:"status"`
	ReviewedAt               *time.Time `json:"reviewedAt"`
	CreatedAt                time.Time  `json:"createdAt"`
}

// ListFilter holds validated filter and pagination parameters for staff transaction listing.
type ListFilter struct {
	Status         string
	From           *time.Time
	To             *time.Time
	MinAmountPaisa *int64
	MaxAmountPaisa *int64
	Page           int
	PageSize       int
}

// StaffHistoryPage holds a paginated slice of staff-visible transactions.
type StaffHistoryPage struct {
	Items    []StaffTransaction `json:"items"`
	Page     int                `json:"page"`
	PageSize int                `json:"pageSize"`
	Total    int                `json:"total"`
}
