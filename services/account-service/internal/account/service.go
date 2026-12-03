package account

import (
	"context"
	"log/slog"
)

// Service orchestrates dashboard reads with cache-aside Redis caching.
type Service struct {
	repo   Repository
	cache  DashboardCache
	logger *slog.Logger
}

// NewService constructs an account Service with Postgres fallback when cache fails.
func NewService(repo Repository, cache DashboardCache, logger *slog.Logger) *Service {
	return &Service{
		repo:   repo,
		cache:  cache,
		logger: logger,
	}
}

// GetDashboard returns the customer's dashboard snapshot.
//
// Caching and invalidation strategy: reads check Redis under dashboard:{userID} first
// (60s TTL). Transfers call cache.Delete ONLY after the Postgres transaction commits
// so concurrent reads cannot repopulate Redis with stale pre-commit balances. Any Redis
// error logs a warning and falls back to Postgres so cache outages never fail requests.
func (s *Service) GetDashboard(ctx context.Context, userID string) (*Dashboard, error) {
	if s.cache != nil {
		cached, hit, err := s.cache.Get(ctx, userID)
		if err != nil {
			if s.logger != nil {
				s.logger.Warn("dashboard cache read failed, falling back to postgres",
					"user_id", userID,
					"error", err,
				)
			}
		} else if hit {
			return cached, nil
		}
	}

	dashboard, err := s.repo.GetDashboard(ctx, userID)
	if err != nil {
		return nil, err
	}

	if s.cache != nil {
		if err := s.cache.Set(ctx, userID, dashboard, DashboardCacheTTL); err != nil && s.logger != nil {
			s.logger.Warn("dashboard cache write failed",
				"user_id", userID,
				"error", err,
			)
		}
	}

	return dashboard, nil
}
