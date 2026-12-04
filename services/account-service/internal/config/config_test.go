package config

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	validSecret := "0123456789abcdef0123456789abcdef"

	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
		check   func(t *testing.T, cfg Config)
	}{
		{
			name: "valid with defaults",
			env: map[string]string{
				"DATABASE_URL":  "postgres://aurixpay:pass@localhost:5432/account_db?sslmode=disable",
				"REDIS_ADDR":    "localhost:6379",
				"JWT_SECRET":    validSecret,
				"KAFKA_BROKERS": "localhost:9092",
			},
			check: func(t *testing.T, cfg Config) {
				t.Helper()
				if cfg.HTTPPort != "8080" {
					t.Fatalf("expected default HTTPPort 8080, got %q", cfg.HTTPPort)
				}
				if cfg.JWTTTL != 60*time.Minute {
					t.Fatalf("expected default JWTTTL 60m, got %v", cfg.JWTTTL)
				}
				if cfg.LogLevel != "info" {
					t.Fatalf("expected default LogLevel info, got %q", cfg.LogLevel)
				}
				if cfg.KafkaTopic != "transaction-events" || cfg.OutboxPollInterval != 500*time.Millisecond || cfg.OutboxBatchSize != 100 || cfg.OutboxPublishTimeout != 10*time.Second {
					t.Fatalf("unexpected outbox defaults: topic=%q interval=%v batch=%d timeout=%v", cfg.KafkaTopic, cfg.OutboxPollInterval, cfg.OutboxBatchSize, cfg.OutboxPublishTimeout)
				}
				if cfg.KafkaDLQTopic != "transaction-events.dlq" {
					t.Fatalf("KafkaDLQTopic = %q, want transaction-events.dlq", cfg.KafkaDLQTopic)
				}
				if cfg.OpenSearchURL != "http://opensearch:9200" || cfg.OpenSearchIndex != "transactions-v1" {
					t.Fatalf("unexpected OpenSearch defaults: URL=%q index=%q", cfg.OpenSearchURL, cfg.OpenSearchIndex)
				}
			},
		},
		{
			name: "reject short JWT secret",
			env: map[string]string{
				"DATABASE_URL":  "postgres://aurixpay:pass@localhost:5432/account_db",
				"REDIS_ADDR":    "localhost:6379",
				"JWT_SECRET":    "too-short",
				"KAFKA_BROKERS": "localhost:9092",
			},
			wantErr: true,
		},
		{
			name: "reject invalid HTTP port",
			env: map[string]string{
				"HTTP_PORT":     "99999",
				"DATABASE_URL":  "postgres://aurixpay:pass@localhost:5432/account_db",
				"REDIS_ADDR":    "localhost:6379",
				"JWT_SECRET":    validSecret,
				"KAFKA_BROKERS": "localhost:9092",
			},
			wantErr: true,
		},
		{
			name: "reject missing database url",
			env: map[string]string{
				"REDIS_ADDR": "localhost:6379",
				"JWT_SECRET": validSecret,
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"HTTP_PORT", "DATABASE_URL", "REDIS_ADDR", "REDIS_PASSWORD", "JWT_SECRET", "JWT_TTL", "LOG_LEVEL", "KAFKA_BROKERS", "KAFKA_TOPIC", "KAFKA_DLQ_TOPIC", "OUTBOX_POLL_INTERVAL", "OUTBOX_BATCH_SIZE", "OUTBOX_PUBLISH_TIMEOUT", "OPENSEARCH_URL", "OPENSEARCH_INDEX"} {
				t.Setenv(k, "")
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			cfg, err := Load()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, cfg)
			}
		})
	}
}

func TestLoadReindexDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://aurixpay:pass@localhost:5432/account_db")
	t.Setenv("OPENSEARCH_URL", "")
	t.Setenv("OPENSEARCH_INDEX", "")
	cfg, err := LoadReindex()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OpenSearchURL != "http://opensearch:9200" || cfg.OpenSearchIndex != "transactions-v1" {
		t.Fatalf("reindex OpenSearch config = %+v, want defaults", cfg)
	}
}
