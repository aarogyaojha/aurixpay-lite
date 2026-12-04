// Command server runs notification-service with embedded migrations and graceful shutdown.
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

	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/audit"
	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/config"
	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/consumer"
	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/httpx"
	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/notification"
	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/platform"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "notification-service fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	logger := platform.NewLogger(cfg.LogLevel)
	signalCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := platform.RunMigrations(cfg.DatabaseURL, logger); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	pool, err := platform.NewPostgresPool(signalCtx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	client, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(cfg.KafkaBrokers, ",")...),
		kgo.ConsumerGroup("notification-service"),
		kgo.ConsumeTopics(cfg.KafkaTopic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.RequiredAcks(kgo.AllISRAcks()),
	)
	if err != nil {
		return fmt.Errorf("create Kafka client: %w", err)
	}
	defer client.Close()

	handler := consumer.NewHandler(
		consumer.NewPgxStore(pool, audit.NewPgxRepository(), notification.NewPgxRepository()),
		consumer.NewKafkaDLQPublisher(client),
		cfg.DLQTopic,
		logger,
	)
	processor := consumer.NewProcessor(handler, consumer.NewKafkaCommitter(client))
	eventConsumer := consumer.NewKafkaConsumer(client, processor, logger)

	mux := chi.NewRouter()
	mux.Get("/healthz", httpx.HealthHandler(poolPinger{pool: pool}, kafkaPinger{client: client}))
	server := &http.Server{
		Addr:              ":" + cfg.HTTPPort,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	consumerCtx, cancelConsumer := context.WithCancel(signalCtx)
	consumerDone := make(chan struct{})
	var consumerErr error
	go func() {
		defer close(consumerDone)
		consumerErr = eventConsumer.Run(consumerCtx)
	}()
	defer func() {
		cancelConsumer()
		<-consumerDone
	}()

	httpErr := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "port", cfg.HTTPPort)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			httpErr <- err
		}
		close(httpErr)
	}()

	select {
	case err := <-httpErr:
		if err != nil {
			return fmt.Errorf("http server: %w", err)
		}
	case <-consumerDone:
		if consumerErr != nil {
			return fmt.Errorf("Kafka consumer: %w", consumerErr)
		}
		return errors.New("Kafka consumer stopped unexpectedly")
	case <-signalCtx.Done():
		logger.Info("shutdown signal received")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	logger.Info("notification-service stopped cleanly", slog.String("port", cfg.HTTPPort))
	return nil
}

type poolPinger struct {
	pool *pgxpool.Pool
}

func (p poolPinger) Ping(ctx context.Context) error {
	return p.pool.Ping(ctx)
}

type kafkaPinger struct {
	client *kgo.Client
}

func (p kafkaPinger) Ping(ctx context.Context) error {
	return p.client.Ping(ctx)
}
