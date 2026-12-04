// Package httpx provides the notification-service health endpoint.
package httpx

import (
	"context"
	"net/http"
	"time"
)

// Pinger abstracts a dependency health check.
type Pinger interface {
	// Ping returns nil only while the dependency responds.
	Ping(ctx context.Context) error
}

// HealthHandler responds healthy only when Postgres and Kafka both answer in two seconds.
func HealthHandler(postgres, kafka Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		pgStatus, kafkaStatus := "ok", "ok"
		if postgres == nil || postgres.Ping(ctx) != nil {
			pgStatus = "failed"
		}
		if kafka == nil || kafka.Ping(ctx) != nil {
			kafkaStatus = "failed"
		}
		if pgStatus != "ok" || kafkaStatus != "ok" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"unavailable","dependencies":{"postgres":"` + pgStatus + `","kafka":"` + kafkaStatus + `"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}
}
