package search

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestIndexMappingDefinition(t *testing.T) {
	body, err := json.Marshal(indexDefinition())
	if err != nil {
		t.Fatal(err)
	}
	var definition map[string]any
	if err := json.Unmarshal(body, &definition); err != nil {
		t.Fatal(err)
	}
	mappings := definition["mappings"].(map[string]any)
	if mappings["dynamic"] != "strict" {
		t.Fatalf("mapping dynamic = %v, want strict", mappings["dynamic"])
	}
	properties := mappings["properties"].(map[string]any)
	required := map[string]string{
		"transactionId":            "keyword",
		"userId":                   "keyword",
		"fromAccountId":            "keyword",
		"reference":                "keyword",
		"beneficiaryName":          "text",
		"beneficiaryAccountNumber": "keyword",
		"amount":                   "scaled_float",
		"createdAt":                "date",
	}
	if len(properties) != len(required) {
		t.Fatalf("mapping has %d properties, want exactly %d", len(properties), len(required))
	}
	for name, wantType := range required {
		field, ok := properties[name].(map[string]any)
		if !ok || field["type"] != wantType {
			t.Errorf("%s mapping = %v, want type %q", name, properties[name], wantType)
		}
	}
	if _, hasStatus := properties["status"]; hasStatus {
		t.Fatal("status must not be indexed")
	}
	beneficiaryName := properties["beneficiaryName"].(map[string]any)
	keyword := beneficiaryName["fields"].(map[string]any)["keyword"].(map[string]any)
	if keyword["type"] != "keyword" {
		t.Fatalf("beneficiaryName.keyword type = %v, want keyword", keyword["type"])
	}
	amount := properties["amount"].(map[string]any)
	if amount["scaling_factor"] != float64(100) {
		t.Fatalf("amount scaling_factor = %v, want 100", amount["scaling_factor"])
	}
	settings := definition["settings"].(map[string]any)
	if settings["number_of_shards"] != float64(1) || settings["number_of_replicas"] != float64(0) {
		t.Fatalf("index settings = %v, want one shard and zero replicas", settings)
	}
}

func TestEnsureIndexCreatesOnceAndIsIdempotent(t *testing.T) {
	var headCalls, putCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			if headCalls.Add(1) == 1 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodPut:
			putCalls.Add(1)
			w.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected request method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "transactions-v1")
	if err != nil {
		t.Fatal(err)
	}
	if client.httpClient.Timeout <= 0 {
		t.Fatal("HTTP client must have an explicit timeout")
	}
	for range 2 {
		if err := client.EnsureIndex(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := putCalls.Load(); got != 1 {
		t.Fatalf("index PUT calls = %d, want 1", got)
	}
}

func TestBulkIndexUsesTransactionIDAndKeepsAmountString(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/_bulk" {
			t.Errorf("request = %s %s, want POST /_bulk", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "application/x-ndjson" {
			t.Errorf("Content-Type = %q, want application/x-ndjson", got)
		}
		scanner := bufio.NewScanner(r.Body)
		if !scanner.Scan() {
			t.Error("missing bulk metadata")
			return
		}
		var metadata map[string]map[string]string
		if err := json.Unmarshal(scanner.Bytes(), &metadata); err != nil {
			t.Errorf("decode metadata: %v", err)
			return
		}
		if metadata["index"]["_index"] != "transactions-v1" || metadata["index"]["_id"] != "tx-42" {
			t.Errorf("metadata = %v, want index transactions-v1 and id tx-42", metadata)
		}
		if !scanner.Scan() {
			t.Error("missing bulk document")
			return
		}
		var document map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &document); err != nil {
			t.Errorf("decode document: %v", err)
			return
		}
		if amount, ok := document["amount"].(string); !ok || amount != "1250.50" {
			t.Errorf("amount = %#v, want decimal string", document["amount"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"errors":false,"items":[{"index":{"status":201}}]}`)
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "transactions-v1")
	if err != nil {
		t.Fatal(err)
	}
	results, err := client.BulkIndex(context.Background(), []Document{{
		TransactionID: "tx-42",
		UserID:        "user-7",
		Amount:        "1250.50",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Status != http.StatusCreated {
		t.Fatalf("bulk result = %+v, want one created item", results)
	}
}

func TestNewClientRejectsInvalidIndexAndURL(t *testing.T) {
	for _, test := range []struct {
		name, baseURL, index string
	}{
		{name: "non-http URL", baseURL: "https://opensearch:9200", index: "transactions-v1"},
		{name: "path in URL", baseURL: "http://opensearch:9200/prefix", index: "transactions-v1"},
		{name: "invalid index", baseURL: "http://opensearch:9200", index: "Transactions-v1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewClient(test.baseURL, test.index); err == nil {
				t.Fatal("expected invalid configuration error")
			}
		})
	}
}

func TestBulkRequestErrorIsReturned(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = fmt.Fprint(w, "unavailable")
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "transactions-v1")
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.BulkIndex(context.Background(), []Document{{TransactionID: "tx-1"}})
	if err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("bulk error = %v, want HTTP 503", err)
	}
}
