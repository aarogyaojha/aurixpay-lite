package staff

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money"
	"github.com/go-chi/chi/v5"
)

const (
	defaultPage     = 1
	defaultPageSize = 10
	maxPageSize     = 50
	dateLayout      = "2006-01-02"
)

// StaffService defines staff transaction operations invoked by HTTP handlers.
type StaffService interface {
	ListTransactions(ctx context.Context, filter ListFilter) (*StaffHistoryPage, error)
	UpdateStatus(ctx context.Context, txID, staffUserID, nextStatus string) (*StaffTransaction, error)
}

// Handler translates HTTP requests for staff transaction endpoints.
type Handler struct {
	service StaffService
	logger  *slog.Logger
}

// NewHandler constructs a staff HTTP Handler.
func NewHandler(service StaffService, logger *slog.Logger) *Handler {
	return &Handler{
		service: service,
		logger:  logger,
	}
}

// ListTransactions handles GET /api/v1/staff/transactions.
func (h *Handler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	filter, details := parseListFilter(r)
	if len(details) > 0 {
		httpx.WriteError(w, r, h.logger, httpx.ValidationError("invalid filter parameters", details...))
		return
	}

	res, err := h.service.ListTransactions(r.Context(), filter)
	if err != nil {
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, res)
}

type updateStatusRequest struct {
	Status string `json:"status"`
}

// UpdateStatus handles PATCH /api/v1/staff/transactions/{id}/status.
func (h *Handler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	staffUserID, ok := httpx.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, h.logger, httpx.UnauthorizedError(httpx.CodeUnauthorized, "authentication required"))
		return
	}

	txID := strings.TrimSpace(chi.URLParam(r, "id"))
	if !httpx.IsValidUUID(txID) {
		httpx.WriteError(w, r, h.logger, httpx.ValidationError("invalid transaction id", httpx.FieldError{
			Field:   "id",
			Message: "id must be a valid UUID",
		}))
		return
	}

	var req updateStatusRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	nextStatus := strings.TrimSpace(req.Status)
	if nextStatus != StatusFlagged && nextStatus != StatusApproved {
		httpx.WriteError(w, r, h.logger, httpx.ValidationError("invalid status update", httpx.FieldError{
			Field:   "status",
			Message: "status must be flagged or approved",
		}))
		return
	}

	updated, err := h.service.UpdateStatus(r.Context(), txID, staffUserID, nextStatus)
	if err != nil {
		switch {
		case errors.Is(err, ErrTransactionNotFound):
			httpx.WriteError(w, r, h.logger, httpx.NotFoundError("transaction not found"))
		case errors.Is(err, ErrStatusConflict):
			httpx.WriteError(w, r, h.logger, &httpx.APIError{
				Status:  http.StatusConflict,
				Code:    "CONFLICT",
				Message: "transaction already has the requested status",
			})
		default:
			httpx.WriteError(w, r, h.logger, err)
		}
		return
	}

	httpx.WriteJSON(w, http.StatusOK, updated)
}

func parseListFilter(r *http.Request) (ListFilter, []httpx.FieldError) {
	q := r.URL.Query()
	var details []httpx.FieldError

	status := strings.TrimSpace(q.Get("status"))
	if status != "" {
		switch status {
		case StatusCompleted, StatusFlagged, StatusApproved:
		default:
			details = append(details, httpx.FieldError{
				Field:   "status",
				Message: "status must be one of completed, flagged, approved",
			})
		}
	}

	var fromPtr, toPtr *time.Time
	if rawFrom := strings.TrimSpace(q.Get("from")); rawFrom != "" {
		parsed, err := time.Parse(dateLayout, rawFrom)
		if err != nil {
			details = append(details, httpx.FieldError{
				Field:   "from",
				Message: "from must be a valid YYYY-MM-DD date",
			})
		} else {
			utc := parsed.UTC()
			fromPtr = &utc
		}
	}

	if rawTo := strings.TrimSpace(q.Get("to")); rawTo != "" {
		parsed, err := time.Parse(dateLayout, rawTo)
		if err != nil {
			details = append(details, httpx.FieldError{
				Field:   "to",
				Message: "to must be a valid YYYY-MM-DD date",
			})
		} else {
			utc := parsed.UTC()
			toPtr = &utc
		}
	}

	if fromPtr != nil && toPtr != nil && fromPtr.After(*toPtr) {
		details = append(details, httpx.FieldError{
			Field:   "from",
			Message: "from must not be after to",
		})
	}

	var minPtr, maxPtr *int64
	if rawMin := strings.TrimSpace(q.Get("minAmount")); rawMin != "" {
		parsed, err := money.ParseTransferAmount(rawMin)
		if err != nil {
			details = append(details, httpx.FieldError{
				Field:   "minAmount",
				Message: err.Error(),
			})
		} else {
			minPtr = &parsed
		}
	}

	if rawMax := strings.TrimSpace(q.Get("maxAmount")); rawMax != "" {
		parsed, err := money.ParseTransferAmount(rawMax)
		if err != nil {
			details = append(details, httpx.FieldError{
				Field:   "maxAmount",
				Message: err.Error(),
			})
		} else {
			maxPtr = &parsed
		}
	}

	if minPtr != nil && maxPtr != nil && *minPtr > *maxPtr {
		details = append(details, httpx.FieldError{
			Field:   "minAmount",
			Message: "minAmount must not exceed maxAmount",
		})
	}

	page := defaultPage
	if rawPage := q.Get("page"); rawPage != "" {
		p, err := strconv.Atoi(rawPage)
		if err != nil || p < 1 {
			details = append(details, httpx.FieldError{
				Field:   "page",
				Message: "page must be an integer >= 1",
			})
		} else {
			page = p
		}
	}

	pageSize := defaultPageSize
	if rawSize := q.Get("pageSize"); rawSize != "" {
		s, err := strconv.Atoi(rawSize)
		if err != nil || s < 1 || s > maxPageSize {
			details = append(details, httpx.FieldError{
				Field:   "pageSize",
				Message: "pageSize must be an integer between 1 and 50",
			})
		} else {
			pageSize = s
		}
	}

	return ListFilter{
		Status:         status,
		From:           fromPtr,
		To:             toPtr,
		MinAmountPaisa: minPtr,
		MaxAmountPaisa: maxPtr,
		Page:           page,
		PageSize:       pageSize,
	}, details
}
