// Package migrations embeds the SQL schema migrations. Files are named
// NNNN_name.sql and apply in version order; an applied file never changes.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
