// Package config loads and validates runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPPort             = "8080"
	defaultJWTTTL               = 60 * time.Minute
	defaultLogLevel             = "info"
	minJWTSecretLen             = 32
	defaultKafkaTopic           = "transaction-events"
	defaultKafkaDLQTopic        = "transaction-events.dlq"
	defaultOutboxPollInterval   = 500 * time.Millisecond
	defaultOutboxBatchSize      = 100
	defaultOutboxPublishTimeout = 10 * time.Second
	defaultOpenSearchURL        = "http://opensearch:9200"
	defaultOpenSearchIndex      = "transactions-v1"
	defaultSearchTimeout        = 2 * time.Second
)

// Config holds validated settings required by the account-service HTTP server.
type Config struct {
	HTTPPort             string
	DatabaseURL          string
	RedisAddr            string
	RedisPassword        string
	JWTSecret            string
	JWTTTL               time.Duration
	LogLevel             string
	KafkaBrokers         string
	KafkaTopic           string
	KafkaDLQTopic        string
	OutboxPollInterval   time.Duration
	OutboxBatchSize      int
	OutboxPublishTimeout time.Duration
	OpenSearchURL        string
	OpenSearchIndex      string
	SearchTimeout        time.Duration
}

// SeedConfig holds validated settings required by the database seed command.
type SeedConfig struct {
	DatabaseURL  string
	SeedPassword string
}

// Load reads environment variables, applies documented defaults, and fails fast
// on missing or invalid values so misconfigured deployments never start.
func Load() (Config, error) {
	var errs []error

	port := strings.TrimSpace(os.Getenv("HTTP_PORT"))
	if port == "" {
		port = defaultHTTPPort
	} else {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			errs = append(errs, fmt.Errorf("HTTP_PORT must be a valid TCP port (1-65535)"))
		}
	}

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}

	redisAddr := strings.TrimSpace(os.Getenv("REDIS_ADDR"))
	if redisAddr == "" {
		errs = append(errs, errors.New("REDIS_ADDR is required"))
	}

	kafkaBrokers := strings.TrimSpace(os.Getenv("KAFKA_BROKERS"))
	if kafkaBrokers == "" {
		errs = append(errs, errors.New("KAFKA_BROKERS is required"))
	}

	kafkaTopic := strings.TrimSpace(os.Getenv("KAFKA_TOPIC"))
	if kafkaTopic == "" {
		kafkaTopic = defaultKafkaTopic
	}

	kafkaDLQTopic := strings.TrimSpace(os.Getenv("KAFKA_DLQ_TOPIC"))
	if kafkaDLQTopic == "" {
		kafkaDLQTopic = defaultKafkaDLQTopic
	}

	outboxPollInterval := defaultOutboxPollInterval
	if rawInterval := strings.TrimSpace(os.Getenv("OUTBOX_POLL_INTERVAL")); rawInterval != "" {
		parsed, err := time.ParseDuration(rawInterval)
		if err != nil || parsed <= 0 {
			errs = append(errs, errors.New("OUTBOX_POLL_INTERVAL must be a positive duration (for example 500ms)"))
		} else {
			outboxPollInterval = parsed
		}
	}

	outboxBatchSize := defaultOutboxBatchSize
	if rawBatchSize := strings.TrimSpace(os.Getenv("OUTBOX_BATCH_SIZE")); rawBatchSize != "" {
		parsed, err := strconv.Atoi(rawBatchSize)
		if err != nil || parsed <= 0 {
			errs = append(errs, errors.New("OUTBOX_BATCH_SIZE must be a positive integer"))
		} else {
			outboxBatchSize = parsed
		}
	}

	outboxPublishTimeout := defaultOutboxPublishTimeout
	if rawTimeout := strings.TrimSpace(os.Getenv("OUTBOX_PUBLISH_TIMEOUT")); rawTimeout != "" {
		parsed, err := time.ParseDuration(rawTimeout)
		if err != nil || parsed <= 0 {
			errs = append(errs, errors.New("OUTBOX_PUBLISH_TIMEOUT must be a positive duration (for example 10s)"))
		} else {
			outboxPublishTimeout = parsed
		}
	}

	openSearchURL := strings.TrimSpace(os.Getenv("OPENSEARCH_URL"))
	if openSearchURL == "" {
		openSearchURL = defaultOpenSearchURL
	}

	openSearchIndex := strings.TrimSpace(os.Getenv("OPENSEARCH_INDEX"))
	if openSearchIndex == "" {
		openSearchIndex = defaultOpenSearchIndex
	}

	searchTimeout := defaultSearchTimeout
	if rawSearchTimeout := strings.TrimSpace(os.Getenv("SEARCH_TIMEOUT")); rawSearchTimeout != "" {
		parsed, err := time.ParseDuration(rawSearchTimeout)
		if err != nil || parsed <= 0 {
			errs = append(errs, errors.New("SEARCH_TIMEOUT must be a positive duration (for example 2s)"))
		} else {
			searchTimeout = parsed
		}
	}

	// Secret length is checked strictly because weak HS256 keys enable offline brute-force attacks.
	jwtSecret := os.Getenv("JWT_SECRET")
	if len(jwtSecret) < minJWTSecretLen {
		errs = append(errs, fmt.Errorf("JWT_SECRET must be at least %d characters", minJWTSecretLen))
	}

	jwtTTL := defaultJWTTTL
	if rawTTL := strings.TrimSpace(os.Getenv("JWT_TTL")); rawTTL != "" {
		parsed, err := time.ParseDuration(rawTTL)
		if err != nil || parsed <= 0 {
			errs = append(errs, errors.New("JWT_TTL must be a positive duration (for example 60m)"))
		} else {
			jwtTTL = parsed
		}
	}

	logLevel := strings.ToLower(strings.TrimSpace(os.Getenv("LOG_LEVEL")))
	if logLevel == "" {
		logLevel = defaultLogLevel
	} else {
		switch logLevel {
		case "debug", "info", "warn", "error":
		default:
			errs = append(errs, errors.New("LOG_LEVEL must be one of debug, info, warn, error"))
		}
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}

	return Config{
		HTTPPort:             port,
		DatabaseURL:          dbURL,
		RedisAddr:            redisAddr,
		RedisPassword:        os.Getenv("REDIS_PASSWORD"),
		JWTSecret:            jwtSecret,
		JWTTTL:               jwtTTL,
		LogLevel:             logLevel,
		KafkaBrokers:         kafkaBrokers,
		KafkaTopic:           kafkaTopic,
		KafkaDLQTopic:        kafkaDLQTopic,
		OutboxPollInterval:   outboxPollInterval,
		OutboxBatchSize:      outboxBatchSize,
		OutboxPublishTimeout: outboxPublishTimeout,
		OpenSearchURL:        openSearchURL,
		OpenSearchIndex:      openSearchIndex,
		SearchTimeout:        searchTimeout,
	}, nil
}

// ReindexConfig holds database and OpenSearch settings for the reindex command.
type ReindexConfig struct {
	DatabaseURL     string
	OpenSearchURL   string
	OpenSearchIndex string
}

// LoadReindex reads the settings required by the standalone reindex command.
func LoadReindex() (ReindexConfig, error) {
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return ReindexConfig{}, errors.New("DATABASE_URL is required")
	}
	openSearchURL := strings.TrimSpace(os.Getenv("OPENSEARCH_URL"))
	if openSearchURL == "" {
		openSearchURL = defaultOpenSearchURL
	}
	openSearchIndex := strings.TrimSpace(os.Getenv("OPENSEARCH_INDEX"))
	if openSearchIndex == "" {
		openSearchIndex = defaultOpenSearchIndex
	}

	searchTimeout := defaultSearchTimeout
	if rawSearchTimeout := strings.TrimSpace(os.Getenv("SEARCH_TIMEOUT")); rawSearchTimeout != "" {
		parsed, err := time.ParseDuration(rawSearchTimeout)
		if err != nil || parsed <= 0 {
			errs = append(errs, errors.New("SEARCH_TIMEOUT must be a positive duration (for example 2s)"))
		} else {
			searchTimeout = parsed
		}
	}
	return ReindexConfig{
		DatabaseURL:     databaseURL,
		OpenSearchURL:   openSearchURL,
		OpenSearchIndex: openSearchIndex,
	}, nil
}

// LoadSeed reads and validates environment variables for the standalone seed binary
// without requiring HTTP or JWT settings that seeding does not use.
func LoadSeed() (SeedConfig, error) {
	var errs []error

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}

	seedPass := os.Getenv("SEED_PASSWORD")
	if strings.TrimSpace(seedPass) == "" {
		errs = append(errs, errors.New("SEED_PASSWORD is required"))
	}

	if len(errs) > 0 {
		return SeedConfig{}, errors.Join(errs...)
	}

	return SeedConfig{
		DatabaseURL:  dbURL,
		SeedPassword: seedPass,
	}, nil
}
