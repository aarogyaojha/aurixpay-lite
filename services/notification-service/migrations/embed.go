// Package migrations embeds notification_db SQL migrations in the service binary.
package migrations

import "embed"

// FS contains the embedded migration scripts used by the startup migration runner.
//
//go:embed *.sql
var FS embed.FS
