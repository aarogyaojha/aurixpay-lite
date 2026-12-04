package consumer

import (
	"context"
	"fmt"

	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/audit"
	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/notification"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store commits an audit record and its notification atomically.
type Store interface {
	// Save commits the audit row and notification row together.
	Save(ctx context.Context, auditRecord audit.Record, notificationRecord notification.Record) error
}

// PgxStore persists both records in the same PostgreSQL transaction.
type PgxStore struct {
	pool                   *pgxpool.Pool
	auditRepository        audit.Repository
	notificationRepository notification.Repository
}

// NewPgxStore constructs the transactional event store.
func NewPgxStore(pool *pgxpool.Pool, auditRepository audit.Repository, notificationRepository notification.Repository) *PgxStore {
	return &PgxStore{
		pool:                   pool,
		auditRepository:        auditRepository,
		notificationRepository: notificationRepository,
	}
}

// Save writes both idempotent rows in one transaction so neither can exist alone.
func (s *PgxStore) Save(ctx context.Context, auditRecord audit.Record, notificationRecord notification.Record) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin event transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()
	if err := s.auditRepository.Insert(ctx, tx, auditRecord); err != nil {
		return err
	}
	if err := s.notificationRepository.Insert(ctx, tx, notificationRecord); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit event transaction: %w", err)
	}
	return nil
}
