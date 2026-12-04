package outbox

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PgxStore implements OutboxStore with PostgreSQL transactions.
type PgxStore struct {
	pool *pgxpool.Pool
}

// NewPgxStore constructs a PostgreSQL-backed outbox store.
func NewPgxStore(pool *pgxpool.Pool) *PgxStore {
	return &PgxStore{pool: pool}
}

// WithinTx commits outbox changes only when the callback completes successfully.
func (s *PgxStore) WithinTx(ctx context.Context, fn func(Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin outbox transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()
	if err := fn(&pgxTx{tx: tx}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit outbox transaction: %w", err)
	}
	return nil
}

type pgxTx struct {
	tx pgx.Tx
}

// Unpublished returns pending events in outbox id order while locking rows for this transaction.
func (t *pgxTx) Unpublished(ctx context.Context, limit int) ([]Event, error) {
	// SKIP LOCKED lets multiple relay instances claim different rows without waiting.
	// The partial index on (id) WHERE published_at IS NULL matches this ordered scan.
	const query = `
		SELECT id, event_type, payload::text
		FROM outbox_events
		WHERE published_at IS NULL
		ORDER BY id
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`
	rows, err := t.tx.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("query unpublished outbox rows: %w", err)
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.ID, &event.EventType, &event.Payload); err != nil {
			return nil, fmt.Errorf("scan outbox row: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate outbox rows: %w", err)
	}
	return events, nil
}

// MarkPublished timestamps only the ids successfully published by this transaction.
func (t *pgxTx) MarkPublished(ctx context.Context, ids []int64, publishedAt time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	const query = `
		UPDATE outbox_events
		SET published_at = $2
		WHERE id = ANY($1) AND published_at IS NULL
	`
	tag, err := t.tx.Exec(ctx, query, ids, publishedAt)
	if err != nil {
		return fmt.Errorf("update published timestamps: %w", err)
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return fmt.Errorf("mark published affected %d rows, expected %d", tag.RowsAffected(), len(ids))
	}
	return nil
}
