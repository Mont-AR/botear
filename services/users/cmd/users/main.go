// Servicio users: organización, usuarios y sesiones.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/services/users/app"
	"github.com/Mont-AR/botear/services/users/migrations"
)

func main() {
	ctx := context.Background()
	mode := svc.Env("BOTEAR_MODE", "local")
	if mode != "local" && mode != "cloud" {
		slog.Error("BOTEAR_MODE tiene que ser local o cloud", "valor", mode)
		os.Exit(1)
	}
	db, err := svc.OpenDB(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		slog.Error("base de datos", "error", err)
		os.Exit(1)
	}
	if err := svc.Migrate(ctx, db, migrations.FS); err != nil {
		slog.Error("migraciones", "error", err)
		os.Exit(1)
	}
	a := &app.App{DB: db, Mode: mode}
	go func() {
		for {
			if err := a.OAuth().Cleanup(ctx); err != nil {
				slog.Warn("limpieza", "error", err)
			}
			time.Sleep(time.Hour)
		}
	}()
	svc.Serve("users", ":"+svc.Env("PORT", "8083"), svc.RequireInternalToken(os.Getenv("BOTEAR_INTERNAL_TOKEN"), a.Routes()))
}
