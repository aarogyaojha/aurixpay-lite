package user

import (
	"bytes"
	"encoding/json"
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

func TestHandler_LoginAndMe(t *testing.T) {
	hash, err := auth.HashPassword("secret123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}

	alice := &User{
		ID:           "11111111-1111-1111-1111-111111111111",
		Email:        "alice@aurix.test",
		FullName:     "Alice Shrestha",
		PasswordHash: hash,
		Role:         "customer",
	}

	repo := &fakeRepo{
		usersByEmail: map[string]*User{alice.Email: alice},
		usersByID:    map[string]*User{alice.ID: alice},
	}

	tokens, err := auth.NewTokenManager("0123456789abcdef0123456789abcdef", time.Hour)
	if err != nil {
		t.Fatalf("NewTokenManager: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(repo, tokens)
	handler := NewHandler(svc, logger)

	router := httpx.NewRouter(logger, nil, func(r chi.Router) {
		r.Post("/auth/login", handler.Login)
		r.With(httpx.Authenticate(tokens, logger)).Get("/auth/me", handler.Me)
	})

	t.Run("login 200 and /auth/me 200", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"alice@aurix.test","password":"secret123"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
		}

		var res LoginResult
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal login response: %v", err)
		}
		if res.AccessToken == "" || res.TokenType != "Bearer" || res.ExpiresIn != 3600 {
			t.Fatalf("unexpected token fields: %+v", res)
		}
		if res.User.Email != alice.Email || res.User.ID != alice.ID {
			t.Fatalf("unexpected user: %+v", res.User)
		}

		meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
		meReq.Header.Set("Authorization", "Bearer "+res.AccessToken)
		meRec := httptest.NewRecorder()
		router.ServeHTTP(meRec, meReq)

		if meRec.Code != http.StatusOK {
			t.Fatalf("expected /auth/me 200, got %d (%s)", meRec.Code, meRec.Body.String())
		}
		var pub PublicUser
		if err := json.Unmarshal(meRec.Body.Bytes(), &pub); err != nil {
			t.Fatalf("unmarshal me response: %v", err)
		}
		if pub.Email != alice.Email || pub.ID != alice.ID {
			t.Fatalf("unexpected /auth/me payload: %+v", pub)
		}
	})

	t.Run("login 400 on invalid bodies", func(t *testing.T) {
		bodies := []string{
			`{`,
			`{}`,
			`{"email":"not-an-email","password":"secret123"}`,
			`{"email":"alice@aurix.test","password":""}`,
			`{"email":"alice@aurix.test","password":"` + strings.Repeat("a", 73) + `"}`,
		}

		for _, body := range bodies {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(body))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for body %q, got %d (%s)", body, rec.Code, rec.Body.String())
			}
			var env httpx.ErrorEnvelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("unmarshal error envelope: %v", err)
			}
			if env.Error.Code != httpx.CodeValidationFailed || env.Error.Message == "" {
				t.Fatalf("unexpected error contract: %+v", env)
			}
		}
	})

	t.Run("login 400 on password longer than 72 bytes", func(t *testing.T) {
		body := `{"email":"alice@aurix.test","password":"` + strings.Repeat("x", 100) + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d (%s)", rec.Code, rec.Body.String())
		}
		var env httpx.ErrorEnvelope
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal error envelope: %v", err)
		}
		if env.Error.Code != httpx.CodeValidationFailed || len(env.Error.Details) != 1 || env.Error.Details[0].Field != "password" {
			t.Fatalf("unexpected error details: %+v", env)
		}
	})

	t.Run("login 401 identical for bad password and unknown email", func(t *testing.T) {
		reqWrongPass := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"alice@aurix.test","password":"wrong"}`))
		recWrongPass := httptest.NewRecorder()
		router.ServeHTTP(recWrongPass, reqWrongPass)

		reqUnknown := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"unknown@aurix.test","password":"wrong"}`))
		recUnknown := httptest.NewRecorder()
		router.ServeHTTP(recUnknown, reqUnknown)

		if recWrongPass.Code != http.StatusUnauthorized || recUnknown.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for both, got %d and %d", recWrongPass.Code, recUnknown.Code)
		}
		if recWrongPass.Body.String() != recUnknown.Body.String() {
			t.Fatalf("expected identical 401 bodies, got %q vs %q", recWrongPass.Body.String(), recUnknown.Body.String())
		}

		var env httpx.ErrorEnvelope
		if err := json.Unmarshal(recWrongPass.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal error envelope: %v", err)
		}
		if env.Error.Code != httpx.CodeInvalidCredentials || env.Error.Message == "" {
			t.Fatalf("unexpected error contract: %+v", env)
		}
	})
}
