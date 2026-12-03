package httpx

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// NewRouter builds the root chi router with core middleware, /healthz,
// standard JSON 404/405 handlers, and a /api/v1 route group.
func NewRouter(logger *slog.Logger, health http.HandlerFunc, mountV1 func(r chi.Router)) http.Handler {
	r := chi.NewRouter()

	// RequestID runs before Recover and AccessLog so every log line and panic carries an ID.
	r.Use(RequestID)
	r.Use(Recover(logger))
	r.Use(AccessLog(logger))

	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		WriteError(w, req, logger, NotFoundError("route not found"))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		WriteError(w, req, logger, &APIError{
			Status:  http.StatusMethodNotAllowed,
			Code:    CodeMethodNotAllowed,
			Message: "method not allowed",
		})
	})

	if health != nil {
		r.Get("/healthz", health)
	}

	if mountV1 != nil {
		r.Route("/api/v1", mountV1)
	}

	return r
}
