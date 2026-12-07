package txsearch

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/transaction"
)

type fakeIndexSearcher struct {
	hits  IndexHits
	err   error
	delay time.Duration
	calls int
}

func (f *fakeIndexSearcher) Search(ctx context.Context, _ []byte) (IndexHits, error) {
	f.calls++
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return IndexHits{}, ctx.Err()
		}
	}
	if f.err != nil {
		return IndexHits{}, f.err
	}
	return f.hits, nil
}

type fakeHydrator struct {
	rows  []transaction.Transaction
	err   error
	calls int
}

func (f *fakeHydrator) HydrateByIDs(_ context.Context, _ string, _ []string) ([]transaction.Transaction, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.rows, nil
}

type fakeFallbackSearcher struct {
	page        *transaction.HistoryPage
	err         error
	calls       int
	lastAmount  *int64
	lastQuery   string
	lastUserID  string
	lastPage    int
	lastSize    int
}

func (f *fakeFallbackSearcher) SearchByUser(
	_ context.Context,
	userID, q string,
	amountPaisa *int64,
	page, pageSize int,
) (*transaction.HistoryPage, error) {
	f.calls++
	f.lastUserID = userID
	f.lastQuery = q
	f.lastAmount = amountPaisa
	f.lastPage = page
	f.lastSize = pageSize
	if f.err != nil {
		return nil, f.err
	}
	return f.page, nil
}

func TestBuildSearchBody(t *testing.T) {
	tests := []struct {
		name           string
		userID         string
		q              string
		page           int
		pageSize       int
		expectAmount   string
		expectRefUpper string
	}{
		{
			name:           "beneficiary name",
			userID:         "user-1",
			q:              "Ramesh",
			page:           1,
			pageSize:       10,
			expectRefUpper: "RAMESH",
		},
		{
			name:           "reference lowercase",
			userID:         "user-1",
			q:              "ax20260101",
			page:           2,
			pageSize:       25,
			expectRefUpper: "AX20260101",
		},
		{
			name:           "numeric amount",
			userID:         "user-1",
			q:              "1500.5",
			page:           1,
			pageSize:       10,
			expectAmount:   "1500.50",
			expectRefUpper: "1500.5",
		},
		{
			name:           "injection string stays JSON string value",
			userID:         "user-1",
			q:              ` " OR 1=1 {"`,
			page:           1,
			pageSize:       10,
			expectRefUpper: ` " OR 1=1 {"`,
		},
		{
			name:           "newlines stay JSON string value",
			userID:         "user-1",
			q:              "line1\nline2\r\nline3",
			page:           1,
			pageSize:       10,
			expectRefUpper: "LINE1\nLINE2\r\nLINE3",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := BuildSearchBody(tc.userID, tc.q, tc.page, tc.pageSize)
			if err != nil {
				t.Fatalf("BuildSearchBody returned error: %v", err)
			}

			if strings.Contains(string(raw), "query_string") {
				t.Fatalf("query_string must never be used: %s", string(raw))
			}

			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("unmarshal search body: %v", err)
			}

			if int(doc["from"].(float64)) != (tc.page-1)*tc.pageSize {
				t.Fatalf("unexpected from: %v", doc["from"])
			}
			if int(doc["size"].(float64)) != tc.pageSize {
				t.Fatalf("unexpected size: %v", doc["size"])
			}
			if doc["track_total_hits"] != true {
				t.Fatalf("expected track_total_hits=true, got %v", doc["track_total_hits"])
			}

			queryObj := doc["query"].(map[string]any)
			boolObj := queryObj["bool"].(map[string]any)

			filterSlice := boolObj["filter"].([]any)
			if len(filterSlice) != 1 {
				t.Fatalf("expected 1 filter clause, got %d", len(filterSlice))
			}
			filterTerm := filterSlice[0].(map[string]any)["term"].(map[string]any)
			if filterTerm["userId"] != tc.userID {
				t.Fatalf("expected userId filter %q, got %v", tc.userID, filterTerm["userId"])
			}

			if int(boolObj["minimum_should_match"].(float64)) != 1 {
				t.Fatalf("expected minimum_should_match=1, got %v", boolObj["minimum_should_match"])
			}

			shouldSlice := boolObj["should"].([]any)
			expectedShouldLen := 3
			if tc.expectAmount != "" {
				expectedShouldLen = 4
			}
			if len(shouldSlice) != expectedShouldLen {
				t.Fatalf("expected %d should clauses, got %d", expectedShouldLen, len(shouldSlice))
			}

			phraseClause := shouldSlice[0].(map[string]any)["match_phrase_prefix"].(map[string]any)["beneficiaryName"].(map[string]any)
			if phraseClause["query"] != tc.q {
				t.Fatalf("expected beneficiaryName query %q, got %v", tc.q, phraseClause["query"])
			}
			if int(phraseClause["max_expansions"].(float64)) != 50 {
				t.Fatalf("expected max_expansions=50, got %v", phraseClause["max_expansions"])
			}

			termRef := shouldSlice[1].(map[string]any)["term"].(map[string]any)
			if termRef["reference"] != tc.expectRefUpper {
				t.Fatalf("expected term reference %q, got %v", tc.expectRefUpper, termRef["reference"])
			}

			prefixRef := shouldSlice[2].(map[string]any)["prefix"].(map[string]any)
			if prefixRef["reference"] != tc.expectRefUpper {
				t.Fatalf("expected prefix reference %q, got %v", tc.expectRefUpper, prefixRef["reference"])
			}

			if tc.expectAmount != "" {
				termAmount := shouldSlice[3].(map[string]any)["term"].(map[string]any)
				if termAmount["amount"] != tc.expectAmount {
					t.Fatalf("expected decimal amount %q, got %v", tc.expectAmount, termAmount["amount"])
				}
			}
		})
	}
}

func TestSearchServiceValidation(t *testing.T) {
	svc := NewService(
		&fakeIndexSearcher{},
		&fakeHydrator{},
		&fakeFallbackSearcher{},
		2*time.Second,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)

	over100 := strings.Repeat("a", 101)
	if _, err := svc.Search(context.Background(), "user-1", over100, 1, 10); !errors.Is(err, ErrQueryTooLong) {
		t.Fatalf("expected ErrQueryTooLong, got %v", err)
	}

	if _, err := svc.Search(context.Background(), "user-1", "Ramesh", 201, 50); !errors.Is(err, ErrWindowExceeded) {
		t.Fatalf("expected ErrWindowExceeded, got %v", err)
	}
}

func TestSearchServiceOrderPreservedAndForeignIDsDropped(t *testing.T) {
	idx := &fakeIndexSearcher{
		hits: IndexHits{
			IDs:   []string{"tx-2", "tx-foreign", "tx-1"},
			Total: 3,
		},
	}
	hyd := &fakeHydrator{
		rows: []transaction.Transaction{
			{ID: "tx-1", Reference: "AX1"},
			{ID: "tx-2", Reference: "AX2"},
		},
	}
	fb := &fakeFallbackSearcher{}

	svc := NewService(idx, hyd, fb, 2*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	res, err := svc.Search(context.Background(), "user-1", "Ramesh", 1, 10)
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if res.Backend != BackendOpenSearch {
		t.Fatalf("expected backend %q, got %q", BackendOpenSearch, res.Backend)
	}
	if fb.calls != 0 {
		t.Fatalf("expected 0 fallback calls, got %d", fb.calls)
	}
	if len(res.Page.Items) != 2 {
		t.Fatalf("expected 2 hydrated items, got %d", len(res.Page.Items))
	}
	if res.Page.Items[0].ID != "tx-2" || res.Page.Items[1].ID != "tx-1" {
		t.Fatalf("expected OpenSearch order [tx-2, tx-1], got [%s, %s]", res.Page.Items[0].ID, res.Page.Items[1].ID)
	}
}

func TestSearchServiceEmptyResult(t *testing.T) {
	idx := &fakeIndexSearcher{
		hits: IndexHits{IDs: nil, Total: 0},
	}
	hyd := &fakeHydrator{}
	fb := &fakeFallbackSearcher{}

	svc := NewService(idx, hyd, fb, 2*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	res, err := svc.Search(context.Background(), "user-1", "Nobody", 1, 10)
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if res.Backend != BackendOpenSearch {
		t.Fatalf("expected backend %q, got %q", BackendOpenSearch, res.Backend)
	}
	if hyd.calls != 0 {
		t.Fatalf("expected 0 hydrator calls on empty hits, got %d", hyd.calls)
	}
	if len(res.Page.Items) != 0 || res.Page.Total != 0 {
		t.Fatalf("expected empty page, got %+v", res.Page)
	}
}

func TestSearchServiceFallbackOnErrorAndTimeout(t *testing.T) {
	t.Run("opensearch error falls back to postgres", func(t *testing.T) {
		idx := &fakeIndexSearcher{err: errors.New("connection refused")}
		fb := &fakeFallbackSearcher{
			page: &transaction.HistoryPage{
				Items:    []transaction.Transaction{{ID: "tx-pg"}},
				Page:     1,
				PageSize: 10,
				Total:    1,
			},
		}
		svc := NewService(idx, &fakeHydrator{}, fb, 2*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
		res, err := svc.Search(context.Background(), "user-1", "250.00", 1, 10)
		if err != nil {
			t.Fatalf("Search returned error: %v", err)
		}
		if res.Backend != BackendPostgres {
			t.Fatalf("expected backend %q, got %q", BackendPostgres, res.Backend)
		}
		if fb.calls != 1 {
			t.Fatalf("expected 1 fallback call, got %d", fb.calls)
		}
		if fb.lastAmount == nil || *fb.lastAmount != 25000 {
			t.Fatalf("expected parsed amount 25000, got %v", fb.lastAmount)
		}
	})

	t.Run("opensearch timeout falls back to postgres", func(t *testing.T) {
		idx := &fakeIndexSearcher{delay: 200 * time.Millisecond}
		fb := &fakeFallbackSearcher{
			page: &transaction.HistoryPage{
				Items:    []transaction.Transaction{},
				Page:     1,
				PageSize: 10,
				Total:    0,
			},
		}
		svc := NewService(idx, &fakeHydrator{}, fb, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
		res, err := svc.Search(context.Background(), "user-1", "Ramesh", 1, 10)
		if err != nil {
			t.Fatalf("Search returned error: %v", err)
		}
		if res.Backend != BackendPostgres {
			t.Fatalf("expected backend %q, got %q", BackendPostgres, res.Backend)
		}
		if fb.calls != 1 {
			t.Fatalf("expected 1 fallback call, got %d", fb.calls)
		}
		if fb.lastAmount != nil {
			t.Fatalf("expected nil amount for non-numeric query, got %v", fb.lastAmount)
		}
	})
}

func TestEscapeLike(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "Ramesh", want: "Ramesh"},
		{in: `100%_test\path`, want: `100\%\_test\\path`},
		{in: `\%_`, want: `\\\%\_`},
	}

	for _, tc := range tests {
		if got := EscapeLike(tc.in); got != tc.want {
			t.Fatalf("EscapeLike(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
