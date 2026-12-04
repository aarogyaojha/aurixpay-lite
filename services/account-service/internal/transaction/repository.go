package transaction

import (
	"context"
	"errors"
	"fmt"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TxRepository defines database operations executed inside a single transfer transaction.
type TxRepository interface {
	GetAccountForUpdate(ctx context.Context, userID string) (*AccountSnapshot, error)
	GetBeneficiary(ctx context.Context, userID, beneficiaryID string) (*BeneficiarySnapshot, error)
	DebitAccount(ctx context.Context, accountID string, amountPaisa int64) error
	InsertTransaction(ctx context.Context, params InsertTransactionParams) (*Transaction, error)
	InsertOutboxEvent(ctx context.Context, eventType string, payload []byte) error
}

// TxRunner runs fn inside an atomic database transaction, rolling back on error.
type TxRunner interface {
	WithinTx(ctx context.Context, fn func(tx TxRepository) error) error
}

// HistoryRepository queries paginated transaction history for a customer.
type HistoryRepository interface {
	ListByUser(ctx context.Context, userID string, page, pageSize int) (*HistoryPage, error)
}

// PgxHistoryRepository implements HistoryRepository using a PostgreSQL pgxpool.
type PgxHistoryRepository struct {
	pool *pgxpool.Pool
}

// NewPgxHistoryRepository constructs a PostgreSQL-backed transaction history repository.
func NewPgxHistoryRepository(pool *pgxpool.Pool) *PgxHistoryRepository {
	return &PgxHistoryRepository{pool: pool}
}

// ListByUser returns paginated transactions for userID ordered by created_at DESC, id DESC.
func (r *PgxHistoryRepository) ListByUser(ctx context.Context, userID string, page, pageSize int) (*HistoryPage, error) {
	const countQuery = `
		SELECT COUNT(*)
		FROM transactions t
		JOIN accounts a ON a.id = t.from_account_id
		WHERE a.user_id = $1::uuid
	`
	var total int
	if err := r.pool.QueryRow(ctx, countQuery, userID).Scan(&total); err != nil {
		return nil, fmt.Errorf("count transactions: %w", err)
	}

	const listQuery = `
		SELECT t.id::text, t.reference, t.from_account_id::text, t.beneficiary_id::text,
		       t.beneficiary_name, t.beneficiary_account_number,
		       t.amount::text, t.note, t.status, t.created_at
		FROM transactions t
		JOIN accounts a ON a.id = t.from_account_id
		WHERE a.user_id = $1::uuid
		ORDER BY t.created_at DESC, t.id DESC
		LIMIT $2 OFFSET $3
	`

	offset := (page - 1) * pageSize
	rows, err := r.pool.Query(ctx, listQuery, userID, pageSize, offset)
	if err != nil {
		return nil, fmt.Errorf("query transaction history: %w", err)
	}
	defer rows.Close()

	items := make([]Transaction, 0)
	for rows.Next() {
		var item Transaction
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
			return nil, fmt.Errorf("scan transaction history row: %w", err)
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
		return nil, fmt.Errorf("iterate transaction history: %w", err)
	}

	return &HistoryPage{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
	}, nil
}

// PgxTxRunner implements TxRunner using a PostgreSQL pgxpool.
type PgxTxRunner struct {
	pool *pgxpool.Pool
}

// NewPgxTxRunner constructs a PostgreSQL transaction runner.
func NewPgxTxRunner(pool *pgxpool.Pool) *PgxTxRunner {
	return &PgxTxRunner{pool: pool}
}

// WithinTx starts a PostgreSQL transaction, executes fn, and commits only if fn returns nil.
func (r *PgxTxRunner) WithinTx(ctx context.Context, fn func(tx TxRepository) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transfer tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := fn(&pgxTxRepo{tx: tx}); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transfer tx: %w", err)
	}
	return nil
}

type pgxTxRepo struct {
	tx pgx.Tx
}

func (r *pgxTxRepo) GetAccountForUpdate(ctx context.Context, userID string) (*AccountSnapshot, error) {
	// Acquire a FOR UPDATE row lock to serialize concurrent transfers from the same
	// sender account so two parallel requests cannot both observe sufficient funds and overdraft.
	const query = `
		SELECT id::text, balance::text, currency
		FROM accounts
		WHERE user_id = $1::uuid
		FOR UPDATE
	`
	var id, rawBalance, currency string
	if err := r.tx.QueryRow(ctx, query, userID).Scan(&id, &rawBalance, &currency); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAccountNotFound
		}
		return nil, fmt.Errorf("lock account for update: %w", err)
	}

	balPaisa, err := money.ParseDBAmount(rawBalance)
	if err != nil {
		return nil, fmt.Errorf("parse locked balance: %w", err)
	}

	return &AccountSnapshot{
		ID:           id,
		BalancePaisa: balPaisa,
		Currency:     currency,
	}, nil
}

func (r *pgxTxRepo) GetBeneficiary(ctx context.Context, userID, beneficiaryID string) (*BeneficiarySnapshot, error) {
	// Acquire a FOR SHARE row lock on the beneficiary first so a concurrent DELETE on
	// this beneficiary waits until the transfer transaction commits or rolls back,
	// preventing a foreign-key violation during transaction insert.
	const query = `
		SELECT id::text, name, account_number
		FROM beneficiaries
		WHERE id = $1::uuid AND user_id = $2::uuid
		FOR SHARE
	`
	var b BeneficiarySnapshot
	if err := r.tx.QueryRow(ctx, query, beneficiaryID, userID).Scan(&b.ID, &b.Name, &b.AccountNumber); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrBeneficiaryNotFound
		}
		return nil, fmt.Errorf("query beneficiary for transfer: %w", err)
	}
	return &b, nil
}

func (r *pgxTxRepo) DebitAccount(ctx context.Context, accountID string, amountPaisa int64) error {
	const query = `
		UPDATE accounts
		SET balance = balance - $1::numeric, updated_at = NOW()
		WHERE id = $2::uuid
	`
	tag, err := r.tx.Exec(ctx, query, money.FormatPaisa(amountPaisa), accountID)
	if err != nil {
		return fmt.Errorf("debit account: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrAccountNotFound
	}
	return nil
}

func (r *pgxTxRepo) InsertTransaction(ctx context.Context, params InsertTransactionParams) (*Transaction, error) {
	// Use a savepoint so a rare reference unique-violation rolls back only this INSERT
	// rather than poisoning the surrounding PostgreSQL transaction.
	subTx, err := r.tx.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin insert savepoint: %w", err)
	}
	defer func() {
		_ = subTx.Rollback(ctx)
	}()

	const query = `
		INSERT INTO transactions (
			reference, from_account_id, beneficiary_id,
			beneficiary_name, beneficiary_account_number,
			amount, note, status
		)
		VALUES ($1, $2::uuid, $3::uuid, $4, $5, $6::numeric, $7, $8)
		RETURNING id::text, created_at
	`

	var id string
	var createdAt = Transaction{}.CreatedAt
	err = subTx.QueryRow(
		ctx,
		query,
		params.Reference,
		params.FromAccountID,
		params.BeneficiaryID,
		params.BeneficiaryName,
		params.BeneficiaryAccountNumber,
		money.FormatPaisa(params.AmountPaisa),
		params.Note,
		params.Status,
	).Scan(&id, &createdAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
			return nil, ErrDuplicateReference
		}
		return nil, fmt.Errorf("insert transaction: %w", err)
	}

	if err := subTx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit insert savepoint: %w", err)
	}

	benID := params.BeneficiaryID
	return &Transaction{
		ID:                       id,
		Reference:                params.Reference,
		FromAccountID:            params.FromAccountID,
		BeneficiaryID:            &benID,
		BeneficiaryName:          params.BeneficiaryName,
		BeneficiaryAccountNumber: params.BeneficiaryAccountNumber,
		Amount:                   money.FormatPaisa(params.AmountPaisa),
		Note:                     params.Note,
		Status:                   params.Status,
		CreatedAt:                createdAt.UTC(),
	}, nil
}

func (r *pgxTxRepo) InsertOutboxEvent(ctx context.Context, eventType string, payload []byte) error {
	const query = `
		INSERT INTO outbox_events (event_type, payload)
		VALUES ($1, $2::jsonb)
	`
	if _, err := r.tx.Exec(ctx, query, eventType, string(payload)); err != nil {
		return fmt.Errorf("insert outbox event: %w", err)
	}
	return nil
}
