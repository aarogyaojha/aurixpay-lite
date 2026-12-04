package reindex

import (
	"context"
	"testing"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/search"
)

type fakeSource struct {
	documents []search.Document
	cursors   []string
}

func (s *fakeSource) FetchAfter(_ context.Context, afterID string, limit int) ([]search.Document, error) {
	s.cursors = append(s.cursors, afterID)
	start := 0
	for start < len(s.documents) && s.documents[start].TransactionID <= afterID {
		start++
	}
	end := start + limit
	if end > len(s.documents) {
		end = len(s.documents)
	}
	return append([]search.Document(nil), s.documents[start:end]...), nil
}

type fakeSink struct {
	ensureCalls int
	batches     [][]search.Document
	documents   map[string]search.Document
}

func (s *fakeSink) EnsureIndex(context.Context) error {
	s.ensureCalls++
	return nil
}

func (s *fakeSink) BulkIndex(_ context.Context, documents []search.Document) ([]search.BulkItemResult, error) {
	batch := append([]search.Document(nil), documents...)
	s.batches = append(s.batches, batch)
	if s.documents == nil {
		s.documents = make(map[string]search.Document)
	}
	results := make([]search.BulkItemResult, len(documents))
	for i, document := range documents {
		s.documents[document.TransactionID] = document
		results[i] = search.BulkItemResult{Status: 201}
	}
	return results, nil
}

func TestRunUsesKeysetBatchesAndIsIdempotent(t *testing.T) {
	source := &fakeSource{documents: []search.Document{
		{TransactionID: "tx-001", Amount: "10.00"},
		{TransactionID: "tx-002", Amount: "20.00"},
		{TransactionID: "tx-003", Amount: "30.00"},
	}}
	sink := &fakeSink{}
	for range 2 {
		if err := Run(context.Background(), source, sink, 2); err != nil {
			t.Fatal(err)
		}
	}
	if sink.ensureCalls != 2 {
		t.Fatalf("EnsureIndex calls = %d, want one per run", sink.ensureCalls)
	}
	if len(sink.batches) != 4 {
		t.Fatalf("bulk batches = %d, want two batches per run", len(sink.batches))
	}
	if got := []string{source.cursors[0], source.cursors[1], source.cursors[2], source.cursors[3]}; got[0] != "" || got[1] != "tx-002" || got[2] != "" || got[3] != "tx-002" {
		t.Fatalf("fetch cursors = %v, want keyset cursor after tx-002 for each run", got)
	}
	if len(sink.documents) != 3 || sink.documents["tx-003"].Amount != "30.00" {
		t.Fatalf("indexed documents = %v, want three unique documents after rerun", sink.documents)
	}
}
