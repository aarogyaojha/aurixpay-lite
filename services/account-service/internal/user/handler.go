package user

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx"
)

const (
	maxEmailLength    = 254
	maxPasswordLength = 72 // bcrypt uses only the first 72 bytes; longer inputs are rejected with HTTP 400.
)

// AuthService defines the user operations invoked by HTTP handlers.
type AuthService interface {
	Login(ctx context.Context, email, password string) (*LoginResult, error)
	GetCurrentUser(ctx context.Context, userID string) (*PublicUser, error)
}

// Handler translates HTTP requests into user service calls and JSON responses.
type Handler struct {
	service AuthService
	logger  *slog.Logger
}

// NewHandler creates a Handler for authentication and user profile endpoints.
func NewHandler(service AuthService, logger *slog.Logger) *Handler {
	return &Handler{
		service: service,
		logger:  logger,
	}
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Login handles POST /api/v1/auth/login.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	if details := validateLoginRequest(req); len(details) > 0 {
		httpx.WriteError(w, r, h.logger, httpx.ValidationError("invalid login request", details...))
		return
	}

	res, err := h.service.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			httpx.WriteError(w, r, h.logger, httpx.UnauthorizedError(httpx.CodeInvalidCredentials, "invalid email or password"))
			return
		}
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, res)
}

// Me handles GET /api/v1/auth/me for authenticated callers.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, h.logger, httpx.UnauthorizedError(httpx.CodeUnauthorized, "authentication required"))
		return
	}

	u, err := h.service.GetCurrentUser(r.Context(), userID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, r, h.logger, httpx.NotFoundError("user not found"))
			return
		}
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, u)
}

func validateLoginRequest(req loginRequest) []httpx.FieldError {
	var details []httpx.FieldError

	email := strings.TrimSpace(req.Email)
	if email == "" {
		details = append(details, httpx.FieldError{
			Field:   "email",
			Message: "email is required",
		})
	} else if len(email) > maxEmailLength {
		details = append(details, httpx.FieldError{
			Field:   "email",
			Message: "email must be at most 254 characters",
		})
	} else if !isValidEmail(email) {
		details = append(details, httpx.FieldError{
			Field:   "email",
			Message: "email must be a valid email address",
		})
	}

	if req.Password == "" {
		details = append(details, httpx.FieldError{
			Field:   "password",
			Message: "password is required",
		})
	} else if len(req.Password) > maxPasswordLength {
		details = append(details, httpx.FieldError{
			Field:   "password",
			Message: "password must be at most 72 bytes",
		})
	}

	return details
}

func isValidEmail(raw string) bool {
	addr, err := mail.ParseAddress(raw)
	if err != nil || addr.Address != raw {
		return false
	}
	parts := strings.Split(addr.Address, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	return strings.Contains(parts[1], ".")
}
