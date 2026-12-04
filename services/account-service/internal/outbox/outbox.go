// Package outbox relays committed account-service events to Kafka.
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"
)

const maxBackoff = 30 * time.Second

// ErrPublishTimeout indicates that the broker publish exceeded the relay deadline.
var ErrPublishTimeout = errors.New("outbox publish timed out")

// Event is one durable event selected from the account-service outbox.
type Event struct {
	// ID is the monotonically assigned outbox row identifier.
	ID int64
	// EventType identifies the domain event.
	EventType string
	// Payload contains the original JSON event body.
	Payload []byte
}

// Tx provides outbox operations within one database transaction.
type Tx interface {
	// Unpublished locks and returns the oldest pending rows up to limit.
	Unpublished(ctx context.Context, limit int) ([]Event, error)
	// MarkPublished sets published timestamps for exactly the supplied row ids.
	MarkPublished(ctx context.Context, ids []int64, publishedAt time.Time) error
}

// OutboxStore runs a callback in one transaction, committing only on success.
type OutboxStore interface {
	// WithinTx commits database changes only when fn returns nil.
	WithinTx(ctx context.Context, fn func(Tx) error) error
}

// Publisher synchronously publishes a batch, returning only after Kafka acknowledges it.
type Publisher interface {
	// Publish returns only after every record is acknowledged or a failure occurs.
	Publish(ctx context.Context, events []Event) error
}

// Relay polls an outbox and publishes rows to Kafka with at-least-once delivery.
type Relay struct {
	store          OutboxStore
	publisher      Publisher
	logger         *slog.Logger
	interval       time.Duration
	batchSize      int
	publishTimeout time.Duration
	startOnce      sync.Once
	done           chan struct{}
	pendingMu      sync.Mutex
	pending        chan struct{}
}

// NewRelay constructs a relay using the configured polling interval and batch size.
func NewRelay(store OutboxStore, publisher Publisher, logger *slog.Logger, interval time.Duration, batchSize int, publishTimeout time.Duration) (*Relay, error) {
	if store == nil || publisher == nil {
		return nil, errors.New("outbox store and publisher are required")
	}
	if interval <= 0 {
		return nil, errors.New("outbox poll interval must be positive")
	}
	if batchSize <= 0 {
		return nil, errors.New("outbox batch size must be positive")
	}
	if publishTimeout <= 0 {
		return nil, errors.New("outbox publish timeout must be positive")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Relay{
		store:          store,
		publisher:      publisher,
		logger:         logger,
		interval:       interval,
		batchSize:      batchSize,
		publishTimeout: publishTimeout,
		done:           make(chan struct{}),
	}, nil
}

// Start runs polling until ctx is cancelled and returns a channel closed on exit.
func (r *Relay) Start(ctx context.Context) <-chan struct{} {
	r.startOnce.Do(func() {
		go func() {
			defer close(r.done)
			r.run(ctx)
		}()
	})
	return r.done
}

func (r *Relay) run(ctx context.Context) {
	backoff := r.interval
	for ctx.Err() == nil {
		err := r.cycle(ctx)
		if ctx.Err() != nil {
			return
		}
		delay := r.interval
		if err != nil {
			r.logger.Error("outbox relay cycle failed", "error", err, "retry_in", backoff)
			delay = backoff
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		} else {
			backoff = r.interval
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
		}
	}
}

func (r *Relay) cycle(ctx context.Context) error {
	if r.hasPendingPublish() {
		return errors.New("previous publish still pending")
	}
	return r.store.WithinTx(ctx, func(tx Tx) error {
		events, err := tx.Unpublished(ctx, r.batchSize)
		if err != nil {
			return fmt.Errorf("select unpublished events: %w", err)
		}
		if len(events) == 0 {
			return nil
		}
		err = r.publish(ctx, events)
		if err != nil {
			return fmt.Errorf("publish events: %w", err)
		}
		ids := make([]int64, len(events))
		for i, event := range events {
			ids[i] = event.ID
		}
		if err := tx.MarkPublished(ctx, ids, time.Now().UTC()); err != nil {
			return fmt.Errorf("mark events published: %w", err)
		}
		return nil
	})
}

func (r *Relay) hasPendingPublish() bool {
	r.pendingMu.Lock()
	defer r.pendingMu.Unlock()
	return r.pending != nil
}

func (r *Relay) publish(ctx context.Context, events []Event) error {
	result := make(chan error, 1)
	pending := make(chan struct{})

	r.pendingMu.Lock()
	if r.pending != nil {
		r.pendingMu.Unlock()
		return errors.New("previous publish still pending")
	}
	r.pending = pending
	r.pendingMu.Unlock()

	timer := time.NewTimer(r.publishTimeout)
	defer timer.Stop()
	go func() {
		err := r.publisher.Publish(ctx, events)
		r.pendingMu.Lock()
		if r.pending == pending {
			r.pending = nil
		}
		close(pending)
		r.pendingMu.Unlock()
		result <- err
	}()

	// Enforce the deadline outside Publisher.Publish because the Kafka client may
	// not return when its context expires; the transaction must still stay bounded.
	select {
	case err := <-result:
		return err
	case <-timer.C:
		// A publish may finish after rollback and already have reached Kafka. The
		// next cycle republishes that one batch, so consumers must be idempotent.
		return fmt.Errorf("%w after %s", ErrPublishTimeout, r.publishTimeout)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// MessageKey extracts fromAccountId from the JSON payload for per-account ordering.
func MessageKey(payload []byte) ([]byte, error) {
	var key struct {
		FromAccountID string `json:"fromAccountId"`
	}
	if err := json.Unmarshal(payload, &key); err != nil {
		return nil, fmt.Errorf("decode event payload: %w", err)
	}
	if key.FromAccountID == "" {
		return nil, errors.New("event payload is missing fromAccountId")
	}
	return []byte(key.FromAccountID), nil
}

// EventID formats a database outbox id for the Kafka event_id header.
func EventID(id int64) string {
	return strconv.FormatInt(id, 10)
}

// EventTypeHeader returns the event_type header value for a published record.
func EventTypeHeader(eventType string) []byte {
	return []byte(eventType)
}
