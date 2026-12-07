// Package migrations holds the SQL migrations, applied in name order.
package migrations

import "embed"

// FS holds the migration files.
//
//go:embed *.sql
var FS embed.FS
