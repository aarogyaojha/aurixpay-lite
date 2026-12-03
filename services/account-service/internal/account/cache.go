package account

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// DashboardCacheTTL defines how long dashboard snapshots stay cached in Redis.
const DashboardCacheTTL = 60 * time.Second

// DashboardCache abstracts Redis dashboard caching and post-commit invalidation.
type DashboardCache interface {
	Get(ctx context.Context, userID string) (*Dashboard, bool, error)
	Set(ctx context.Context, userID string, dashboard *Dashboard, ttl time.Duration) error
	Delete(ctx context.Context, userID string) error
}

// RedisDashboardCache stores serialized dashboard payloads in Redis under dashboard:{userID}.
type RedisDashboardCache struct {
	client *redis.Client
}

// NewRedisDashboardCache constructs a Redis-backed DashboardCache.
func NewRedisDashboardCache(client *redis.Client) *RedisDashboardCache {
	return &RedisDashboardCache{client: client}
}

// DashboardCacheKey returns the canonical Redis key for a user's dashboard cache.
func DashboardCacheKey(userID string) string {
	return "dashboard:" + userID
}

// Get fetches a cached dashboard payload, returning (nil, false, nil) on cache miss.
func (c *RedisDashboardCache) Get(ctx context.Context, userID string) (*Dashboard, bool, error) {
	raw, err := c.client.Get(ctx, DashboardCacheKey(userID)).Bytes()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, false, nil
		}
		return nil, false, err
	}

	var d Dashboard
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, false, err
	}
	if d.RecentTransactions == nil {
		d.RecentTransactions = make([]RecentTransaction, 0)
	}
	return &d, true, nil
}

// Set writes a serialized dashboard payload to Redis with the given TTL.
func (c *RedisDashboardCache) Set(ctx context.Context, userID string, dashboard *Dashboard, ttl time.Duration) error {
	raw, err := json.Marshal(dashboard)
	if err != nil {
		return err
	}
	return c.client.Set(ctx, DashboardCacheKey(userID), raw, ttl).Err()
}

// Delete removes the cached dashboard key so the next read observes fresh committed data.
func (c *RedisDashboardCache) Delete(ctx context.Context, userID string) error {
	return c.client.Del(ctx, DashboardCacheKey(userID)).Err()
}
