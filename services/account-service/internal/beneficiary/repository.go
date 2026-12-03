package beneficiary

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository defines persistence operations for customer beneficiaries.
type Repository interface {
	ListByUser(ctx context.Context, userID string) ([]Beneficiary, error)
	Create(ctx context.Context, userID string, input CreateInput) (*Beneficiary, error)
	Delete(ctx context.Context, userID, beneficiaryID string) error
}

// PgxRepository implements Repository using PostgreSQL via pgxpool.
type PgxRepository struct {
	pool *pgxpool.Pool
}

// NewPgxRepository constructs a PostgreSQL-backed beneficiary repository.
func NewPgxRepository(pool *pgxpool.Pool) *PgxRepository {
	return &PgxRepository{pool: pool}
}

// ListByUser returns all beneficiaries saved by userID ordered newest-first.
func (r *PgxRepository) ListByUser(ctx context.Context, userID string) ([]Beneficiary, error) {
	const query = `
		SELECT id::text, name, account_number, bank_name, created_at
		FROM beneficiaries
		WHERE user_id = $1::uuid
		ORDER BY created_at DESC, id DESC
	`

	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list beneficiaries: %w", err)
	}
	defer rows.Close()

	items := make([]Beneficiary, 0)
	for rows.Next() {
		var b Beneficiary
		if err := rows.Scan(&b.ID, &b.Name, &b.AccountNumber, &b.BankName, &b.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan beneficiary: %w", err)
		}
		b.CreatedAt = b.CreatedAt.UTC()
		items = append(items, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate beneficiaries: %w", err)
	}

	return items, nil
}

// Create inserts a beneficiary for userID and translates unique constraint violations
// on (user_id, account_number) to ErrDuplicate.
func (r *PgxRepository) Create(ctx context.Context, userID string, input CreateInput) (*Beneficiary, error) {
	const query = `
		INSERT INTO beneficiaries (user_id, name, account_number, bank_name)
		VALUES ($1::uuid, $2, $3, $4)
		RETURNING id::text, name, account_number, bank_name, created_at
	`

	var b Beneficiary
	err := r.pool.QueryRow(ctx, query, userID, input.Name, input.AccountNumber, input.BankName).Scan(
		&b.ID,
		&b.Name,
		&b.AccountNumber,
		&b.BankName,
		&b.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
			return nil, ErrDuplicate
		}
		return nil, fmt.Errorf("insert beneficiary: %w", err)
	}
	b.CreatedAt = b.CreatedAt.UTC()
	return &b, nil
}

// Delete removes a beneficiary only if it belongs to userID.
// Scoping the WHERE clause by both id and user_id returns ErrNotFound for both
// non-existent rows and rows owned by other users so attackers cannot probe IDs.
func (r *PgxRepository) Delete(ctx context.Context, userID, beneficiaryID string) error {
	const query = `
		DELETE FROM beneficiaries
		WHERE id = $1::uuid AND user_id = $2::uuid
	`

	tag, err := r.pool.Exec(ctx, query, beneficiaryID, userID)
	if err != nil {
		return fmt.Errorf("delete beneficiary: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
