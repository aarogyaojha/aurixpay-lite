package beneficiary

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx"
	"github.com/go-chi/chi/v5"
)

const (
	maxNameLength      = 100
	maxBankNameLength  = 100
	minAccountNumLen   = 8
	maxAccountNumLen   = 20
)

// BeneficiaryService defines beneficiary operations invoked by HTTP handlers.
type BeneficiaryService interface {
	List(ctx context.Context, userID string) ([]Beneficiary, error)
	Create(ctx context.Context, userID string, input CreateInput) (*Beneficiary, error)
	Delete(ctx context.Context, userID, beneficiaryID string) error
}

// Handler translates HTTP requests for beneficiary endpoints.
type Handler struct {
	service BeneficiaryService
	logger  *slog.Logger
}

// NewHandler constructs a beneficiary HTTP Handler.
func NewHandler(service BeneficiaryService, logger *slog.Logger) *Handler {
	return &Handler{
		service: service,
		logger:  logger,
	}
}

type createRequest struct {
	Name          string `json:"name"`
	AccountNumber string `json:"accountNumber"`
	BankName      string `json:"bankName"`
}

// List handles GET /api/v1/beneficiaries.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, h.logger, httpx.UnauthorizedError(httpx.CodeUnauthorized, "authentication required"))
		return
	}

	items, err := h.service.List(r.Context(), userID)
	if err != nil {
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, items)
}

// Create handles POST /api/v1/beneficiaries.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, h.logger, httpx.UnauthorizedError(httpx.CodeUnauthorized, "authentication required"))
		return
	}

	var req createRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	input, details := validateCreateRequest(req)
	if len(details) > 0 {
		httpx.WriteError(w, r, h.logger, httpx.ValidationError("invalid beneficiary request", details...))
		return
	}

	created, err := h.service.Create(r.Context(), userID, input)
	if err != nil {
		if errors.Is(err, ErrDuplicate) {
			httpx.WriteError(w, r, h.logger, httpx.ConflictError("beneficiary with this account number already exists"))
			return
		}
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, created)
}

// Delete handles DELETE /api/v1/beneficiaries/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, h.logger, httpx.UnauthorizedError(httpx.CodeUnauthorized, "authentication required"))
		return
	}

	id := chi.URLParam(r, "id")
	if !httpx.IsValidUUID(id) {
		httpx.WriteError(w, r, h.logger, httpx.ValidationError("invalid beneficiary id", httpx.FieldError{
			Field:   "id",
			Message: "id must be a valid UUID",
		}))
		return
	}

	if err := h.service.Delete(r.Context(), userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			// Return 404 for both missing and foreign beneficiaries so IDs cannot be probed.
			httpx.WriteError(w, r, h.logger, httpx.NotFoundError("beneficiary not found"))
			return
		}
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func validateCreateRequest(req createRequest) (CreateInput, []httpx.FieldError) {
	var details []httpx.FieldError

	name := strings.TrimSpace(req.Name)
	if name == "" {
		details = append(details, httpx.FieldError{
			Field:   "name",
			Message: "name is required",
		})
	} else if utf8.RuneCountInString(name) > maxNameLength {
		details = append(details, httpx.FieldError{
			Field:   "name",
			Message: "name must be at most 100 characters",
		})
	}

	acct := strings.TrimSpace(req.AccountNumber)
	if acct == "" {
		details = append(details, httpx.FieldError{
			Field:   "accountNumber",
			Message: "accountNumber is required",
		})
	} else if !isDigitsBetween(acct, minAccountNumLen, maxAccountNumLen) {
		details = append(details, httpx.FieldError{
			Field:   "accountNumber",
			Message: "accountNumber must be 8 to 20 digits",
		})
	}

	bank := strings.TrimSpace(req.BankName)
	if bank == "" {
		details = append(details, httpx.FieldError{
			Field:   "bankName",
			Message: "bankName is required",
		})
	} else if utf8.RuneCountInString(bank) > maxBankNameLength {
		details = append(details, httpx.FieldError{
			Field:   "bankName",
			Message: "bankName must be at most 100 characters",
		})
	}

	return CreateInput{
		Name:          name,
		AccountNumber: acct,
		BankName:      bank,
	}, details
}

func isDigitsBetween(s string, minLen, maxLen int) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
