// Package migrations guarda el SQL del schema users.
package migrations

import "embed"

// FS tiene las migraciones en orden.
//
//go:embed *.sql
var FS embed.FS
