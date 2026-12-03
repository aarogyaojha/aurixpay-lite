package account

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx"
)

// DashboardService defines the account read operation invoked by HTTP handlers.
type DashboardService interface {
	GetDashboard(ctx context.Context, userID string) (*Dashboard, error)
}

// Handler translates HTTP requests for customer account endpoints.
type Handler struct {
	service DashboardService
	logger  *slog.Logger
}

// NewHandler creates an account HTTP Handler.
func NewHandler(service DashboardService, logger *slog.Logger) *Handler {
	return &Handler{
		service: service,
		logger:  logger,
	}
}

// Dashboard handles GET /api/v1/dashboard.
func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, h.logger, httpx.UnauthorizedError(httpx.CodeUnauthorized, "authentication required"))
		return
	}

	d, err := h.service.GetDashboard(r.Context(), userID)
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			httpx.WriteError(w, r, h.logger, httpx.NotFoundError("account not found"))
			return
		}
		httpx.WriteError(w, r, h.logger, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, d)
}
