// Command reindex rebuilds the transaction OpenSearch index from account_db.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/config"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/platform"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/reindex"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/search"
)

const batchSize = 500

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "reindex fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadReindex()
	if err != nil {
		return fmt.Errorf("load reindex config: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger := platform.NewLogger(os.Getenv("LOG_LEVEL"))
	pool, err := platform.NewPostgresPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	client, err := search.NewClient(cfg.OpenSearchURL, cfg.OpenSearchIndex)
	if err != nil {
		return fmt.Errorf("create OpenSearch client: %w", err)
	}
	if err := reindex.Run(ctx, reindex.NewPgxSource(pool), client, batchSize); err != nil {
		return fmt.Errorf("reindex transactions: %w", err)
	}
	logger.Info("transaction reindex completed", "index", cfg.OpenSearchIndex, "batch_size", batchSize)
	return nil
}
