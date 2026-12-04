// Package reindex rebuilds the transaction index from the authoritative Postgres tables.
package reindex

import (
	"context"
	"errors"
	"fmt"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/search"
)

// Source loads transaction documents after a keyset cursor.
type Source interface {
	FetchAfter(ctx context.Context, afterID string, limit int) ([]search.Document, error)
}

// Sink creates the index and writes batches of documents.
type Sink interface {
	EnsureIndex(ctx context.Context) error
	BulkIndex(ctx context.Context, documents []search.Document) ([]search.BulkItemResult, error)
}

// Run idempotently copies every source document to the sink in keyset batches.
func Run(ctx context.Context, source Source, sink Sink, batchSize int) error {
	if source == nil || sink == nil {
		return errors.New("reindex source and sink are required")
	}
	if batchSize <= 0 {
		return errors.New("reindex batch size must be positive")
	}
	if err := sink.EnsureIndex(ctx); err != nil {
		return fmt.Errorf("ensure transaction index: %w", err)
	}
	cursor := ""
	for {
		documents, err := source.FetchAfter(ctx, cursor, batchSize)
		if err != nil {
			return fmt.Errorf("fetch transactions after %q: %w", cursor, err)
		}
		if len(documents) == 0 {
			return nil
		}
		if len(documents) > batchSize {
			return fmt.Errorf("reindex source returned %d documents, limit is %d", len(documents), batchSize)
		}
		for i, document := range documents {
			if document.TransactionID == "" || document.TransactionID <= cursor ||
				(i > 0 && document.TransactionID <= documents[i-1].TransactionID) {
				return fmt.Errorf("reindex source returned invalid keyset order at document %d", i)
			}
		}
		results, err := sink.BulkIndex(ctx, documents)
		if err != nil {
			return fmt.Errorf("bulk index transactions after %q: %w", cursor, err)
		}
		if len(results) != len(documents) {
			return fmt.Errorf("bulk response has %d results for %d documents", len(results), len(documents))
		}
		for i, result := range results {
			if result.Status < 200 || result.Status >= 300 {
				return fmt.Errorf("bulk index transaction %s failed with status %d: %s", documents[i].TransactionID, result.Status, result.Error)
			}
		}
		cursor = documents[len(documents)-1].TransactionID
		if len(documents) < batchSize {
			return nil
		}
	}
}
