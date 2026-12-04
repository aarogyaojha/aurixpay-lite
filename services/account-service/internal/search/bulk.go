package search

import (
	"encoding/json"
	"fmt"
)

type bulkResponse struct {
	Items []map[string]struct {
		Status int             `json:"status"`
		Error  json.RawMessage `json:"error"`
	} `json:"items"`
}

func parseBulkResponse(body []byte, expectedItems int) ([]BulkItemResult, error) {
	var response bulkResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if len(response.Items) != expectedItems {
		return nil, fmt.Errorf("bulk response has %d items, expected %d", len(response.Items), expectedItems)
	}
	results := make([]BulkItemResult, 0, expectedItems)
	for i, item := range response.Items {
		if len(item) != 1 {
			return nil, fmt.Errorf("bulk response item %d must contain one operation", i)
		}
		for _, operation := range item {
			if operation.Status < 100 || operation.Status > 599 {
				return nil, fmt.Errorf("bulk response item %d has invalid status %d", i, operation.Status)
			}
			result := BulkItemResult{Status: operation.Status}
			if len(operation.Error) > 0 && string(operation.Error) != "null" {
				result.Error = string(operation.Error)
			}
			results = append(results, result)
		}
	}
	return results, nil
}
