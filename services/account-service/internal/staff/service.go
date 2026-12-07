package staff

import (
	"context"
	"log/slog"
)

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
