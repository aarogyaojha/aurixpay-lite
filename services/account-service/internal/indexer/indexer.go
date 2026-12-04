// Package indexer consumes transaction events and writes immutable documents to OpenSearch.
package indexer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/search"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	transferCompleted = "transfer.completed"
	batchSize         = 100
	retryInterval     = 500 * time.Millisecond
	maxRetryBackoff   = 30 * time.Second
)

// BulkIndexer indexes a batch of immutable transaction documents.
type BulkIndexer interface {
	BulkIndex(ctx context.Context, documents []search.Document) ([]search.BulkItemResult, error)
}

// DLQPublisher sends records that cannot be indexed to the dead-letter topic.
type DLQPublisher interface {
	Publish(ctx context.Context, record *kgo.Record) error
}

// Committer synchronously commits handled Kafka records.
type Committer interface {
	Commit(ctx context.Context, records ...*kgo.Record) error
}

// Processor validates and indexes one batch before committing its offsets.
type Processor struct {
	indexer   BulkIndexer
	dlq       DLQPublisher
	committer Committer
	dlqTopic  string
	logger    *slog.Logger
}

// NewProcessor constructs a processor that commits only terminally handled records.
func NewProcessor(indexer BulkIndexer, dlq DLQPublisher, committer Committer, dlqTopic string, logger *slog.Logger) *Processor {
	if logger == nil {
		logger = slog.Default()
	}
	return &Processor{indexer: indexer, dlq: dlq, committer: committer, dlqTopic: dlqTopic, logger: logger}
}

// Process indexes supported records, dead-letters invalid ones, and commits the batch.
func (p *Processor) Process(ctx context.Context, records []*kgo.Record) error {
	if len(records) == 0 {
		return nil
	}
	documents := make([]search.Document, 0, len(records))
	documentRecords := make([]*kgo.Record, 0, len(records))
	for _, record := range records {
		if record == nil {
			return errors.New("index batch contains a nil record")
		}
		if !json.Valid(record.Value) {
			if err := p.deadLetter(ctx, record, errors.New("decode event JSON: invalid JSON")); err != nil {
				return err
			}
			continue
		}
		eventType := recordHeader(record, "event_type")
		if eventType == "" {
			if err := p.deadLetter(ctx, record, errors.New("missing event_type header")); err != nil {
				return err
			}
			continue
		}
		if eventType != transferCompleted {
			p.logger.Debug("unknown event type committed for forward compatibility", "event_type", eventType, "offset", record.Offset)
			continue
		}
		var payload transferPayload
		if err := json.Unmarshal(record.Value, &payload); err != nil {
			if err := p.deadLetter(ctx, record, fmt.Errorf("decode event JSON: %w", err)); err != nil {
				return err
			}
			continue
		}
		if payload.Version != 1 {
			if err := p.deadLetter(ctx, record, fmt.Errorf("unsupported payload version %d", payload.Version)); err != nil {
				return err
			}
			continue
		}
		if err := payload.validate(); err != nil {
			if err := p.deadLetter(ctx, record, err); err != nil {
				return err
			}
			continue
		}
		documents = append(documents, payload.document())
		documentRecords = append(documentRecords, record)
	}

	if len(documents) > 0 {
		results, err := p.indexer.BulkIndex(ctx, documents)
		if err != nil {
			return fmt.Errorf("bulk index transaction batch: %w", err)
		}
		if len(results) != len(documents) {
			return fmt.Errorf("bulk response has %d results for %d documents", len(results), len(documents))
		}
		var permanentFailures []int
		for i, result := range results {
			if result.Status >= 200 && result.Status < 300 {
				continue
			}
			if result.Status == 429 || result.Status >= 500 {
				return fmt.Errorf("transient OpenSearch item failure at batch index %d: status %d: %s", i, result.Status, result.Error)
			}
			if result.Status >= 400 && result.Status < 500 {
				permanentFailures = append(permanentFailures, i)
				continue
			}
			return fmt.Errorf("unexpected OpenSearch item status %d at batch index %d", result.Status, i)
		}
		for _, i := range permanentFailures {
			result := results[i]
			if err := p.deadLetter(ctx, documentRecords[i], fmt.Errorf("permanent OpenSearch item failure: status %d: %s", result.Status, result.Error)); err != nil {
				return err
			}
		}
	}
	if err := p.committer.Commit(ctx, records...); err != nil {
		return fmt.Errorf("commit indexer offsets: %w", err)
	}
	return nil
}

func (p *Processor) deadLetter(ctx context.Context, original *kgo.Record, cause error) error {
	headers := append([]kgo.RecordHeader(nil), original.Headers...)
	headers = append(headers, kgo.RecordHeader{Key: "error", Value: []byte(cause.Error())})
	deadLetter := &kgo.Record{
		Topic:   p.dlqTopic,
		Key:     append([]byte(nil), original.Key...),
		Value:   append([]byte(nil), original.Value...),
		Headers: headers,
	}
	if err := p.dlq.Publish(ctx, deadLetter); err != nil {
		return fmt.Errorf("publish record to DLQ after %v: %w", cause, err)
	}
	p.logger.Warn("transaction event sent to DLQ", "topic", original.Topic, "partition", original.Partition, "offset", original.Offset, "error", cause)
	return nil
}

func recordHeader(record *kgo.Record, name string) string {
	for _, header := range record.Headers {
		if strings.EqualFold(header.Key, name) {
			return string(header.Value)
		}
	}
	return ""
}

type transferPayload struct {
	Version                  int    `json:"version"`
	TransactionID            string `json:"transactionId"`
	UserID                   string `json:"userId"`
	FromAccountID            string `json:"fromAccountId"`
	Reference                string `json:"reference"`
	BeneficiaryName          string `json:"beneficiaryName"`
	BeneficiaryAccountNumber string `json:"beneficiaryAccountNumber"`
	Amount                   string `json:"amount"`
	CreatedAt                string `json:"createdAt"`
}

func (p transferPayload) validate() error {
	if p.TransactionID == "" || p.UserID == "" || p.FromAccountID == "" || p.Reference == "" ||
		p.BeneficiaryName == "" || p.BeneficiaryAccountNumber == "" || p.Amount == "" || p.CreatedAt == "" {
		return errors.New("event payload is missing a required transaction field")
	}
	return nil
}

func (p transferPayload) document() search.Document {
	return search.Document{
		TransactionID:            p.TransactionID,
		UserID:                   p.UserID,
		FromAccountID:            p.FromAccountID,
		Reference:                p.Reference,
		BeneficiaryName:          p.BeneficiaryName,
		BeneficiaryAccountNumber: p.BeneficiaryAccountNumber,
		Amount:                   p.Amount,
		CreatedAt:                p.CreatedAt,
	}
}

// KafkaConsumer polls bounded batches and retries failures without committing offsets.
type KafkaConsumer struct {
	client    *kgo.Client
	processor *Processor
	logger    *slog.Logger
}

// NewKafkaConsumer constructs a consumer for the transaction event topic.
func NewKafkaConsumer(client *kgo.Client, processor *Processor, logger *slog.Logger) *KafkaConsumer {
	if logger == nil {
		logger = slog.Default()
	}
	return &KafkaConsumer{client: client, processor: processor, logger: logger}
}

// Start runs the consumer until cancellation and returns a channel closed on exit.
func (c *KafkaConsumer) Start(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := c.Run(ctx); err != nil {
			c.logger.Error("search indexer stopped", "error", err)
		}
	}()
	return done
}

// Run consumes batches until ctx is cancelled.
func (c *KafkaConsumer) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		fetches := c.client.PollRecords(ctx, batchSize)
		fetchErrors := fetches.Errors()
		for _, fetchErr := range fetchErrors {
			c.logger.Error("Kafka fetch failed", "topic", fetchErr.Topic, "partition", fetchErr.Partition, "error", fetchErr.Err)
		}
		fetched := fetches.Records()
		if len(fetched) == 0 {
			c.client.AllowRebalance()
			if ctx.Err() != nil {
				return nil
			}
			if len(fetchErrors) > 0 {
				timer := time.NewTimer(retryInterval)
				select {
				case <-ctx.Done():
					if !timer.Stop() {
						<-timer.C
					}
					return nil
				case <-timer.C:
				}
			}
			continue
		}
		// Finish this poll's records before allowing a rebalance, so their offsets stay in the assigned generation.
		if err := c.processWithRetry(ctx, fetched); err != nil {
			c.client.AllowRebalance()
			return err
		}
		c.client.AllowRebalance()
	}
	c.client.AllowRebalance()
	return nil
}

func (c *KafkaConsumer) processWithRetry(ctx context.Context, records []*kgo.Record) error {
	backoff := retryInterval
	for ctx.Err() == nil {
		if err := c.processor.Process(ctx, records); err == nil {
			return nil
		} else {
			c.logger.Error("index batch failed; offsets remain uncommitted", "error", err, "record_count", len(records), "retry_in", backoff)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil
		case <-timer.C:
		}
		if backoff < maxRetryBackoff/2 {
			backoff *= 2
		} else {
			backoff = maxRetryBackoff
		}
	}
	return nil
}

// KafkaDLQPublisher publishes invalid or permanently failed records to the DLQ topic.
type KafkaDLQPublisher struct {
	client *kgo.Client
}

// NewKafkaDLQPublisher constructs a Kafka-backed dead-letter publisher.
func NewKafkaDLQPublisher(client *kgo.Client) *KafkaDLQPublisher {
	return &KafkaDLQPublisher{client: client}
}

// Publish waits for Kafka to acknowledge the dead-letter record.
func (p *KafkaDLQPublisher) Publish(ctx context.Context, record *kgo.Record) error {
	if err := p.client.ProduceSync(ctx, record).FirstErr(); err != nil {
		return fmt.Errorf("produce dead-letter record: %w", err)
	}
	return nil
}

// KafkaCommitter synchronously commits offsets for records that are fully handled.
type KafkaCommitter struct {
	client *kgo.Client
}

// NewKafkaCommitter constructs a Kafka offset committer.
func NewKafkaCommitter(client *kgo.Client) *KafkaCommitter {
	return &KafkaCommitter{client: client}
}

// Commit commits the supplied records after their OpenSearch writes or DLQ publishes finish.
func (c *KafkaCommitter) Commit(ctx context.Context, records ...*kgo.Record) error {
	return c.client.CommitRecords(ctx, records...)
}
