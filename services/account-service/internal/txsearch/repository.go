package txsearch

import (
	"context"
	"fmt"
	"strings"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/transaction"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PgxRepository implements Hydrator and FallbackSearcher against PostgreSQL.
type PgxRepository struct {
	pool *pgxpool.Pool
}

// NewPgxRepository constructs a PostgreSQL-backed hydration and fallback search repository.
func NewPgxRepository(pool *pgxpool.Pool) *PgxRepository {
	return &PgxRepository{pool: pool}
}

// HydrateByIDs loads transactions owned by userID whose ids appear in ids.
func (r *PgxRepository) HydrateByIDs(ctx context.Context, userID string, ids []string) ([]transaction.Transaction, error) {
	if len(ids) == 0 {
		return make([]transaction.Transaction, 0), nil
	}

	const query = `
		SELECT t.id::text, t.reference, t.from_account_id::text, t.beneficiary_id::text,
		       t.beneficiary_name, t.beneficiary_account_number,
		       t.amount::text, t.note, t.status, t.created_at
		FROM transactions t
		JOIN accounts a ON a.id = t.from_account_id
		WHERE a.user_id = $1::uuid
		  AND t.id = ANY($2::uuid[])
	`

	rows, err := r.pool.Query(ctx, query, userID, ids)
	if err != nil {
		return nil, fmt.Errorf("hydrate transactions by id: %w", err)
	}
	defer rows.Close()

	return scanTransactions(rows)
}

// SearchByUser executes the PostgreSQL fallback search with the same matching and ordering semantics.
func (r *PgxRepository) SearchByUser(
	ctx context.Context,
	userID, q string,
	amountPaisa *int64,
	page, pageSize int,
) (*transaction.HistoryPage, error) {
	likePattern := "%" + EscapeLike(q) + "%"
	refPrefix := EscapeLike(strings.ToUpper(q)) + "%"

	whereClause := `
		WHERE a.user_id = $1::uuid
		  AND (
		    t.beneficiary_name ILIKE $2 ESCAPE '\'
		    OR t.reference LIKE $3 ESCAPE '\'
		  )
	`
	args := []any{userID, likePattern, refPrefix}
	if amountPaisa != nil {
		whereClause = `
		WHERE a.user_id = $1::uuid
		  AND (
		    t.beneficiary_name ILIKE $2 ESCAPE '\'
		    OR t.reference LIKE $3 ESCAPE '\'
		    OR t.amount = $4::numeric
		  )
	`
		args = append(args, money.FormatPaisa(*amountPaisa))
	}

	countQuery := `
		SELECT COUNT(*)
		FROM transactions t
		JOIN accounts a ON a.id = t.from_account_id
	` + whereClause

	var total int
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count fallback search transactions: %w", err)
	}

	limitParam := len(args) + 1
	offsetParam := len(args) + 2
	listQuery := fmt.Sprintf(`
		SELECT t.id::text, t.reference, t.from_account_id::text, t.beneficiary_id::text,
		       t.beneficiary_name, t.beneficiary_account_number,
		       t.amount::text, t.note, t.status, t.created_at
		FROM transactions t
		JOIN accounts a ON a.id = t.from_account_id
		%s
		ORDER BY t.created_at DESC, t.id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, limitParam, offsetParam)

	offset := (page - 1) * pageSize
	listArgs := append(args, pageSize, offset)

	rows, err := r.pool.Query(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, fmt.Errorf("query fallback search transactions: %w", err)
	}
	defer rows.Close()

	items, err := scanTransactions(rows)
	if err != nil {
		return nil, err
	}

	return &transaction.HistoryPage{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
	}, nil
}

func scanTransactions(rows pgx.Rows) ([]transaction.Transaction, error) {
	items := make([]transaction.Transaction, 0)
	for rows.Next() {
		var item transaction.Transaction
		var rawAmount string
		if err := rows.Scan(
			&item.ID,
			&item.Reference,
			&item.FromAccountID,
			&item.BeneficiaryID,
			&item.BeneficiaryName,
			&item.BeneficiaryAccountNumber,
			&rawAmount,
			&item.Note,
			&item.Status,
			&item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan transaction row: %w", err)
		}

		amtPaisa, err := money.ParseDBAmount(rawAmount)
		if err != nil {
			return nil, fmt.Errorf("parse transaction amount: %w", err)
		}
		item.Amount = money.FormatPaisa(amtPaisa)
		item.CreatedAt = item.CreatedAt.UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transaction rows: %w", err)
	}
	return items, nil
}
