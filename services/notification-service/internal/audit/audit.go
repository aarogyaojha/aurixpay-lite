// Package audit stores immutable records of events consumed from Kafka.
package audit

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Record is the audit representation of one processed source event.
type Record struct {
	// SourceEventID uniquely identifies the source service's outbox row.
	SourceEventID string
	// EventType is the originating domain event type.
	EventType string
	// ActorUserID identifies the user who caused the event.
	ActorUserID string
	// EntityType identifies the audited entity category.
	EntityType string
	// EntityID identifies the audited transaction.
	EntityID string
	// Payload preserves the original event JSON.
	Payload []byte
	// OccurredAt is the event timestamp reported by account-service.
	OccurredAt time.Time
}

// Repository inserts audit records using the transaction owned by the caller.
type Repository interface {
	// Insert writes one audit record without committing the caller's transaction.
	Insert(ctx context.Context, tx pgx.Tx, record Record) error
}

// PgxRepository writes audit records to notification_db.
type PgxRepository struct{}

// NewPgxRepository constructs a PostgreSQL audit repository.
func NewPgxRepository() *PgxRepository {
	return &PgxRepository{}
}

// Insert writes the event once; the unique source event id makes redelivery harmless.
func (r *PgxRepository) Insert(ctx context.Context, tx pgx.Tx, record Record) error {
	const query = `
		INSERT INTO audit_logs (
			source_event_id, event_type, actor_user_id, entity_type, entity_id,
			payload, occurred_at
		)
		VALUES ($1, $2, $3::uuid, $4, $5::uuid, $6::jsonb, $7)
		ON CONFLICT (source_event_id) DO NOTHING
	`
	if _, err := tx.Exec(ctx, query, record.SourceEventID, record.EventType, record.ActorUserID, record.EntityType, record.EntityID, string(record.Payload), record.OccurredAt); err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}
