// Package consumer processes Kafka events and commits offsets after durable handling.
package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/audit"
	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/notification"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	transferCompleted = "transfer.completed"
	notificationType  = "transfer.completed"
	title             = "Transfer completed"
	maxRetryBackoff   = 30 * time.Second
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// DLQPublisher sends records that cannot be processed to the dead-letter topic.
type DLQPublisher interface {
	// Publish sends the original record with a diagnostic error header.
	Publish(ctx context.Context, record *kgo.Record) error
}

// Committer synchronously commits a successfully handled Kafka record.
type Committer interface {
	// Commit waits for the broker to persist the record's offset.
	Commit(ctx context.Context, record *kgo.Record) error
}

// Handler validates and persists supported events or routes poison records to the DLQ.
type Handler struct {
	store    Store
	dlq      DLQPublisher
	dlqTopic string
	logger   *slog.Logger
}

// NewHandler constructs the event handler.
func NewHandler(store Store, dlq DLQPublisher, dlqTopic string, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{store: store, dlq: dlq, dlqTopic: dlqTopic, logger: logger}
}

// Handle writes supported events, ignores unknown types, and dead-letters invalid records.
func (h *Handler) Handle(ctx context.Context, record *kgo.Record) error {
	eventType := recordHeader(record, "event_type")
	if eventType == "" {
		if !json.Valid(record.Value) {
			return h.deadLetter(ctx, record, errors.New("decode event JSON: invalid JSON"))
		}
		return h.deadLetter(ctx, record, errors.New("missing event_type header"))
	}
	if eventType != transferCompleted {
		h.logger.Debug("unknown event type committed for forward compatibility", "event_type", eventType, "offset", record.Offset)
		return nil
	}
	eventID := recordHeader(record, "event_id")
	parsedEventID, err := strconv.ParseInt(eventID, 10, 64)
	if err != nil || parsedEventID <= 0 {
		return h.deadLetter(ctx, record, errors.New("event_id header must be a positive outbox id"))
	}
	var payload transferPayload
	if err := json.Unmarshal(record.Value, &payload); err != nil {
		return h.deadLetter(ctx, record, fmt.Errorf("decode event JSON: %w", err))
	}
	if payload.Version != 1 {
		return h.deadLetter(ctx, record, fmt.Errorf("unsupported payload version %d", payload.Version))
	}
	if err := payload.validate(); err != nil {
		return h.deadLetter(ctx, record, err)
	}
	occurredAt, err := time.Parse(time.RFC3339, payload.CreatedAt)
	if err != nil {
		return h.deadLetter(ctx, record, fmt.Errorf("parse createdAt: %w", err))
	}
	sourceEventID := "account-service:" + strconv.FormatInt(parsedEventID, 10)
	auditRecord := audit.Record{
		SourceEventID: sourceEventID,
		EventType:     eventType,
		ActorUserID:   payload.UserID,
		EntityType:    "transaction",
		EntityID:      payload.TransactionID,
		Payload:       append([]byte(nil), record.Value...),
		OccurredAt:    occurredAt.UTC(),
	}
	notificationRecord := notification.Record{
		SourceEventID: sourceEventID,
		UserID:        payload.UserID,
		Type:          notificationType,
		Title:         title,
		Body:          notification.FormatTransferBody(payload.Amount, payload.Currency, payload.BeneficiaryName, payload.Reference),
	}
	if err := h.store.Save(ctx, auditRecord, notificationRecord); err != nil {
		if isPermanentDatabaseError(err) {
			return h.deadLetter(ctx, record, fmt.Errorf("permanent database error: %w", err))
		}
		return fmt.Errorf("save event %s: %w", sourceEventID, err)
	}
	return nil
}

func isPermanentDatabaseError(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || len(pgErr.Code) < 2 {
		return false
	}
	return strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23")
}

type transferPayload struct {
	Version         int    `json:"version"`
	TransactionID   string `json:"transactionId"`
	Reference       string `json:"reference"`
	UserID          string `json:"userId"`
	BeneficiaryName string `json:"beneficiaryName"`
	Amount          string `json:"amount"`
	Currency        string `json:"currency"`
	CreatedAt       string `json:"createdAt"`
}

func (p transferPayload) validate() error {
	if p.TransactionID == "" || p.Reference == "" || p.UserID == "" ||
		p.BeneficiaryName == "" || p.Amount == "" || p.Currency == "" || p.CreatedAt == "" {
		return errors.New("event payload is missing a required field")
	}
	if !uuidPattern.MatchString(p.TransactionID) || !uuidPattern.MatchString(p.UserID) {
		return errors.New("transactionId and userId must be UUIDs")
	}
	amountParts := strings.Split(p.Amount, ".")
	if len(amountParts) != 2 || len(amountParts[1]) != 2 {
		return errors.New("amount must be a positive decimal string with two fractional digits")
	}
	major, err := strconv.ParseInt(amountParts[0], 10, 64)
	if err != nil || major < 0 || (len(amountParts[0]) > 1 && amountParts[0][0] == '0') || major > 1_000_000 {
		return errors.New("amount must be a positive decimal string within transfer limits")
	}
	if amountParts[1][0] < '0' || amountParts[1][0] > '9' || amountParts[1][1] < '0' || amountParts[1][1] > '9' {
		return errors.New("amount must be a positive decimal string with two fractional digits")
	}
	minor, _ := strconv.Atoi(amountParts[1])
	if major == 0 && minor == 0 {
		return errors.New("amount must be greater than zero")
	}
	if major == 1_000_000 && minor != 0 {
		return errors.New("amount exceeds transfer limits")
	}
	return nil
}

func (h *Handler) deadLetter(ctx context.Context, original *kgo.Record, cause error) error {
	headers := append([]kgo.RecordHeader(nil), original.Headers...)
	headers = append(headers, kgo.RecordHeader{Key: "error", Value: []byte(cause.Error())})
	deadLetter := &kgo.Record{
		Topic:   h.dlqTopic,
		Key:     append([]byte(nil), original.Key...),
		Value:   append([]byte(nil), original.Value...),
		Headers: headers,
	}
	if err := h.dlq.Publish(ctx, deadLetter); err != nil {
		return fmt.Errorf("publish invalid record to DLQ after %v: %w", cause, err)
	}
	h.logger.Warn("invalid event sent to DLQ", "topic", original.Topic, "partition", original.Partition, "offset", original.Offset, "error", cause)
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

// Processor commits a record only after its handler has completed successfully.
type Processor struct {
	handler   *Handler
	committer Committer
}

// NewProcessor constructs the ordered handle-then-commit processor.
func NewProcessor(handler *Handler, committer Committer) *Processor {
	return &Processor{handler: handler, committer: committer}
}

// Process handles a record and synchronously commits its offset only after success.
func (p *Processor) Process(ctx context.Context, record *kgo.Record) error {
	if err := p.handler.Handle(ctx, record); err != nil {
		return err
	}
	if err := p.committer.Commit(ctx, record); err != nil {
		return fmt.Errorf("commit Kafka offset: %w", err)
	}
	return nil
}

// KafkaDLQPublisher publishes a failed record synchronously to a configured DLQ topic.
type KafkaDLQPublisher struct {
	client *kgo.Client
}

// NewKafkaDLQPublisher constructs the Kafka dead-letter publisher.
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

// KafkaCommitter synchronously commits processed Kafka record offsets.
type KafkaCommitter struct {
	client *kgo.Client
}

// NewKafkaCommitter constructs a Kafka offset committer.
func NewKafkaCommitter(client *kgo.Client) *KafkaCommitter {
	return &KafkaCommitter{client: client}
}

// Commit commits the supplied record's offset synchronously.
func (c *KafkaCommitter) Commit(ctx context.Context, record *kgo.Record) error {
	return c.client.CommitRecords(ctx, record)
}

// KafkaConsumer polls the configured topic and retries transient processing failures.
type KafkaConsumer struct {
	client    *kgo.Client
	processor *Processor
	logger    *slog.Logger
}

// NewKafkaConsumer constructs the consumer loop.
func NewKafkaConsumer(client *kgo.Client, processor *Processor, logger *slog.Logger) *KafkaConsumer {
	if logger == nil {
		logger = slog.Default()
	}
	return &KafkaConsumer{client: client, processor: processor, logger: logger}
}

// Run polls Kafka until ctx is cancelled, retrying failures without committing offsets.
func (c *KafkaConsumer) Run(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return nil
		}
		fetches := c.client.PollFetches(ctx)
		fetchErrors := fetches.Errors()
		for _, fetchErr := range fetchErrors {
			c.logger.Error("Kafka fetch failed", "topic", fetchErr.Topic, "partition", fetchErr.Partition, "error", fetchErr.Err)
		}
		for _, record := range fetches.Records() {
			backoff := 500 * time.Millisecond
			for ctx.Err() == nil {
				if err := c.processor.Process(ctx, record); err == nil {
					break
				} else {
					c.logger.Error("event processing failed; offset remains uncommitted", "topic", record.Topic, "partition", record.Partition, "offset", record.Offset, "error", err, "retry_in", backoff)
				}
				timer := time.NewTimer(backoff)
				select {
				case <-ctx.Done():
					if !timer.Stop() {
						<-timer.C
					}
				case <-timer.C:
				}
				if backoff < maxRetryBackoff/2 {
					backoff *= 2
				} else {
					backoff = maxRetryBackoff
				}
			}
			if ctx.Err() != nil {
				c.client.AllowRebalance()
				return nil
			}
		}
		c.client.AllowRebalance()
		if len(fetchErrors) > 0 && len(fetches.Records()) == 0 {
			timer := time.NewTimer(500 * time.Millisecond)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return nil
			case <-timer.C:
			}
		}
	}
}
