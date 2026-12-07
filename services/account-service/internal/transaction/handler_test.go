package transaction

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseHistoryParamsValidation(t *testing.T) {
	t.Run("q over 100 characters fails validation", func(t *testing.T) {
		over100 := strings.Repeat("a", 101)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?q="+over100, nil)
		_, _, _, details := parseHistoryParams(req)
		if len(details) != 1 || details[0].Field != "q" {
			t.Fatalf("expected validation error on q, got %+v", details)
		}
	})

	t.Run("from plus size over 10000 fails validation", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?q=Ramesh&page=201&pageSize=50", nil)
		_, _, _, details := parseHistoryParams(req)
		if len(details) != 1 || details[0].Field != "page" {
			t.Fatalf("expected validation error on page, got %+v", details)
		}
	})

	t.Run("valid trimmed q passes validation", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?q=%20Ramesh%20&page=2&pageSize=25", nil)
		page, pageSize, q, details := parseHistoryParams(req)
		if len(details) != 0 {
			t.Fatalf("expected no validation errors, got %+v", details)
		}
		if page != 2 || pageSize != 25 || q != "Ramesh" {
			t.Fatalf("unexpected parsed params: page=%d pageSize=%d q=%q", page, pageSize, q)
		}
	})
}
