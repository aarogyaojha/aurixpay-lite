package staff

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository defines database operations for staff transaction review.
type Repository interface {
	ListTransactions(ctx context.Context, filter ListFilter) (*StaffHistoryPage, error)
	UpdateStatus(ctx context.Context, txID, staffUserID, nextStatus string) (*StaffTransaction, string, error)
}

// PgxRepository implements Repository against PostgreSQL.
type PgxRepository struct {
	pool *pgxpool.Pool
}

// NewPgxRepository constructs a PostgreSQL-backed staff transaction repository.
func NewPgxRepository(pool *pgxpool.Pool) *PgxRepository {
	return &PgxRepository{pool: pool}
}

// BuildListQuery constructs the parameterized COUNT and SELECT queries for ListTransactions.
// Only fixed SQL fragments with positional parameters are appended so user-controlled filter
// values can never alter SQL structure.
func BuildListQuery(filter ListFilter) (countQuery string, countArgs []any, listQuery string, listArgs []any) {
	var clauses []string
	var args []any

	if filter.Status != "" {
		args = append(args, filter.Status)
		clauses = append(clauses, fmt.Sprintf("t.status = $%d", len(args)))
	}
	if filter.From != nil {
		args = append(args, filter.From.UTC())
		clauses = append(clauses, fmt.Sprintf("t.created_at >= $%d", len(args)))
	}
	if filter.To != nil {
		// Use an exclusive upper bound at the next UTC midnight so the entire "to" date is included.
		args = append(args, filter.To.UTC().AddDate(0, 0, 1))
		clauses = append(clauses, fmt.Sprintf("t.created_at < $%d", len(args)))
	}
	if filter.MinAmountPaisa != nil {
		args = append(args, money.FormatPaisa(*filter.MinAmountPaisa))
		clauses = append(clauses, fmt.Sprintf("t.amount >= $%d::numeric", len(args)))
	}
	if filter.MaxAmountPaisa != nil {
		args = append(args, money.FormatPaisa(*filter.MaxAmountPaisa))
		clauses = append(clauses, fmt.Sprintf("t.amount <= $%d::numeric", len(args)))
	}

	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = " WHERE " + strings.Join(clauses, " AND ")
	}

	const fromJoin = `
		FROM transactions t
		JOIN accounts a ON a.id = t.from_account_id
		JOIN users u ON u.id = a.user_id`

	countQuery = "SELECT COUNT(*)" + fromJoin + whereSQL
	countArgs = append([]any(nil), args...)

	limitParam := len(args) + 1
	offsetParam := len(args) + 2
	listQuery = fmt.Sprintf(`
		SELECT t.id::text, t.reference, u.full_name, u.email,
		       t.beneficiary_name, t.beneficiary_account_number,
		       t.amount::text, t.status, t.reviewed_at, t.created_at
		%s%s
		ORDER BY t.created_at DESC, t.id DESC
		LIMIT $%d OFFSET $%d`, fromJoin, whereSQL, limitParam, offsetParam)

	offset := (filter.Page - 1) * filter.PageSize
	listArgs = append(append([]any(nil), args...), filter.PageSize, offset)
	return countQuery, countArgs, listQuery, listArgs
}

// ListTransactions returns a filtered, paginated list of transactions across all customers.
func (r *PgxRepository) ListTransactions(ctx context.Context, filter ListFilter) (*StaffHistoryPage, error) {
	countQuery, countArgs, listQuery, listArgs := BuildListQuery(filter)

	var total int
	if err := r.pool.QueryRow(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count staff transactions: %w", err)
	}

	rows, err := r.pool.Query(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, fmt.Errorf("query staff transactions: %w", err)
	}
	defer rows.Close()

	items := make([]StaffTransaction, 0)
	for rows.Next() {
		var item StaffTransaction
		var rawAmount string
		if err := rows.Scan(
			&item.ID,
			&item.Reference,
			&item.CustomerName,
			&item.CustomerEmail,
			&item.BeneficiaryName,
			&item.BeneficiaryAccountNumber,
			&rawAmount,
			&item.Status,
			&item.ReviewedAt,
			&item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan staff transaction row: %w", err)
		}

		amtPaisa, err := money.ParseDBAmount(rawAmount)
		if err != nil {
			return nil, fmt.Errorf("parse staff transaction amount: %w", err)
		}
		item.Amount = money.FormatPaisa(amtPaisa)
		item.CreatedAt = item.CreatedAt.UTC()
		if item.ReviewedAt != nil {
			utc := item.ReviewedAt.UTC()
			item.ReviewedAt = &utc
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate staff transactions: %w", err)
	}

	return &StaffHistoryPage{
		Items:    items,
		Page:     filter.Page,
		PageSize: filter.PageSize,
		Total:    total,
	}, nil
}

// UpdateStatus transitions a transaction to nextStatus inside a single database transaction
// and returns the updated item alongside the owning customer's user id.
func (r *PgxRepository) UpdateStatus(
	ctx context.Context,
	txID, staffUserID, nextStatus string,
) (*StaffTransaction, string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("begin status update tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const lockQuery = `
		SELECT t.status, a.user_id::text
		FROM transactions t
		JOIN accounts a ON a.id = t.from_account_id
		WHERE t.id = $1::uuid
		FOR UPDATE OF t
	`
	var currentStatus, ownerUserID string
	if err := tx.QueryRow(ctx, lockQuery, txID).Scan(&currentStatus, &ownerUserID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", ErrTransactionNotFound
		}
		return nil, "", fmt.Errorf("lock transaction for status update: %w", err)
	}

	if currentStatus == nextStatus {
		return nil, "", ErrStatusConflict
	}

	const updateQuery = `
		UPDATE transactions
		SET status = $1,
		    reviewed_by = $2::uuid,
		    reviewed_at = NOW()
		WHERE id = $3::uuid
	`
	if _, err := tx.Exec(ctx, updateQuery, nextStatus, staffUserID, txID); err != nil {
		return nil, "", fmt.Errorf("update transaction status: %w", err)
	}

	const selectUpdated = `
		SELECT t.id::text, t.reference, u.full_name, u.email,
		       t.beneficiary_name, t.beneficiary_account_number,
		       t.amount::text, t.status, t.reviewed_at, t.created_at
		FROM transactions t
		JOIN accounts a ON a.id = t.from_account_id
		JOIN users u ON u.id = a.user_id
		WHERE t.id = $1::uuid
	`
	var item StaffTransaction
	var rawAmount string
	if err := tx.QueryRow(ctx, selectUpdated, txID).Scan(
		&item.ID,
		&item.Reference,
		&item.CustomerName,
		&item.CustomerEmail,
		&item.BeneficiaryName,
		&item.BeneficiaryAccountNumber,
		&rawAmount,
		&item.Status,
		&item.ReviewedAt,
		&item.CreatedAt,
	); err != nil {
		return nil, "", fmt.Errorf("read updated staff transaction: %w", err)
	}

	amtPaisa, err := money.ParseDBAmount(rawAmount)
	if err != nil {
		return nil, "", fmt.Errorf("parse updated transaction amount: %w", err)
	}
	item.Amount = money.FormatPaisa(amtPaisa)
	item.CreatedAt = item.CreatedAt.UTC()
	if item.ReviewedAt != nil {
		utc := item.ReviewedAt.UTC()
		item.ReviewedAt = &utc
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, "", fmt.Errorf("commit status update tx: %w", err)
	}

	return &item, ownerUserID, nil
}
