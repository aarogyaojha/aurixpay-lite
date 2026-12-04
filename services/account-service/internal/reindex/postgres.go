package reindex

import (
	"context"
	"fmt"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/search"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PgxSource loads transaction documents from Postgres using ordered UUID keyset paging.
type PgxSource struct {
	pool *pgxpool.Pool
}

// NewPgxSource constructs a PostgreSQL-backed reindex source.
func NewPgxSource(pool *pgxpool.Pool) *PgxSource {
	return &PgxSource{pool: pool}
}

// FetchAfter returns transactions with ids greater than afterID in ascending order.
func (s *PgxSource) FetchAfter(ctx context.Context, afterID string, limit int) ([]search.Document, error) {
	const query = `
		SELECT t.id::text, a.user_id::text, t.from_account_id::text,
		       t.reference, t.beneficiary_name, t.beneficiary_account_number,
		       t.amount::text, t.created_at
		FROM transactions t
		JOIN accounts a ON a.id = t.from_account_id
		WHERE ($1::uuid IS NULL OR t.id > $1::uuid)
		ORDER BY t.id
		LIMIT $2
	`
	var cursor any
	if afterID != "" {
		cursor = afterID
	}
	rows, err := s.pool.Query(ctx, query, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("query transactions for reindex: %w", err)
	}
	defer rows.Close()
	documents := make([]search.Document, 0, limit)
	for rows.Next() {
		var document search.Document
		var createdAt time.Time
		if err := rows.Scan(
			&document.TransactionID,
			&document.UserID,
			&document.FromAccountID,
			&document.Reference,
			&document.BeneficiaryName,
			&document.BeneficiaryAccountNumber,
			&document.Amount,
			&createdAt,
		); err != nil {
			return nil, fmt.Errorf("scan transaction for reindex: %w", err)
		}
		document.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
		documents = append(documents, document)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transactions for reindex: %w", err)
	}
	return documents, nil
}
