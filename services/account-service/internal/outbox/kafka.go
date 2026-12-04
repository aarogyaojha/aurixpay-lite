package outbox

import (
	"context"
	"fmt"

	"github.com/twmb/franz-go/pkg/kgo"
)

// KafkaPublisher synchronously sends events to a Kafka topic.
type KafkaPublisher struct {
	client *kgo.Client
	topic  string
}

// NewKafkaPublisher constructs a publisher for the configured topic.
func NewKafkaPublisher(client *kgo.Client, topic string) *KafkaPublisher {
	return &KafkaPublisher{client: client, topic: topic}
}

// Publish waits for all records to receive the configured broker acknowledgement.
// franz-go's idempotent producer is enabled by default and RequiredAcks is set to all.
func (p *KafkaPublisher) Publish(ctx context.Context, events []Event) error {
	records := make([]*kgo.Record, 0, len(events))
	for _, event := range events {
		key, err := MessageKey(event.Payload)
		if err != nil {
			return fmt.Errorf("event %d: %w", event.ID, err)
		}
		records = append(records, &kgo.Record{
			Topic: p.topic,
			Key:   key,
			Value: event.Payload,
			Headers: []kgo.RecordHeader{
				{Key: "event_id", Value: []byte(EventID(event.ID))},
				{Key: "event_type", Value: EventTypeHeader(event.EventType)},
			},
		})
	}
	results := p.client.ProduceSync(ctx, records...)
	if err := results.FirstErr(); err != nil {
		return fmt.Errorf("produce to %s: %w", p.topic, err)
	}
	return nil
}
