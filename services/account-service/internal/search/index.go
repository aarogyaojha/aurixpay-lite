package search

import (
	"context"
	"log/slog"
	"time"
)

const maxIndexBackoff = 30 * time.Second

// indexDefinition keeps only immutable transaction fields so later status changes never require reindexing.
func indexDefinition() map[string]any {
	return map[string]any{
		"settings": map[string]any{
			"number_of_shards":   1,
			"number_of_replicas": 0,
		},
		"mappings": map[string]any{
			"dynamic": "strict",
			"properties": map[string]any{
				"transactionId":            map[string]any{"type": "keyword"},
				"userId":                   map[string]any{"type": "keyword"},
				"fromAccountId":            map[string]any{"type": "keyword"},
				"reference":                map[string]any{"type": "keyword"},
				"beneficiaryName":          map[string]any{"type": "text", "fields": map[string]any{"keyword": map[string]any{"type": "keyword"}}},
				"beneficiaryAccountNumber": map[string]any{"type": "keyword"},
				"amount":                   map[string]any{"type": "scaled_float", "scaling_factor": 100},
				"createdAt":                map[string]any{"type": "date"},
			},
		},
	}
}

// StartIndexManager creates the index in a background goroutine and retries until success or cancellation.
func StartIndexManager(ctx context.Context, client *Client, logger *slog.Logger) <-chan struct{} {
	if logger == nil {
		logger = slog.Default()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		backoff := 500 * time.Millisecond
		for ctx.Err() == nil {
			if err := client.EnsureIndex(ctx); err == nil {
				logger.Info("OpenSearch index is ready", "index", client.index)
				return
			} else if ctx.Err() != nil {
				return
			} else {
				logger.Error("OpenSearch index initialization failed", "error", err, "retry_in", backoff)
			}

			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return
			case <-timer.C:
			}
			backoff *= 2
			if backoff > maxIndexBackoff {
				backoff = maxIndexBackoff
			}
		}
	}()
	return done
}
