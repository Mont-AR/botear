// Package svctest ayuda a probar servicios contra una base real.
package svctest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"net/url"
	"os"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DB crea un schema vacío para la prueba, aplica las migraciones y lo borra al terminar.
// Usa BOTEAR_TEST_DATABASE_URL; sin esa variable, la prueba se salta.
func DB(t *testing.T, migrations fs.FS) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("BOTEAR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("BOTEAR_TEST_DATABASE_URL no está definida")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	schema := "test_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	if err := svc.Migrate(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	return pool
}
