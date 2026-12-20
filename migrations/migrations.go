// Package migrations embeds the SQL schema migrations (run with goose at startup).
package migrations

import "embed"

// FS holds every *.sql migration, applied in file name order.
//
//go:embed *.sql
var FS embed.FS
