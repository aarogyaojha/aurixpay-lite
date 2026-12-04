package consumer

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/audit"
	"github.com/aarogyaojha/aurixpay-lite/services/notification-service/internal/notification"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/twmb/franz-go/pkg/kgo"
)

type fakeStore struct {
	audits        []audit.Record
	notifications []notification.Record
	seen          map[string]bool
	err           error
}

func (s *fakeStore) Save(_ context.Context, auditRecord audit.Record, notificationRecord notification.Record) error {
	if s.err != nil {
		return s.err
	}
	if s.seen == nil {
		s.seen = make(map[string]bool)
	}
	if s.seen[auditRecord.SourceEventID] {
		return nil
	}
	s.seen[auditRecord.SourceEventID] = true
	s.audits = append(s.audits, auditRecord)
	s.notifications = append(s.notifications, notificationRecord)
	return nil
}

type fakeDLQ struct {
	records []*kgo.Record
	err     error
}

func (d *fakeDLQ) Publish(_ context.Context, record *kgo.Record) error {
	if d.err != nil {
		return d.err
	}
	d.records = append(d.records, record)
	return nil
}

type fakeCommitter struct {
	records []*kgo.Record
}

func (c *fakeCommitter) Commit(_ context.Context, record *kgo.Record) error {
	c.records = append(c.records, record)
	return nil
}

func newTestProcessor(store Store, dlq DLQPublisher, committer Committer) *Processor {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewProcessor(NewHandler(store, dlq, "transaction-events.dlq", logger), committer)
}

func validRecord() *kgo.Record {
	return &kgo.Record{
		Topic: "transaction-events",
		Value: []byte(`{"version":1,"transactionId":"11111111-1111-4111-8111-111111111111","reference":"AX123","userId":"22222222-2222-4222-8222-222222222222","beneficiaryName":"Ramesh Adhikari","amount":"1250.50","currency":"NPR","createdAt":"2026-12-04T10:00:00Z"}`),
		Headers: []kgo.RecordHeader{
			{Key: "event_id", Value: []byte("17")},
			{Key: "event_type", Value: []byte("transfer.completed")},
		},
	}
}

func TestValidEventWritesAuditAndNotification(t *testing.T) {
	store, dlq, committer := &fakeStore{}, &fakeDLQ{}, &fakeCommitter{}
	if err := newTestProcessor(store, dlq, committer).Process(context.Background(), validRecord()); err != nil {
		t.Fatal(err)
	}
	if len(store.audits) != 1 || len(store.notifications) != 1 || len(committer.records) != 1 {
		t.Fatalf("audit=%d notification=%d committed=%d", len(store.audits), len(store.notifications), len(committer.records))
	}
	if store.audits[0].SourceEventID != "account-service:17" || store.notifications[0].Body != "NPR 1250.50 sent to Ramesh Adhikari (ref AX123)" {
		t.Fatalf("unexpected stored event: audit=%+v notification=%+v", store.audits[0], store.notifications[0])
	}
}

func TestDuplicateDeliveryWritesOnePair(t *testing.T) {
	store, dlq, committer := &fakeStore{}, &fakeDLQ{}, &fakeCommitter{}
	processor := newTestProcessor(store, dlq, committer)
	for range 2 {
		if err := processor.Process(context.Background(), validRecord()); err != nil {
			t.Fatal(err)
		}
	}
	if len(store.audits) != 1 || len(store.notifications) != 1 || len(committer.records) != 2 {
		t.Fatalf("audit=%d notification=%d committed=%d", len(store.audits), len(store.notifications), len(committer.records))
	}
}

func TestMalformedJSONIsDeadLetteredAndCommitted(t *testing.T) {
	record := validRecord()
	record.Value = []byte("{")
	record.Headers = nil
	store, dlq, committer := &fakeStore{}, &fakeDLQ{}, &fakeCommitter{}
	if err := newTestProcessor(store, dlq, committer).Process(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	if len(dlq.records) != 1 || len(committer.records) != 1 {
		t.Fatalf("DLQ=%d committed=%d", len(dlq.records), len(committer.records))
	}
	if dlq.records[0].Topic != "transaction-events.dlq" || headerValue(dlq.records[0], "error") == "" {
		t.Fatalf("invalid DLQ record: %+v", dlq.records[0])
	}
}

func TestUnsupportedVersionIsDeadLettered(t *testing.T) {
	record := validRecord()
	record.Value = []byte(strings.Replace(string(record.Value), `"version":1`, `"version":2`, 1))
	store, dlq, committer := &fakeStore{}, &fakeDLQ{}, &fakeCommitter{}
	if err := newTestProcessor(store, dlq, committer).Process(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	if len(dlq.records) != 1 || len(committer.records) != 1 || len(store.audits) != 0 {
		t.Fatalf("DLQ=%d committed=%d audit=%d", len(dlq.records), len(committer.records), len(store.audits))
	}
}

func TestMalformedUUIDIsDeadLettered(t *testing.T) {
	record := validRecord()
	record.Value = []byte(strings.Replace(string(record.Value), "22222222-2222-4222-8222-222222222222", "not-a-uuid", 1))
	store, dlq, committer := &fakeStore{}, &fakeDLQ{}, &fakeCommitter{}
	if err := newTestProcessor(store, dlq, committer).Process(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	if len(dlq.records) != 1 || len(committer.records) != 1 || len(store.audits) != 0 {
		t.Fatalf("DLQ=%d committed=%d audit=%d", len(dlq.records), len(committer.records), len(store.audits))
	}
}

func TestUnknownEventTypeIsCommittedWithoutWriting(t *testing.T) {
	record := &kgo.Record{Headers: []kgo.RecordHeader{{Key: "event_type", Value: []byte("future.event")}}}
	store, dlq, committer := &fakeStore{}, &fakeDLQ{}, &fakeCommitter{}
	if err := newTestProcessor(store, dlq, committer).Process(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	if len(committer.records) != 1 || len(store.audits) != 0 || len(store.notifications) != 0 || len(dlq.records) != 0 {
		t.Fatalf("committed=%d audit=%d notification=%d DLQ=%d", len(committer.records), len(store.audits), len(store.notifications), len(dlq.records))
	}
}

func TestStoreFailureDoesNotCommitOffset(t *testing.T) {
	store, dlq, committer := &fakeStore{err: errors.New("database unavailable")}, &fakeDLQ{}, &fakeCommitter{}
	if err := newTestProcessor(store, dlq, committer).Process(context.Background(), validRecord()); err == nil {
		t.Fatal("expected database error")
	}
	if len(committer.records) != 0 || len(dlq.records) != 0 {
		t.Fatalf("committed=%d DLQ=%d after transient store failure", len(committer.records), len(dlq.records))
	}
}

func TestPermanentStoreErrorIsDeadLetteredAndCommitted(t *testing.T) {
	store := &fakeStore{err: &pgconn.PgError{Code: "23503", Message: "foreign key violation"}}
	dlq, committer := &fakeDLQ{}, &fakeCommitter{}
	if err := newTestProcessor(store, dlq, committer).Process(context.Background(), validRecord()); err != nil {
		t.Fatal(err)
	}
	if len(dlq.records) != 1 || len(committer.records) != 1 {
		t.Fatalf("DLQ=%d committed=%d", len(dlq.records), len(committer.records))
	}
	if headerValue(dlq.records[0], "error") == "" {
		t.Fatal("dead-letter record missing error header")
	}
}

func TestTransientStoreErrorIsNotDeadLetteredOrCommitted(t *testing.T) {
	store := &fakeStore{err: &pgconn.PgError{Code: "40001", Message: "serialization failure"}}
	dlq, committer := &fakeDLQ{}, &fakeCommitter{}
	if err := newTestProcessor(store, dlq, committer).Process(context.Background(), validRecord()); err == nil {
		t.Fatal("expected transient database error")
	}
	if len(dlq.records) != 0 || len(committer.records) != 0 {
		t.Fatalf("DLQ=%d committed=%d", len(dlq.records), len(committer.records))
	}
}

func TestFailedPermanentErrorDLQPublishDoesNotCommit(t *testing.T) {
	store := &fakeStore{err: &pgconn.PgError{Code: "22003", Message: "numeric value out of range"}}
	dlq := &fakeDLQ{err: errors.New("broker unavailable")}
	committer := &fakeCommitter{}
	if err := newTestProcessor(store, dlq, committer).Process(context.Background(), validRecord()); err == nil {
		t.Fatal("expected DLQ publish error")
	}
	if len(committer.records) != 0 {
		t.Fatalf("committed %d records after failed DLQ publish", len(committer.records))
	}
}

func headerValue(record *kgo.Record, name string) string {
	for _, header := range record.Headers {
		if header.Key == name {
			return string(header.Value)
		}
	}
	return ""
}
