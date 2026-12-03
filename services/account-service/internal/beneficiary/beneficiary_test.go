package beneficiary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx"
	"github.com/go-chi/chi/v5"
)

type fakeRepo struct {
	items map[string]map[string]Beneficiary // userID -> beneficiaryID -> Beneficiary
	seq   int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{items: map[string]map[string]Beneficiary{}}
}

func (f *fakeRepo) ListByUser(_ context.Context, userID string) ([]Beneficiary, error) {
	out := make([]Beneficiary, 0)
	for _, b := range f.items[userID] {
		out = append(out, b)
	}
	return out, nil
}

func (f *fakeRepo) Create(_ context.Context, userID string, input CreateInput) (*Beneficiary, error) {
	if f.items[userID] == nil {
		f.items[userID] = map[string]Beneficiary{}
	}
	for _, existing := range f.items[userID] {
		if existing.AccountNumber == input.AccountNumber {
			return nil, ErrDuplicate
		}
	}
	f.seq++
	id := fmt.Sprintf("00000000-0000-0000-0000-%012d", f.seq)
	b := Beneficiary{
		ID:            id,
		Name:          input.Name,
		AccountNumber: input.AccountNumber,
		BankName:      input.BankName,
		CreatedAt:     time.Now().UTC(),
	}
	f.items[userID][id] = b
	return &b, nil
}

func (f *fakeRepo) Delete(_ context.Context, userID, beneficiaryID string) error {
	if f.items[userID] == nil {
		return ErrNotFound
	}
	if _, ok := f.items[userID][beneficiaryID]; !ok {
		return ErrNotFound
	}
	delete(f.items[userID], beneficiaryID)
	return nil
}

func TestService_Beneficiary(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)
	ctx := context.Background()

	alice := "11111111-1111-1111-1111-111111111111"
	bob := "22222222-2222-2222-2222-222222222222"

	created, err := svc.Create(ctx, alice, CreateInput{
		Name:          "Sita Rai",
		AccountNumber: "1234567890",
		BankName:      "Nabil Bank",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" || created.AccountNumber != "1234567890" {
		t.Fatalf("unexpected created beneficiary: %+v", created)
	}

	_, err = svc.Create(ctx, alice, CreateInput{
		Name:          "Duplicate",
		AccountNumber: "1234567890",
		BankName:      "Nabil Bank",
	})
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected ErrDuplicate, got %v", err)
	}

	if err := svc.Delete(ctx, bob, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound when deleting another user's beneficiary, got %v", err)
	}

	if err := svc.Delete(ctx, alice, created.ID); err != nil {
		t.Fatalf("expected owner delete to succeed, got %v", err)
	}
}

func TestHandler_Beneficiary(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tokens, err := auth.NewTokenManager("0123456789abcdef0123456789abcdef", time.Hour)
	if err != nil {
		t.Fatalf("NewTokenManager: %v", err)
	}
	aliceID := "11111111-1111-1111-1111-111111111111"
	bobID := "22222222-2222-2222-2222-222222222222"
	aliceToken, _, _ := tokens.Issue(aliceID, "customer")
	bobToken, _, _ := tokens.Issue(bobID, "customer")
	staffToken, _, _ := tokens.Issue("33333333-3333-3333-3333-333333333333", "staff")

	repo := newFakeRepo()
	svc := NewService(repo)
	h := NewHandler(svc, logger)

	router := httpx.NewRouter(logger, nil, func(r chi.Router) {
		r.Group(func(cr chi.Router) {
			cr.Use(httpx.Authenticate(tokens, logger))
			cr.Use(httpx.RequireRole("customer", logger))
			cr.Get("/beneficiaries", h.List)
			cr.Post("/beneficiaries", h.Create)
			cr.Delete("/beneficiaries/{id}", h.Delete)
		})
	})

	// Create as Bob so Alice can attempt cross-user delete.
	bobCreateReq := httptest.NewRequest(http.MethodPost, "/api/v1/beneficiaries", strings.NewReader(`{"name":"Bob Friend","accountNumber":"9988776655","bankName":"NIC Asia"}`))
	bobCreateReq.Header.Set("Authorization", "Bearer "+bobToken)
	bobCreateRec := httptest.NewRecorder()
	router.ServeHTTP(bobCreateRec, bobCreateReq)
	if bobCreateRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for bob create, got %d (%s)", bobCreateRec.Code, bobCreateRec.Body.String())
	}
	var bobBen Beneficiary
	_ = json.Unmarshal(bobCreateRec.Body.Bytes(), &bobBen)

	t.Run("create 201, duplicate 409, list 200, delete 204", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/beneficiaries", strings.NewReader(`{"name":"  Ram Thapa ","accountNumber":"1122334455","bankName":" Global IME "}`))
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d (%s)", rec.Code, rec.Body.String())
		}
		var created Beneficiary
		_ = json.Unmarshal(rec.Body.Bytes(), &created)
		if created.Name != "Ram Thapa" || created.BankName != "Global IME" {
			t.Fatalf("expected trimmed fields, got %+v", created)
		}

		// Duplicate accountNumber returns 409 CONFLICT.
		dupReq := httptest.NewRequest(http.MethodPost, "/api/v1/beneficiaries", strings.NewReader(`{"name":"Ram Again","accountNumber":"1122334455","bankName":"Global IME"}`))
		dupReq.Header.Set("Authorization", "Bearer "+aliceToken)
		dupRec := httptest.NewRecorder()
		router.ServeHTTP(dupRec, dupReq)
		if dupRec.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d (%s)", dupRec.Code, dupRec.Body.String())
		}

		// List returns 200.
		listReq := httptest.NewRequest(http.MethodGet, "/api/v1/beneficiaries", nil)
		listReq.Header.Set("Authorization", "Bearer "+aliceToken)
		listRec := httptest.NewRecorder()
		router.ServeHTTP(listRec, listReq)
		if listRec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", listRec.Code)
		}

		// Delete own returns 204.
		delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/beneficiaries/"+created.ID, nil)
		delReq.Header.Set("Authorization", "Bearer "+aliceToken)
		delRec := httptest.NewRecorder()
		router.ServeHTTP(delRec, delReq)
		if delRec.Code != http.StatusNoContent {
			t.Fatalf("expected 204, got %d", delRec.Code)
		}
	})

	t.Run("validation error 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/beneficiaries", strings.NewReader(`{"name":"","accountNumber":"123","bankName":""}`))
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("deleting another user's beneficiary returns 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/beneficiaries/"+bobBen.ID, nil)
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("staff token gets 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/beneficiaries", nil)
		req.Header.Set("Authorization", "Bearer "+staffToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})
}
