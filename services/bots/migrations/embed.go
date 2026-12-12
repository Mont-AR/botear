// Package migrations tiene el SQL del schema bots.
package migrations

import "embed"

// FS son las migraciones, en orden por nombre.
//
//go:embed *.sql
var FS embed.FS
