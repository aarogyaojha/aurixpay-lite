package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestAuthAndRoleMiddleware(t *testing.T) {
	mgr, err := auth.NewTokenManager("0123456789abcdef0123456789abcdef", time.Hour)
	if err != nil {
		t.Fatalf("NewTokenManager: %v", err)
	}

	customerToken, _, err := mgr.Issue("user-1", "customer")
	if err != nil {
		t.Fatalf("Issue customer: %v", err)
	}
	staffToken, _, err := mgr.Issue("staff-1", "staff")
	if err != nil {
		t.Fatalf("Issue staff: %v", err)
	}

	logger := discardLogger()

	protected := Authenticate(mgr, logger)(
		RequireRole("staff", logger)(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				uid, _ := UserIDFromContext(r.Context())
				role, _ := UserRoleFromContext(r.Context())
				WriteJSON(w, http.StatusOK, map[string]string{"id": uid, "role": role})
			}),
		),
	)

	meOnly := Authenticate(mgr, logger)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			uid, _ := UserIDFromContext(r.Context())
			WriteJSON(w, http.StatusOK, map[string]string{"id": uid})
		}),
	)

	tests := []struct {
		name       string
		handler    http.Handler
		authHeader string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "missing token returns 401",
			handler:    meOnly,
			authHeader: "",
			wantStatus: http.StatusUnauthorized,
			wantCode:   CodeUnauthorized,
		},
		{
			name:       "garbage token returns 401",
			handler:    meOnly,
			authHeader: "Bearer not-a-jwt",
			wantStatus: http.StatusUnauthorized,
			wantCode:   CodeUnauthorized,
		},
		{
			name:       "valid token passes Authenticate",
			handler:    meOnly,
			authHeader: "Bearer " + customerToken,
			wantStatus: http.StatusOK,
		},
		{
			name:       "RequireRole rejects wrong role with 403",
			handler:    protected,
			authHeader: "Bearer " + customerToken,
			wantStatus: http.StatusForbidden,
			wantCode:   CodeForbidden,
		},
		{
			name:       "RequireRole allows matching role with 200",
			handler:    protected,
			authHeader: "Bearer " + staffToken,
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected status %d, got %d (%s)", tc.wantStatus, rec.Code, rec.Body.String())
			}
			if tc.wantCode != "" {
				var env ErrorEnvelope
				if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
					t.Fatalf("unmarshal error envelope: %v", err)
				}
				if env.Error.Code != tc.wantCode {
					t.Fatalf("expected error code %q, got %q", tc.wantCode, env.Error.Code)
				}
			}
		})
	}
}

func TestRecoverMiddlewareReturnsErrorContract(t *testing.T) {
	handler := NewRouter(discardLogger(), nil, nil)
	_ = handler

	panicRouter := Recover(discardLogger())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	rec := httptest.NewRecorder()
	panicRouter.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	var env ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal error envelope: %v", err)
	}
	if env.Error.Code != CodeInternalError {
		t.Fatalf("expected code %q, got %q", CodeInternalError, env.Error.Code)
	}
}

func TestHealthHandler(t *testing.T) {
	okPinger := PingerFunc(func(ctx context.Context) error { return nil })
	failPinger := PingerFunc(func(ctx context.Context) error { return errors.New("down") })

	tests := []struct {
		name       string
		pg         Pinger
		redis      Pinger
		wantStatus int
	}{
		{name: "both healthy", pg: okPinger, redis: okPinger, wantStatus: http.StatusOK},
		{name: "redis down", pg: okPinger, redis: failPinger, wantStatus: http.StatusServiceUnavailable},
		{name: "postgres down", pg: failPinger, redis: okPinger, wantStatus: http.StatusServiceUnavailable},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
			rec := httptest.NewRecorder()
			HealthHandler(tc.pg, tc.redis).ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("expected %d, got %d (%s)", tc.wantStatus, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	handler := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]string{"requestId": RequestIDFromContext(r.Context())})
	}))

	tests := []struct {
		name     string
		incoming string
		wantSame bool
	}{
		{name: "valid alphanumeric id kept", incoming: "req_123.abc-XYZ", wantSame: true},
		{name: "empty header generates id", incoming: "", wantSame: false},
		{name: "spaces rejected and replaced", incoming: "bad id", wantSame: false},
		{name: "slash rejected and replaced", incoming: "bad/id", wantSame: false},
		{name: "too long rejected and replaced", incoming: strings.Repeat("a", 65), wantSame: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tc.incoming != "" {
				req.Header.Set(requestIDHeader, tc.incoming)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			gotHeader := rec.Header().Get(requestIDHeader)
			if !validRequestIDPattern.MatchString(gotHeader) {
				t.Fatalf("generated/returned X-Request-Id %q failed pattern", gotHeader)
			}
			if tc.wantSame && gotHeader != tc.incoming {
				t.Fatalf("expected incoming id %q to be preserved, got %q", tc.incoming, gotHeader)
			}
			if !tc.wantSame && tc.incoming != "" && gotHeader == tc.incoming {
				t.Fatalf("expected invalid incoming id %q to be replaced", tc.incoming)
			}
		})
	}
}

func TestDecodeJSON_OversizedBody(t *testing.T) {
	logger := discardLogger()
	oversized := `{"name":"` + strings.Repeat("a", maxJSONBodyBytes+100) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(oversized))
	rec := httptest.NewRecorder()

	var dst struct {
		Name string `json:"name"`
	}
	err := DecodeJSON(rec, req, &dst)
	if err == nil {
		t.Fatal("expected error for oversized body, got nil")
	}
	WriteError(rec, req, logger, err)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d (%s)", rec.Code, rec.Body.String())
	}
	var env ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal error envelope: %v", err)
	}
	if env.Error.Code != CodeValidationFailed || !strings.Contains(env.Error.Message, "1 MiB") {
		t.Fatalf("unexpected error contract: %+v", env)
	}
}
