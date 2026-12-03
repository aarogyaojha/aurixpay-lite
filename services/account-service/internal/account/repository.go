package account

import (
	"context"
	"errors"
	"fmt"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository defines persistence queries for customer accounts and dashboard summaries.
type Repository interface {
	GetDashboard(ctx context.Context, userID string) (*Dashboard, error)
}

// PgxRepository implements Repository using a PostgreSQL pgxpool.
type PgxRepository struct {
	pool *pgxpool.Pool
}

// NewPgxRepository constructs a PostgreSQL-backed account repository.
func NewPgxRepository(pool *pgxpool.Pool) *PgxRepository {
	return &PgxRepository{pool: pool}
}

// GetDashboard fetches the caller's account details and up to 5 recent transactions
// ordered newest-first (created_at DESC, id DESC).
func (r *PgxRepository) GetDashboard(ctx context.Context, userID string) (*Dashboard, error) {
	const accountQuery = `
		SELECT id::text, account_number, currency, balance::text
		FROM accounts
		WHERE user_id = $1::uuid
	`

	var accountID, acctNumber, currency, rawBalance string
	err := r.pool.QueryRow(ctx, accountQuery, userID).Scan(&accountID, &acctNumber, &currency, &rawBalance)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAccountNotFound
		}
		return nil, fmt.Errorf("query account for dashboard: %w", err)
	}

	balancePaisa, err := money.ParseDBAmount(rawBalance)
	if err != nil {
		return nil, fmt.Errorf("parse account balance: %w", err)
	}

	const txQuery = `
		SELECT id::text, reference, beneficiary_id::text, beneficiary_name,
		       beneficiary_account_number, amount::text, note, status, created_at
		FROM transactions
		WHERE from_account_id = $1::uuid
		ORDER BY created_at DESC, id DESC
		LIMIT 5
	`

	rows, err := r.pool.Query(ctx, txQuery, accountID)
	if err != nil {
		return nil, fmt.Errorf("query recent transactions: %w", err)
	}
	defer rows.Close()

	recent := make([]RecentTransaction, 0)
	for rows.Next() {
		var item RecentTransaction
		var rawAmount string
		if err := rows.Scan(
			&item.ID,
			&item.Reference,
			&item.BeneficiaryID,
			&item.BeneficiaryName,
			&item.BeneficiaryAccountNumber,
			&rawAmount,
			&item.Note,
			&item.Status,
			&item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan recent transaction: %w", err)
		}

		amtPaisa, err := money.ParseDBAmount(rawAmount)
		if err != nil {
			return nil, fmt.Errorf("parse transaction amount: %w", err)
		}
		item.Amount = money.FormatPaisa(amtPaisa)
		item.CreatedAt = item.CreatedAt.UTC()
		recent = append(recent, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recent transactions: %w", err)
	}

	return &Dashboard{
		AccountNumber:      acctNumber,
		Currency:           currency,
		Balance:            money.FormatPaisa(balancePaisa),
		RecentTransactions: recent,
	}, nil
}
