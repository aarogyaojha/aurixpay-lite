package account

import (
	"context"
	"encoding/json"
	"errors"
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

type fakeRepo struct {
	dashboard *Dashboard
	err       error
	calls     int
}

func (f *fakeRepo) GetDashboard(_ context.Context, _ string) (*Dashboard, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.dashboard, nil
}

type fakeCache struct {
	data   map[string]*Dashboard
	getErr error
	setErr error
}

func (f *fakeCache) Get(_ context.Context, userID string) (*Dashboard, bool, error) {
	if f.getErr != nil {
		return nil, false, f.getErr
	}
	d, ok := f.data[userID]
	return d, ok, nil
}

func (f *fakeCache) Set(_ context.Context, userID string, d *Dashboard, _ time.Duration) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.data[userID] = d
	return nil
}

func (f *fakeCache) Delete(_ context.Context, userID string) error {
	delete(f.data, userID)
	return nil
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestService_GetDashboard_CacheBehavior(t *testing.T) {
	sample := &Dashboard{
		AccountNumber:      "AURIX0000000001",
		Currency:           "NPR",
		Balance:            "50000.00",
		RecentTransactions: []RecentTransaction{},
	}

	t.Run("cache miss populates cache and second call hits cache", func(t *testing.T) {
		repo := &fakeRepo{dashboard: sample}
		cache := &fakeCache{data: map[string]*Dashboard{}}
		svc := NewService(repo, cache, discardLogger())

		got1, err := svc.GetDashboard(context.Background(), "user-1")
		if err != nil {
			t.Fatalf("first GetDashboard: %v", err)
		}
		if got1.Balance != "50000.00" || repo.calls != 1 {
			t.Fatalf("expected repo call 1, got calls=%d", repo.calls)
		}

		got2, err := svc.GetDashboard(context.Background(), "user-1")
		if err != nil {
			t.Fatalf("second GetDashboard: %v", err)
		}
		if got2.Balance != "50000.00" || repo.calls != 1 {
			t.Fatalf("expected cache hit with repo calls=1, got calls=%d", repo.calls)
		}
	})

	t.Run("cache read and write failures fall back cleanly to postgres", func(t *testing.T) {
		repo := &fakeRepo{dashboard: sample}
		cache := &fakeCache{
			data:   map[string]*Dashboard{},
			getErr: errors.New("redis connection refused"),
			setErr: errors.New("redis read-only"),
		}
		svc := NewService(repo, cache, discardLogger())

		got, err := svc.GetDashboard(context.Background(), "user-1")
		if err != nil {
			t.Fatalf("expected fallback to succeed, got %v", err)
		}
		if got.AccountNumber != sample.AccountNumber || repo.calls != 1 {
			t.Fatalf("unexpected fallback result: %+v", got)
		}
	})
}

func TestHandler_Dashboard(t *testing.T) {
	logger := discardLogger()
	tokens, err := auth.NewTokenManager("0123456789abcdef0123456789abcdef", time.Hour)
	if err != nil {
		t.Fatalf("NewTokenManager: %v", err)
	}
	customerToken, _, _ := tokens.Issue("user-1", "customer")
	staffToken, _, _ := tokens.Issue("staff-1", "staff")

	setupRouter := func(repo Repository) http.Handler {
		svc := NewService(repo, nil, logger)
		h := NewHandler(svc, logger)
		return httpx.NewRouter(logger, nil, func(r chi.Router) {
			r.Group(func(cr chi.Router) {
				cr.Use(httpx.Authenticate(tokens, logger))
				cr.Use(httpx.RequireRole("customer", logger))
				cr.Get("/dashboard", h.Dashboard)
			})
		})
	}

	t.Run("happy path returns 200", func(t *testing.T) {
		router := setupRouter(&fakeRepo{dashboard: &Dashboard{
			AccountNumber:      "AURIX1234567890",
			Currency:           "NPR",
			Balance:            "1000.00",
			RecentTransactions: []RecentTransaction{},
		}})

		req := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
		req.Header.Set("Authorization", "Bearer "+customerToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
		}
		var got Dashboard
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal dashboard: %v", err)
		}
		if got.Balance != "1000.00" || got.Currency != "NPR" {
			t.Fatalf("unexpected dashboard payload: %+v", got)
		}
	})

	t.Run("missing account returns 404", func(t *testing.T) {
		router := setupRouter(&fakeRepo{err: ErrAccountNotFound})

		req := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
		req.Header.Set("Authorization", "Bearer "+customerToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("staff token gets 403 on customer endpoint", func(t *testing.T) {
		router := setupRouter(&fakeRepo{dashboard: &Dashboard{}})

		req := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
		req.Header.Set("Authorization", "Bearer "+staffToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d (%s)", rec.Code, rec.Body.String())
		}
	})
}
