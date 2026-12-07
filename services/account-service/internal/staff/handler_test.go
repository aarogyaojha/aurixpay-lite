package staff

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx"
	"github.com/go-chi/chi/v5"
)

type fakeStaffService struct {
	listRes    *StaffHistoryPage
	listErr    error
	lastFilter ListFilter
	updateRes  *StaffTransaction
	updateErr  error
	lastTxID   string
	lastStaff  string
	lastStatus string
}

func (f *fakeStaffService) ListTransactions(_ context.Context, filter ListFilter) (*StaffHistoryPage, error) {
	f.lastFilter = filter
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.listRes, nil
}

func (f *fakeStaffService) UpdateStatus(_ context.Context, txID, staffUserID, nextStatus string) (*StaffTransaction, error) {
	f.lastTxID = txID
	f.lastStaff = staffUserID
	f.lastStatus = nextStatus
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	return f.updateRes, nil
}

func newTestRouter(svc StaffService) (http.Handler, *auth.TokenManager) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tokens, err := auth.NewTokenManager("01234567890123456789012345678901", time.Hour)
	if err != nil {
		panic(err)
	}
	handler := NewHandler(svc, logger)
	router := httpx.NewRouter(logger, nil, func(r chi.Router) {
		r.Route("/staff", func(sr chi.Router) {
			sr.Use(httpx.Authenticate(tokens, logger))
			sr.Use(httpx.RequireRole("staff", logger))
			sr.Get("/transactions", handler.ListTransactions)
			sr.Patch("/transactions/{id}/status", handler.UpdateStatus)
		})
	})
	return router, tokens
}

func TestListTransactionsHTTP(t *testing.T) {
	svc := &fakeStaffService{
		listRes: &StaffHistoryPage{
			Items:    []StaffTransaction{{ID: "tx-1", Reference: "AX1", Status: StatusFlagged}},
			Page:     1,
			PageSize: 10,
			Total:    1,
		},
	}
	router, tokens := newTestRouter(svc)

	staffToken, _, err := tokens.Issue("staff-1", "staff")
	if err != nil {
		t.Fatalf("issue staff token: %v", err)
	}
	custToken, _, err := tokens.Issue("cust-1", "customer")
	if err != nil {
		t.Fatalf("issue customer token: %v", err)
	}

	t.Run("staff token returns 200", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/staff/transactions?status=flagged&minAmount=100&maxAmount=500", nil)
		req.Header.Set("Authorization", "Bearer "+staffToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var page StaffHistoryPage
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if page.Total != 1 || len(page.Items) != 1 {
			t.Fatalf("unexpected page: %+v", page)
		}
		if svc.lastFilter.Status != StatusFlagged || *svc.lastFilter.MinAmountPaisa != 10000 || *svc.lastFilter.MaxAmountPaisa != 50000 {
			t.Fatalf("unexpected filter passed to service: %+v", svc.lastFilter)
		}
	})

	t.Run("customer token returns 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/staff/transactions", nil)
		req.Header.Set("Authorization", "Bearer "+custToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})

	t.Run("no token returns 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/staff/transactions", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("bad filters return 400", func(t *testing.T) {
		cases := []string{
			"/api/v1/staff/transactions?status=unknown",
			"/api/v1/staff/transactions?from=2026-12-10&to=2026-12-01",
			"/api/v1/staff/transactions?minAmount=500&maxAmount=100",
			"/api/v1/staff/transactions?pageSize=51",
		}
		for _, url := range cases {
			req := httptest.NewRequest(http.MethodGet, url, nil)
			req.Header.Set("Authorization", "Bearer "+staffToken)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s: status = %d, want 400", url, rec.Code)
			}
		}
	})
}

func TestUpdateStatusHTTP(t *testing.T) {
	const validUUID = "11111111-1111-1111-1111-111111111111"
	svc := &fakeStaffService{
		updateRes: &StaffTransaction{ID: validUUID, Status: StatusFlagged},
	}
	router, tokens := newTestRouter(svc)

	staffToken, _, err := tokens.Issue("staff-1", "staff")
	if err != nil {
		t.Fatalf("issue staff token: %v", err)
	}
	custToken, _, err := tokens.Issue("cust-1", "customer")
	if err != nil {
		t.Fatalf("issue customer token: %v", err)
	}

	t.Run("staff patch returns 200", func(t *testing.T) {
		req := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/staff/transactions/"+validUUID+"/status",
			bytes.NewBufferString(`{"status":"flagged"}`),
		)
		req.Header.Set("Authorization", "Bearer "+staffToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if svc.lastTxID != validUUID || svc.lastStaff != "staff-1" || svc.lastStatus != StatusFlagged {
			t.Fatalf("unexpected service args: tx=%s staff=%s status=%s", svc.lastTxID, svc.lastStaff, svc.lastStatus)
		}
	})

	t.Run("conflict returns 409", func(t *testing.T) {
		svc.updateErr = ErrStatusConflict
		defer func() { svc.updateErr = nil }()

		req := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/staff/transactions/"+validUUID+"/status",
			bytes.NewBufferString(`{"status":"flagged"}`),
		)
		req.Header.Set("Authorization", "Bearer "+staffToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409", rec.Code)
		}
	})

	t.Run("not found returns 404", func(t *testing.T) {
		svc.updateErr = ErrTransactionNotFound
		defer func() { svc.updateErr = nil }()

		req := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/staff/transactions/"+validUUID+"/status",
			bytes.NewBufferString(`{"status":"approved"}`),
		)
		req.Header.Set("Authorization", "Bearer "+staffToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
	})

	t.Run("invalid uuid or status returns 400", func(t *testing.T) {
		req := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/staff/transactions/not-a-uuid/status",
			bytes.NewBufferString(`{"status":"flagged"}`),
		)
		req.Header.Set("Authorization", "Bearer "+staffToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid uuid status = %d, want 400", rec.Code)
		}

		req2 := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/staff/transactions/"+validUUID+"/status",
			bytes.NewBufferString(`{"status":"completed"}`),
		)
		req2.Header.Set("Authorization", "Bearer "+staffToken)
		req2.Header.Set("Content-Type", "application/json")
		rec2 := httptest.NewRecorder()
		router.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusBadRequest {
			t.Fatalf("invalid status value = %d, want 400", rec2.Code)
		}
	})

	t.Run("customer token returns 403 and no token returns 401", func(t *testing.T) {
		req := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/staff/transactions/"+validUUID+"/status",
			bytes.NewBufferString(`{"status":"flagged"}`),
		)
		req.Header.Set("Authorization", "Bearer "+custToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("customer status = %d, want 403", rec.Code)
		}

		req2 := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/staff/transactions/"+validUUID+"/status",
			bytes.NewBufferString(`{"status":"flagged"}`),
		)
		rec2 := httptest.NewRecorder()
		router.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated status = %d, want 401", rec2.Code)
		}
	})
}
