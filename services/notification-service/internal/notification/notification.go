// Package notification builds and stores user-facing notification records.
package notification

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Record is a user-facing notification derived from a supported domain event.
type Record struct {
	// SourceEventID uniquely identifies the source service's outbox row.
	SourceEventID string
	// UserID is the recipient of the notification.
	UserID string
	// Type identifies the notification category.
	Type string
	// Title is the short notification heading.
	Title string
	// Body contains the formatted transfer summary.
	Body string
}

// Repository inserts notification records using the transaction owned by the caller.
type Repository interface {
	// Insert writes one notification without committing the caller's transaction.
	Insert(ctx context.Context, tx pgx.Tx, record Record) error
}

// PgxRepository writes notification records to notification_db.
type PgxRepository struct{}

// NewPgxRepository constructs a PostgreSQL notification repository.
func NewPgxRepository() *PgxRepository {
	return &PgxRepository{}
}

// Insert writes the notification once; conflicts are ignored for idempotent redelivery.
func (r *PgxRepository) Insert(ctx context.Context, tx pgx.Tx, record Record) error {
	const query = `
		INSERT INTO notifications (source_event_id, user_id, type, title, body)
		VALUES ($1, $2::uuid, $3, $4, $5)
		ON CONFLICT (source_event_id) DO NOTHING
	`
	if _, err := tx.Exec(ctx, query, record.SourceEventID, record.UserID, record.Type, record.Title, record.Body); err != nil {
		return fmt.Errorf("insert notification: %w", err)
	}
	return nil
}

// FormatTransferBody formats transfer details without converting the amount to a float.
func FormatTransferBody(amount, currency, beneficiary, reference string) string {
	return fmt.Sprintf("%s %s sent to %s (ref %s)", currency, amount, beneficiary, reference)
}
