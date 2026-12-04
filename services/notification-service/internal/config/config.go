// Package config loads and validates notification-service runtime settings.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	defaultHTTPPort = "8081"
	defaultTopic    = "transaction-events"
	defaultDLQTopic = "transaction-events.dlq"
	defaultLogLevel = "info"
)

// Config contains settings required by the HTTP health endpoint and Kafka consumer.
type Config struct {
	// HTTPPort is the health server's TCP port.
	HTTPPort string
	// DatabaseURL connects to notification_db.
	DatabaseURL string
	// KafkaBrokers contains comma-separated broker addresses.
	KafkaBrokers string
	// KafkaTopic is the consumed transfer event topic.
	KafkaTopic string
	// DLQTopic receives malformed or unsupported records.
	DLQTopic string
	// LogLevel selects the structured logger's minimum level.
	LogLevel string
}

// Load reads environment variables and returns an error for missing required settings.
func Load() (Config, error) {
	cfg := Config{
		HTTPPort:     strings.TrimSpace(os.Getenv("HTTP_PORT")),
		DatabaseURL:  strings.TrimSpace(os.Getenv("DATABASE_URL")),
		KafkaBrokers: strings.TrimSpace(os.Getenv("KAFKA_BROKERS")),
		KafkaTopic:   strings.TrimSpace(os.Getenv("KAFKA_TOPIC")),
		DLQTopic:     strings.TrimSpace(os.Getenv("KAFKA_DLQ_TOPIC")),
		LogLevel:     strings.ToLower(strings.TrimSpace(os.Getenv("LOG_LEVEL"))),
	}
	if cfg.HTTPPort == "" {
		cfg.HTTPPort = defaultHTTPPort
	}
	if port, err := strconv.Atoi(cfg.HTTPPort); err != nil || port < 1 || port > 65535 {
		return Config{}, errors.New("HTTP_PORT must be a valid TCP port (1-65535)")
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if cfg.KafkaBrokers == "" {
		return Config{}, errors.New("KAFKA_BROKERS is required")
	}
	if cfg.KafkaTopic == "" {
		cfg.KafkaTopic = defaultTopic
	}
	if cfg.DLQTopic == "" {
		cfg.DLQTopic = defaultDLQTopic
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = defaultLogLevel
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return Config{}, fmt.Errorf("LOG_LEVEL must be one of debug, info, warn, error")
	}
	return cfg, nil
}
