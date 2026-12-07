// Command server runs the account-service HTTP API with automatic migrations and graceful shutdown.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/account"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/beneficiary"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/config"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/indexer"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/outbox"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/platform"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/search"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/staff"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/transaction"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/txsearch"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/user"
	"github.com/go-chi/chi/v5"
	"github.com/twmb/franz-go/pkg/kgo"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "account-service fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	auth.WarmDummyHash()

	logger := platform.NewLogger(cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if _, err := platform.RunMigrations(cfg.DatabaseURL, logger); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}

	pgPool, err := platform.NewPostgresPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pgPool.Close()

	searchClient, err := search.NewClient(cfg.OpenSearchURL, cfg.OpenSearchIndex)
	if err != nil {
		return fmt.Errorf("create OpenSearch client: %w", err)
	}
	indexManagerDone := search.StartIndexManager(ctx, searchClient, logger)
	defer func() {
		stop()
		<-indexManagerDone
	}()

	kafkaClient, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(cfg.KafkaBrokers, ",")...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.RecordDeliveryTimeout(cfg.OutboxPublishTimeout),
		kgo.ProduceRequestTimeout(cfg.OutboxPublishTimeout),
	)
	if err != nil {
		return fmt.Errorf("create Kafka producer: %w", err)
	}
	defer kafkaClient.Close()

	relay, err := outbox.NewRelay(
		outbox.NewPgxStore(pgPool),
		outbox.NewKafkaPublisher(kafkaClient, cfg.KafkaTopic),
		logger,
		cfg.OutboxPollInterval,
		cfg.OutboxBatchSize,
		cfg.OutboxPublishTimeout,
	)
	if err != nil {
		return fmt.Errorf("create outbox relay: %w", err)
	}
	relayDone := relay.Start(ctx)
	defer func() {
		stop()
		<-relayDone
	}()

	indexerClient, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(cfg.KafkaBrokers, ",")...),
		kgo.ConsumerGroup("search-indexer"),
		kgo.ConsumeTopics(cfg.KafkaTopic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.FetchMaxWait(500*time.Millisecond),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.RecordDeliveryTimeout(10*time.Second),
		kgo.ProduceRequestTimeout(10*time.Second),
	)
	if err != nil {
		return fmt.Errorf("create search indexer Kafka client: %w", err)
	}
	defer indexerClient.Close()

	indexerProcessor := indexer.NewProcessor(
		searchClient,
		indexer.NewKafkaDLQPublisher(indexerClient),
		indexer.NewKafkaCommitter(indexerClient),
		cfg.KafkaDLQTopic,
		logger,
	)
	indexerConsumer := indexer.NewKafkaConsumer(indexerClient, indexerProcessor, logger)
	indexerDone := indexerConsumer.Start(ctx)
	defer func() {
		stop()
		<-indexerDone
	}()

	redisClient, err := platform.NewRedisClient(ctx, cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}
	defer func() {
		if err := redisClient.Close(); err != nil {
			logger.Warn("close redis client failed", "error", err)
		}
	}()

	tokens, err := auth.NewTokenManager(cfg.JWTSecret, cfg.JWTTTL)
	if err != nil {
		return fmt.Errorf("init token manager: %w", err)
	}

	userRepo := user.NewPgxRepository(pgPool)
	userService := user.NewService(userRepo, tokens)
	userHandler := user.NewHandler(userService, logger)

	dashboardCache := account.NewRedisDashboardCache(redisClient)
	accountRepo := account.NewPgxRepository(pgPool)
	accountService := account.NewService(accountRepo, dashboardCache, logger)
	accountHandler := account.NewHandler(accountService, logger)

	beneficiaryRepo := beneficiary.NewPgxRepository(pgPool)
	beneficiaryService := beneficiary.NewService(beneficiaryRepo)
	beneficiaryHandler := beneficiary.NewHandler(beneficiaryService, logger)

	txRunner := transaction.NewPgxTxRunner(pgPool)
	txHistoryRepo := transaction.NewPgxHistoryRepository(pgPool)
	txService := transaction.NewService(txRunner, txHistoryRepo, dashboardCache, logger)
	txSearchRepo := txsearch.NewPgxRepository(pgPool)
	txSearchService := txsearch.NewService(
		openSearchAdapter{client: searchClient},
		txSearchRepo,
		txSearchRepo,
		cfg.SearchTimeout,
		logger,
	)
	txHandler := transaction.NewHandler(txService, logger).WithSearcher(txSearcherAdapter{svc: txSearchService})

	staffRepo := staff.NewPgxRepository(pgPool)
	staffService := staff.NewService(staffRepo, dashboardCache, logger)
	staffHandler := staff.NewHandler(staffService, logger)

	healthHandler := httpx.HealthHandler(
		pgPool,
		httpx.PingerFunc(func(ctx context.Context) error {
			return redisClient.Ping(ctx).Err()
		}),
	)

	router := httpx.NewRouter(logger, healthHandler, func(r chi.Router) {
		r.Post("/auth/login", userHandler.Login)
		r.With(httpx.Authenticate(tokens, logger)).Get("/auth/me", userHandler.Me)

		r.Group(func(cr chi.Router) {
			cr.Use(httpx.Authenticate(tokens, logger))
			cr.Use(httpx.RequireRole("customer", logger))

			cr.Get("/dashboard", accountHandler.Dashboard)
			cr.Get("/beneficiaries", beneficiaryHandler.List)
			cr.Post("/beneficiaries", beneficiaryHandler.Create)
			cr.Delete("/beneficiaries/{id}", beneficiaryHandler.Delete)
			cr.Post("/transfers", txHandler.CreateTransfer)
			cr.Get("/transactions", txHandler.ListHistory)
		})

		r.Route("/staff", func(sr chi.Router) {
			sr.Use(httpx.Authenticate(tokens, logger))
			sr.Use(httpx.RequireRole("staff", logger))

			sr.Get("/transactions", staffHandler.ListTransactions)
			sr.Patch("/transactions/{id}/status", staffHandler.UpdateStatus)
		})
	})

	srv := &http.Server{
		Addr:              ":" + cfg.HTTPPort,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "port", cfg.HTTPPort)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("http server: %w", err)
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	logger.Info("account-service stopped cleanly", slog.String("port", cfg.HTTPPort))
	return nil
}

type openSearchAdapter struct {
	client *search.Client
}

func (a openSearchAdapter) Search(ctx context.Context, body []byte) (txsearch.IndexHits, error) {
	res, err := a.client.Search(ctx, body)
	if err != nil {
		return txsearch.IndexHits{}, err
	}
	return txsearch.IndexHits{
		IDs:   res.IDs,
		Total: res.Total,
	}, nil
}

type txSearcherAdapter struct {
	svc *txsearch.Service
}

func (a txSearcherAdapter) Search(ctx context.Context, userID, q string, page, pageSize int) (*transaction.SearchResult, error) {
	res, err := a.svc.Search(ctx, userID, q, page, pageSize)
	if err != nil {
		return nil, err
	}
	return &transaction.SearchResult{
		Page:    res.Page,
		Backend: res.Backend,
	}, nil
}
