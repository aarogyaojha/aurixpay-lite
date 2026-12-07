// Package search provides the account-service OpenSearch index client.
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const requestTimeout = 5 * time.Second

// Document contains the immutable transaction fields stored in OpenSearch.
type Document struct {
	// TransactionID is also used as the OpenSearch document id.
	TransactionID string `json:"transactionId"`
	// UserID identifies the account owner.
	UserID string `json:"userId"`
	// FromAccountID identifies the sending account.
	FromAccountID string `json:"fromAccountId"`
	// Reference is the public transfer reference.
	Reference string `json:"reference"`
	// BeneficiaryName is the recipient name captured at transfer time.
	BeneficiaryName string `json:"beneficiaryName"`
	// BeneficiaryAccountNumber is the recipient account captured at transfer time.
	BeneficiaryAccountNumber string `json:"beneficiaryAccountNumber"`
	// Amount preserves the original decimal representation.
	Amount string `json:"amount"`
	// CreatedAt is the transaction creation timestamp.
	CreatedAt string `json:"createdAt"`
}

// BulkItemResult describes one item in an OpenSearch bulk response.
type BulkItemResult struct {
	// Status is the HTTP-like result status for the indexed document.
	Status int
	// Error contains the raw JSON diagnostic when the item failed.
	Error string
}

// SearchResult holds document ids and total hit count returned by OpenSearch.
type SearchResult struct {
	// IDs contains the matched transaction document ids in OpenSearch order.
	IDs []string
	// Total is the total number of matching documents reported by OpenSearch.
	Total int
}

// HTTPError reports an unsuccessful OpenSearch HTTP response.
type HTTPError struct {
	// StatusCode is the HTTP response status.
	StatusCode int
	// Body is a bounded response excerpt.
	Body string
}

// Error returns a diagnostic for an unsuccessful OpenSearch response.
func (e *HTTPError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("OpenSearch returned HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("OpenSearch returned HTTP %d: %s", e.StatusCode, e.Body)
}

// Client sends bounded HTTP requests to one configured OpenSearch index.
type Client struct {
	baseURL    string
	index      string
	httpClient *http.Client
}

// NewClient creates a dependency-free OpenSearch client with a request timeout.
func NewClient(baseURL, index string) (*Client, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("OpenSearch URL must be an http origin without a path")
	}
	if !validIndexName(index) {
		return nil, errors.New("OpenSearch index must contain only lowercase letters, digits, dot, underscore, or hyphen")
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		index:   index,
		httpClient: &http.Client{
			Timeout: requestTimeout,
		},
	}, nil
}

// EnsureIndex creates the configured strict-mapped index if it does not exist.
func (c *Client) EnsureIndex(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.indexURL(), nil)
	if err != nil {
		return fmt.Errorf("create OpenSearch index check: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("check OpenSearch index: %w", err)
	}
	status := resp.StatusCode
	_ = resp.Body.Close()
	if status == http.StatusOK {
		return nil
	}
	if status != http.StatusNotFound {
		return fmt.Errorf("check OpenSearch index: HTTP %d", status)
	}

	body, err := json.Marshal(indexDefinition())
	if err != nil {
		return fmt.Errorf("encode OpenSearch index definition: %w", err)
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodPut, c.indexURL(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create OpenSearch index request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err = c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("create OpenSearch index: %w", err)
	}
	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		_ = resp.Body.Close()
		return nil
	}
	responseBody, readErr := readAndClose(resp.Body)
	if readErr != nil {
		return fmt.Errorf("read OpenSearch index response: %w", readErr)
	}
	if resp.StatusCode == http.StatusBadRequest && strings.Contains(string(responseBody), "resource_already_exists_exception") {
		return nil
	}
	return &HTTPError{StatusCode: resp.StatusCode, Body: string(responseBody)}
}

// BulkIndex indexes documents in one request using transaction ids as document ids.
func (c *Client) BulkIndex(ctx context.Context, documents []Document) ([]BulkItemResult, error) {
	if len(documents) == 0 {
		return nil, nil
	}
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	for _, document := range documents {
		if document.TransactionID == "" {
			return nil, errors.New("transaction id is required for OpenSearch document")
		}
		metadata := map[string]any{
			"index": map[string]string{
				"_index": c.index,
				"_id":    document.TransactionID,
			},
		}
		if err := encoder.Encode(metadata); err != nil {
			return nil, fmt.Errorf("encode OpenSearch bulk metadata: %w", err)
		}
		if err := encoder.Encode(document); err != nil {
			return nil, fmt.Errorf("encode OpenSearch bulk document: %w", err)
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/_bulk", &body)
	if err != nil {
		return nil, fmt.Errorf("create OpenSearch bulk request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-ndjson")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send OpenSearch bulk request: %w", err)
	}
	responseBody, readErr := readAndClose(resp.Body)
	if readErr != nil {
		return nil, fmt.Errorf("read OpenSearch bulk response: %w", readErr)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, &HTTPError{StatusCode: resp.StatusCode, Body: string(responseBody)}
	}
	results, err := parseBulkResponse(responseBody, len(documents))
	if err != nil {
		return nil, fmt.Errorf("parse OpenSearch bulk response: %w", err)
	}
	return results, nil
}

// Search executes a raw JSON search request against the configured OpenSearch index.
func (c *Client) Search(ctx context.Context, body []byte) (SearchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.indexURL()+"/_search", bytes.NewReader(body))
	if err != nil {
		return SearchResult{}, fmt.Errorf("create OpenSearch search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return SearchResult{}, fmt.Errorf("send OpenSearch search request: %w", err)
	}
	responseBody, readErr := readAndClose(resp.Body)
	if readErr != nil {
		return SearchResult{}, fmt.Errorf("read OpenSearch search response: %w", readErr)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return SearchResult{}, &HTTPError{StatusCode: resp.StatusCode, Body: string(responseBody)}
	}

	var parsed struct {
		Hits struct {
			Total struct {
				Value int `json:"value"`
			} `json:"total"`
			Hits []struct {
				ID string `json:"_id"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(responseBody, &parsed); err != nil {
		return SearchResult{}, fmt.Errorf("parse OpenSearch search response: %w", err)
	}

	ids := make([]string, 0, len(parsed.Hits.Hits))
	for _, hit := range parsed.Hits.Hits {
		if hit.ID != "" {
			ids = append(ids, hit.ID)
		}
	}
	return SearchResult{
		IDs:   ids,
		Total: parsed.Hits.Total.Value,
	}, nil
}

func (c *Client) indexURL() string {
	return c.baseURL + "/" + c.index
}

func readAndClose(body io.ReadCloser) ([]byte, error) {
	defer body.Close()
	return io.ReadAll(io.LimitReader(body, 1<<20))
}

func validIndexName(index string) bool {
	if index == "" || !isLowerAlphaNumeric(index[0]) {
		return false
	}
	for i := 0; i < len(index); i++ {
		char := index[i]
		if isLowerAlphaNumeric(char) || char == '.' || char == '_' || char == '-' {
			continue
		}
		return false
	}
	return true
}

func isLowerAlphaNumeric(char byte) bool {
	return char >= 'a' && char <= 'z' || char >= '0' && char <= '9'
}
