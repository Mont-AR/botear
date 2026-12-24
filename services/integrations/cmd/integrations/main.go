// Servicio integrations: conexiones a APIs externas y las llamadas de los pasos de API.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"os"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/services/integrations/app"
	"github.com/Mont-AR/botear/services/integrations/migrations"
)

func main() {
	ctx := context.Background()
	token := os.Getenv("BOTEAR_INTERNAL_TOKEN")
	sealer, err := svc.NewSealer(os.Getenv("BOTEAR_SECRET_KEY"))
	if err != nil {
		slog.Error("clave de cifrado", "error", err)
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
	flows := svc.NewClient(svc.Env("FLOWS_URL", "http://flows:8084"), token)
	a := &app.App{
		DB:       db,
		Sealer:   sealer,
		Outbound: svc.Outbound{AllowLocal: svc.AllowLocalNetwork()},
		InUse: func(ctx context.Context, orgID, connectionID string) (string, error) {
			var out struct {
				Flow string `json:"flow"`
			}
			err := flows.Do(ctx, http.MethodGet, "/internal/orgs/"+url.PathEscape(orgID)+"/api-connections/"+url.PathEscape(connectionID)+"/usage", nil, nil, &out)
			return out.Flow, err
		},
	}
	slog.Info("integrations: red local", "permitida", a.Outbound.AllowLocal)
	svc.Serve("integrations", ":"+svc.Env("PORT", "8087"), svc.RequireInternalToken(token, a.Routes()))
}
