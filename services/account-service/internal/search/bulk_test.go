package search

import (
	"strings"
	"testing"
)

func TestParseBulkResponse(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		expected   int
		wantStatus int
		wantErr    bool
	}{
		{
			name:       "all ok",
			body:       `{"errors":false,"items":[{"index":{"status":201}},{"index":{"status":200}}]}`,
			expected:   2,
			wantStatus: 201,
		},
		{
			name:       "429 item",
			body:       `{"errors":true,"items":[{"index":{"status":429,"error":{"type":"rejected","reason":"busy"}}}]}`,
			expected:   1,
			wantStatus: 429,
		},
		{
			name:       "400 item",
			body:       `{"errors":true,"items":[{"index":{"status":400,"error":{"type":"mapper_parsing_exception","reason":"bad field"}}}]}`,
			expected:   1,
			wantStatus: 400,
		},
		{
			name:     "malformed body",
			body:     `{`,
			expected: 1,
			wantErr:  true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			results, err := parseBulkResponse([]byte(test.body), test.expected)
			if test.wantErr {
				if err == nil {
					t.Fatal("expected parsing error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != test.expected || results[0].Status != test.wantStatus {
				t.Fatalf("results = %+v, want %d items with first status %d", results, test.expected, test.wantStatus)
			}
			if test.wantStatus >= 400 && !strings.Contains(results[0].Error, "reason") {
				t.Fatalf("error = %q, want preserved diagnostic", results[0].Error)
			}
		})
	}
}
