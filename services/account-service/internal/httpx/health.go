package httpx

import (
	"context"
	"net/http"
	"time"
)

const healthCheckTimeout = 2 * time.Second

// Pinger abstracts dependency liveness checks so /healthz can be tested with fakes.
type Pinger interface {
	Ping(ctx context.Context) error
}

// PingerFunc adapts a plain function into a Pinger.
type PingerFunc func(ctx context.Context) error

// Ping calls f(ctx).
func (f PingerFunc) Ping(ctx context.Context) error {
	return f(ctx)
}

// HealthHandler checks Postgres and Redis connectivity within a 2-second budget.
// It returns 200 {"status":"ok"} only when both respond, or 503 identifying failures.
func HealthHandler(postgres Pinger, redis Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
		defer cancel()

		pgStatus := "ok"
		redisStatus := "ok"
		healthy := true

		if postgres == nil || postgres.Ping(ctx) != nil {
			pgStatus = "failed"
			healthy = false
		}
		if redis == nil || redis.Ping(ctx) != nil {
			redisStatus = "failed"
			healthy = false
		}

		if !healthy {
			WriteJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status": "unavailable",
				"dependencies": map[string]string{
					"postgres": pgStatus,
					"redis":    redisStatus,
				},
			})
			return
		}

		WriteJSON(w, http.StatusOK, map[string]string{
			"status": "ok",
		})
	}
}
