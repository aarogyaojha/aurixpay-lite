package indexer

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/search"
	"github.com/twmb/franz-go/pkg/kgo"
)

type fakeBulkIndexer struct {
	documents []search.Document
	results   []search.BulkItemResult
	err       error
}

func (f *fakeBulkIndexer) BulkIndex(_ context.Context, documents []search.Document) ([]search.BulkItemResult, error) {
	f.documents = append(f.documents, documents...)
	return f.results, f.err
}

type fakeDLQPublisher struct {
	records []*kgo.Record
	err     error
}

func (f *fakeDLQPublisher) Publish(_ context.Context, record *kgo.Record) error {
	if f.err != nil {
		return f.err
	}
	f.records = append(f.records, record)
	return nil
}

type fakeCommitter struct {
	records []*kgo.Record
	err     error
}

func (f *fakeCommitter) Commit(_ context.Context, records ...*kgo.Record) error {
	if f.err != nil {
		return f.err
	}
	f.records = append(f.records, records...)
	return nil
}

func TestProcessorIndexesThenCommits(t *testing.T) {
	bulk := &fakeBulkIndexer{results: []search.BulkItemResult{{Status: 201}}}
	dlq := &fakeDLQPublisher{}
	committer := &fakeCommitter{}
	record := validRecord("tx-1")

	if err := newTestProcessor(bulk, dlq, committer).Process(context.Background(), []*kgo.Record{record}); err != nil {
		t.Fatal(err)
	}
	if len(bulk.documents) != 1 || bulk.documents[0].TransactionID != "tx-1" {
		t.Fatalf("indexed documents = %+v, want tx-1", bulk.documents)
	}
	if len(committer.records) != 1 || committer.records[0] != record {
		t.Fatalf("committed records = %v, want original record", committer.records)
	}
	if len(dlq.records) != 0 {
		t.Fatalf("DLQ records = %d, want none", len(dlq.records))
	}
}

func TestProcessorTransientFailureDoesNotCommit(t *testing.T) {
	bulk := &fakeBulkIndexer{err: errors.New("OpenSearch unavailable")}
	dlq := &fakeDLQPublisher{}
	committer := &fakeCommitter{}
	err := newTestProcessor(bulk, dlq, committer).Process(context.Background(), []*kgo.Record{validRecord("tx-1")})
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("process error = %v, want transient bulk error", err)
	}
	if len(committer.records) != 0 || len(dlq.records) != 0 {
		t.Fatalf("commits = %d, DLQ records = %d, want neither", len(committer.records), len(dlq.records))
	}
}

func TestProcessorTransientItemFailuresAreNotCommitted(t *testing.T) {
	for _, status := range []int{429, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			bulk := &fakeBulkIndexer{results: []search.BulkItemResult{{Status: status}}}
			dlq := &fakeDLQPublisher{}
			committer := &fakeCommitter{}
			err := newTestProcessor(bulk, dlq, committer).Process(context.Background(), []*kgo.Record{validRecord("tx-1")})
			if err == nil {
				t.Fatal("expected transient item error")
			}
			if len(committer.records) != 0 || len(dlq.records) != 0 {
				t.Fatalf("commits = %d, DLQ records = %d, want neither", len(committer.records), len(dlq.records))
			}
		})
	}
}

func TestProcessorPermanentItemFailureGoesToDLQThenCommits(t *testing.T) {
	bulk := &fakeBulkIndexer{
		results: []search.BulkItemResult{{Status: 400, Error: `{"type":"mapper_parsing_exception"}`}},
	}
	dlq := &fakeDLQPublisher{}
	committer := &fakeCommitter{}
	record := validRecord("tx-1")

	if err := newTestProcessor(bulk, dlq, committer).Process(context.Background(), []*kgo.Record{record}); err != nil {
		t.Fatal(err)
	}
	if len(dlq.records) != 1 || dlq.records[0].Topic != "transaction-events.dlq" {
		t.Fatalf("DLQ records = %+v, want one record on transaction-events.dlq", dlq.records)
	}
	if !strings.Contains(recordHeader(dlq.records[0], "error"), "400") {
		t.Fatalf("DLQ error header = %q, want status 400", recordHeader(dlq.records[0], "error"))
	}
	if len(committer.records) != 1 {
		t.Fatalf("committed records = %d, want one after DLQ publish", len(committer.records))
	}
}

func TestProcessorMalformedPayloadGoesToDLQ(t *testing.T) {
	bulk := &fakeBulkIndexer{}
	dlq := &fakeDLQPublisher{}
	committer := &fakeCommitter{}
	record := &kgo.Record{
		Topic:   "transaction-events",
		Value:   []byte("not-json"),
		Headers: []kgo.RecordHeader{{Key: "event_type", Value: []byte(transferCompleted)}},
	}

	if err := newTestProcessor(bulk, dlq, committer).Process(context.Background(), []*kgo.Record{record}); err != nil {
		t.Fatal(err)
	}
	if len(dlq.records) != 1 || len(committer.records) != 1 || len(bulk.documents) != 0 {
		t.Fatalf("DLQ=%d commits=%d indexed=%d, want one DLQ and commit only", len(dlq.records), len(committer.records), len(bulk.documents))
	}
}

func TestProcessorUnknownEventIsCommittedWithoutIndexing(t *testing.T) {
	bulk := &fakeBulkIndexer{}
	dlq := &fakeDLQPublisher{}
	committer := &fakeCommitter{}
	record := &kgo.Record{
		Topic:   "transaction-events",
		Value:   []byte(`{"future":true}`),
		Headers: []kgo.RecordHeader{{Key: "event_type", Value: []byte("future.event")}},
	}

	if err := newTestProcessor(bulk, dlq, committer).Process(context.Background(), []*kgo.Record{record}); err != nil {
		t.Fatal(err)
	}
	if len(committer.records) != 1 || len(bulk.documents) != 0 || len(dlq.records) != 0 {
		t.Fatalf("commits=%d indexed=%d DLQ=%d, want commit only", len(committer.records), len(bulk.documents), len(dlq.records))
	}
}

func TestProcessorDuplicateDeliveryUsesSameDocumentID(t *testing.T) {
	bulk := &fakeBulkIndexer{results: []search.BulkItemResult{{Status: 200}}}
	committer := &fakeCommitter{}
	processor := newTestProcessor(bulk, &fakeDLQPublisher{}, committer)
	record := validRecord("tx-repeat")
	for range 2 {
		if err := processor.Process(context.Background(), []*kgo.Record{record}); err != nil {
			t.Fatal(err)
		}
	}
	if len(bulk.documents) != 2 || bulk.documents[0].TransactionID != bulk.documents[1].TransactionID {
		t.Fatalf("documents = %+v, want repeated transaction id for idempotent overwrite", bulk.documents)
	}
}

func TestProcessorDoesNotCommitWhenDLQPublishFails(t *testing.T) {
	dlq := &fakeDLQPublisher{err: errors.New("broker unavailable")}
	committer := &fakeCommitter{}
	record := &kgo.Record{Value: []byte("{")}
	if err := newTestProcessor(&fakeBulkIndexer{}, dlq, committer).Process(context.Background(), []*kgo.Record{record}); err == nil {
		t.Fatal("expected DLQ publish error")
	}
	if len(committer.records) != 0 {
		t.Fatalf("committed records = %d, want none", len(committer.records))
	}
}

func TestProcessorUnsupportedPayloadVersionGoesToDLQ(t *testing.T) {
	dlq := &fakeDLQPublisher{}
	committer := &fakeCommitter{}
	record := validRecord("tx-v2")
	record.Value = []byte(`{"version":2}`)
	if err := newTestProcessor(&fakeBulkIndexer{}, dlq, committer).Process(context.Background(), []*kgo.Record{record}); err != nil {
		t.Fatal(err)
	}
	if len(dlq.records) != 1 || len(committer.records) != 1 {
		t.Fatalf("DLQ=%d commits=%d, want one each", len(dlq.records), len(committer.records))
	}
}

func newTestProcessor(bulk BulkIndexer, dlq DLQPublisher, committer Committer) *Processor {
	return NewProcessor(bulk, dlq, committer, "transaction-events.dlq", nil)
}

func validRecord(transactionID string) *kgo.Record {
	return &kgo.Record{
		Topic: "transaction-events",
		Value: []byte(`{
			"version":1,
			"transactionId":"` + transactionID + `",
			"userId":"user-1",
			"fromAccountId":"account-1",
			"reference":"AX123",
			"beneficiaryName":"Ramesh Adhikari",
			"beneficiaryAccountNumber":"100100200302",
			"amount":"1250.50",
			"createdAt":"2026-12-03T09:00:00Z",
			"status":"completed"
		}`),
		Headers: []kgo.RecordHeader{{Key: "event_type", Value: []byte(transferCompleted)}},
	}
}
