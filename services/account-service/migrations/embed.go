// Package migrations embeds SQL migration files for account_db so the binary
// remains self-contained across local and container environments.
package migrations

import "embed"

// FS exposes the embedded SQL migration scripts for golang-migrate's iofs driver.
//
//go:embed *.sql
var FS embed.FS
