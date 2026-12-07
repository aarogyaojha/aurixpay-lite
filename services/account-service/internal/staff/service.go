package staff

import (
	"context"
	"log/slog"
	"time"
)

const cacheInvalidateTimeout = 2 * time.Second

// DashboardInvalidator deletes the cached dashboard entry after a status change commits.
type DashboardInvalidator interface {
	Delete(ctx context.Context, userID string) error
}

// Service implements staff transaction listing and review status updates.
type Service struct {
	repo   Repository
	cache  DashboardInvalidator
	logger *slog.Logger
}

// NewService constructs a staff Service.
func NewService(repo Repository, cache DashboardInvalidator, logger *slog.Logger) *Service {
	return &Service{
		repo:   repo,
		cache:  cache,
		logger: logger,
	}
}

// ListTransactions returns filtered, paginated transactions for staff review.
func (s *Service) ListTransactions(ctx context.Context, filter ListFilter) (*StaffHistoryPage, error) {
	return s.repo.ListTransactions(ctx, filter)
}

// UpdateStatus transitions a transaction to flagged or approved and invalidates the owner's dashboard cache.
func (s *Service) UpdateStatus(ctx context.Context, txID, staffUserID, nextStatus string) (*StaffTransaction, error) {
	updated, ownerID, err := s.repo.UpdateStatus(ctx, txID, staffUserID, nextStatus)
	if err != nil {
		return nil, err
	}

	// Invalidate dashboard:{ownerID} after commit because the customer dashboard displays
	// recent transaction statuses. No search re-index is needed because status is not indexed
	// in OpenSearch and search results hydrate status from PostgreSQL.
	if s.cache != nil && ownerID != "" {
		delCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cacheInvalidateTimeout)
		defer cancel()
		if err := s.cache.Delete(delCtx, ownerID); err != nil && s.logger != nil {
			s.logger.Warn("dashboard cache invalidation failed after staff status update",
				"owner_id", ownerID,
				"transaction_id", txID,
				"error", err,
			)
		}
	}

	return updated, nil
}
