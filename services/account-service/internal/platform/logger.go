// Package platform provides infrastructure clients, structured logging, and migration execution.
package platform

import (
	"log/slog"
	"os"
	"strings"
)

// NewLogger constructs a JSON slog logger configured at the requested level.
// JSON output keeps logs machine-parseable across local containers and log aggregators.
func NewLogger(level string) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}

	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: lvl,
	})
	return slog.New(handler)
}
