package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
)

// Stable machine-readable error codes returned by the HTTP API.
const (
	CodeValidationFailed   = "VALIDATION_FAILED"
	CodeInvalidCredentials = "INVALID_CREDENTIALS"
	CodeUnauthorized       = "UNAUTHORIZED"
	CodeForbidden          = "FORBIDDEN"
	CodeNotFound           = "NOT_FOUND"
	CodeConflict           = "CONFLICT"
	CodeInsufficientFunds  = "INSUFFICIENT_FUNDS"
	CodeMethodNotAllowed   = "METHOD_NOT_ALLOWED"
	CodeInternalError      = "INTERNAL_ERROR"
)

const maxJSONBodyBytes = 1 << 20 // 1 MiB cap guards against memory exhaustion on malformed payloads.

// FieldError describes a validation failure on a specific request field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ErrorBody matches the standard API error payload envelope.
type ErrorBody struct {
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Details []FieldError `json:"details,omitempty"`
}

// ErrorEnvelope wraps ErrorBody under the top-level "error" key.
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// APIError represents an application error mapped to an HTTP status and stable code.
// Cause holds internal diagnostic context for logging and is never serialized to clients.
type APIError struct {
	Status  int
	Code    string
	Message string
	Details []FieldError
	Cause   error
}

// Error implements the error interface.
func (e *APIError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Unwrap exposes the underlying Cause for errors.Is and errors.As checks.
func (e *APIError) Unwrap() error {
	return e.Cause
}

// ValidationError constructs a 400 Bad Request APIError with field-level details.
func ValidationError(message string, details ...FieldError) *APIError {
	return &APIError{
		Status:  http.StatusBadRequest,
		Code:    CodeValidationFailed,
		Message: message,
		Details: details,
	}
}

// UnauthorizedError constructs a 401 Unauthorized APIError.
func UnauthorizedError(code, message string) *APIError {
	return &APIError{
		Status:  http.StatusUnauthorized,
		Code:    code,
		Message: message,
	}
}

// ForbiddenError constructs a 403 Forbidden APIError.
func ForbiddenError(message string) *APIError {
	return &APIError{
		Status:  http.StatusForbidden,
		Code:    CodeForbidden,
		Message: message,
	}
}

// NotFoundError constructs a 404 Not Found APIError.
func NotFoundError(message string) *APIError {
	return &APIError{
		Status:  http.StatusNotFound,
		Code:    CodeNotFound,
		Message: message,
	}
}

// ConflictError constructs a 409 Conflict APIError.
func ConflictError(message string) *APIError {
	return &APIError{
		Status:  http.StatusConflict,
		Code:    CodeConflict,
		Message: message,
	}
}

// InsufficientFundsError constructs a 422 Unprocessable Entity APIError for low balances.
func InsufficientFundsError(message string) *APIError {
	return &APIError{
		Status:  http.StatusUnprocessableEntity,
		Code:    CodeInsufficientFunds,
		Message: message,
	}
}

// IsValidUUID reports whether raw is a canonical 36-character lowercase/uppercase hex UUID.
func IsValidUUID(raw string) bool {
	if len(raw) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := raw[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		isDigit := c >= '0' && c <= '9'
		isLower := c >= 'a' && c <= 'f'
		isUpper := c >= 'A' && c <= 'F'
		if !isDigit && !isLower && !isUpper {
			return false
		}
	}
	return true
}

// InternalError constructs a 500 Internal Server Error wrapping an internal cause.
func InternalError(cause error) *APIError {
	return &APIError{
		Status:  http.StatusInternalServerError,
		Code:    CodeInternalError,
		Message: "an internal error occurred",
		Cause:   cause,
	}
}

// WriteJSON encodes payload as JSON with the given HTTP status code.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// WriteError writes err in the canonical error JSON shape and logs internal 500 causes
// without exposing internal error details to callers.
func WriteError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		apiErr = InternalError(err)
	}

	if apiErr.Status >= http.StatusInternalServerError && logger != nil {
		logger.Error("internal server error",
			"request_id", RequestIDFromContext(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"error", apiErr.Cause,
		)
	}

	WriteJSON(w, apiErr.Status, ErrorEnvelope{
		Error: ErrorBody{
			Code:    apiErr.Code,
			Message: apiErr.Message,
			Details: apiErr.Details,
		},
	})
}

// DecodeJSON reads a bounded single JSON object from r.Body into dst and maps
// syntax, type, and trailing-data errors to a 400 VALIDATION_FAILED APIError.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return ValidationError("request body must not be empty")
		}
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return ValidationError("request body must not exceed 1 MiB")
		}
		return ValidationError("invalid JSON request body")
	}

	// Reject requests containing multiple concatenated JSON values.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return ValidationError("request body must contain a single JSON object")
	}

	return nil
}
