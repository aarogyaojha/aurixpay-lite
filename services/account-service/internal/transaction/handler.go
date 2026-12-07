package transaction

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money"
)

const (
	maxNoteLength        = 255
	defaultPage          = 1
	defaultPageSize      = 10
	maxPageSize          = 50
	maxSearchQueryLength = 100
	maxSearchWindow      = 10000
)

// SearchResult holds a paginated search response and the backend that served it.
type SearchResult struct {
	Page    *HistoryPage
	Backend string
}

// HistorySearcher executes customer transaction search queries.
type HistorySearcher interface {
	Search(ctx context.Context, userID, q string, page, pageSize int) (*SearchResult, error)
}

// TransferService defines transfer and history operations invoked by HTTP handlers.
type TransferService interface {
	Transfer(ctx context.Context, userID string, input TransferInput) (*Transaction, error)
	ListHistory(ctx context.Context, userID string, page, pageSize int) (*HistoryPage, error)
}

// Handler translates HTTP requests for customer transfer endpoints.
type Handler struct {
	service  TransferService
	searcher HistorySearcher
	logger   *slog.Logger
}

// NewHandler constructs a transaction HTTP Handler.
func NewHandler(service TransferService, logger *slog.Logger) *Handler {
	return &Handler{
		service: service,
		logger:  logger,
	}
}

// WithSearcher attaches a transaction search service to the Handler.
func (h *Handler) WithSearcher(searcher HistorySearcher) *Handler {
	h.searcher = searcher
	return h
}

type transferRequest struct {
	BeneficiaryID string  `json:"beneficiaryId"`
	Amount        string  `json:"amount"`
	Note          *string `json:"note"`
}

// CreateTransfer handles POST /api/v1/transfers.
func (h *Handler) CreateTransfer(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, h.logger, httpx.UnauthorizedError(httpx.CodeUnauthorized, "authentication required"))
		return
	}

	var req transferRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	input, details := validateTransferRequest(req)
	if len(details) > 0 {
		httpx.WriteError(w, r, h.logger, httpx.ValidationError("invalid transfer request", details...))
		return
	}

	tx, err := h.service.Transfer(r.Context(), userID, input)
	if err != nil {
		switch {
		case errors.Is(err, ErrBeneficiaryNotFound):
			httpx.WriteError(w, r, h.logger, httpx.NotFoundError("beneficiary not found"))
		case errors.Is(err, ErrAccountNotFound):
			httpx.WriteError(w, r, h.logger, httpx.NotFoundError("account not found"))
		case errors.Is(err, ErrInsufficientFunds):
			httpx.WriteError(w, r, h.logger, httpx.InsufficientFundsError("insufficient funds"))
		default:
			httpx.WriteError(w, r, h.logger, err)
		}
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, tx)
}

// ListHistory handles GET /api/v1/transactions.
func (h *Handler) ListHistory(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, h.logger, httpx.UnauthorizedError(httpx.CodeUnauthorized, "authentication required"))
		return
	}

	page, pageSize, q, details := parseHistoryParams(r)

	if len(details) > 0 {
		httpx.WriteError(w, r, h.logger, httpx.ValidationError("invalid query parameters", details...))
		return
	}

	if q == "" {
		res, err := h.service.ListHistory(r.Context(), userID, page, pageSize)
		if err != nil {
			httpx.WriteError(w, r, h.logger, err)
			return
		}

		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}

	if h.searcher == nil {
		httpx.WriteError(w, r, h.logger, errors.New("transaction search is not configured"))
		return
	}

	res, err := h.searcher.Search(r.Context(), userID, q, page, pageSize)
	if err != nil {
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	w.Header().Set("X-Search-Backend", res.Backend)
	httpx.WriteJSON(w, http.StatusOK, res.Page)
}

func parsePagination(r *http.Request) (int, int, []httpx.FieldError) {
	q := r.URL.Query()
	var details []httpx.FieldError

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

	return page, pageSize, details
}

func parseHistoryParams(r *http.Request) (int, int, string, []httpx.FieldError) {
	page, pageSize, details := parsePagination(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q != "" {
		if utf8.RuneCountInString(q) > maxSearchQueryLength {
			details = append(details, httpx.FieldError{
				Field:   "q",
				Message: "q must be at most 100 characters",
			})
		}
		if (page-1)*pageSize+pageSize > maxSearchWindow {
			details = append(details, httpx.FieldError{
				Field:   "page",
				Message: "search window must not exceed 10000 results",
			})
		}
	}
	return page, pageSize, q, details
}

func validateTransferRequest(req transferRequest) (TransferInput, []httpx.FieldError) {
	var details []httpx.FieldError

	benID := strings.TrimSpace(req.BeneficiaryID)
	if benID == "" {
		details = append(details, httpx.FieldError{
			Field:   "beneficiaryId",
			Message: "beneficiaryId is required",
		})
	} else if !httpx.IsValidUUID(benID) {
		details = append(details, httpx.FieldError{
			Field:   "beneficiaryId",
			Message: "beneficiaryId must be a valid UUID",
		})
	}

	var amountPaisa int64
	if req.Amount == "" {
		details = append(details, httpx.FieldError{
			Field:   "amount",
			Message: "amount is required",
		})
	} else {
		parsed, err := money.ParseTransferAmount(req.Amount)
		if err != nil {
			details = append(details, httpx.FieldError{
				Field:   "amount",
				Message: err.Error(),
			})
		} else {
			amountPaisa = parsed
		}
	}

	var notePtr *string
	if req.Note != nil {
		trimmed := strings.TrimSpace(*req.Note)
		if utf8.RuneCountInString(trimmed) > maxNoteLength {
			details = append(details, httpx.FieldError{
				Field:   "note",
				Message: "note must be at most 255 characters",
			})
		} else if trimmed != "" {
			notePtr = &trimmed
		}
	}

	return TransferInput{
		BeneficiaryID: benID,
		AmountPaisa:   amountPaisa,
		Note:          notePtr,
	}, details
}
