// Package httpx provides HTTP router setup, JSON helpers, error contracts, and middleware.
package httpx

import "context"

// contextKey is unexported so callers cannot collide with context keys from other packages.
type contextKey int

const (
	requestIDKey contextKey = iota
	userIDKey
	userRoleKey
)

// WithRequestID stores the request correlation ID in ctx.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey, requestID)
}

// RequestIDFromContext returns the request correlation ID from ctx, or empty string if unset.
func RequestIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(requestIDKey).(string)
	return v
}

// WithAuth stores authenticated user identity and role in ctx.
func WithAuth(ctx context.Context, userID, role string) context.Context {
	ctx = context.WithValue(ctx, userIDKey, userID)
	ctx = context.WithValue(ctx, userRoleKey, role)
	return ctx
}

// UserIDFromContext returns the authenticated user ID from ctx, if present.
func UserIDFromContext(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(userIDKey).(string)
	return v, ok && v != ""
}

// UserRoleFromContext returns the authenticated user role from ctx, if present.
func UserRoleFromContext(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(userRoleKey).(string)
	return v, ok && v != ""
}
