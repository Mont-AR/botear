// Servicio bots: bots, el flujo que usan y su conexión a un canal.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/services/bots/app"
	"github.com/Mont-AR/botear/services/bots/migrations"
)

func main() {
	ctx := context.Background()
	token := os.Getenv("BOTEAR_INTERNAL_TOKEN")
	sealer, err := app.NewSealer(os.Getenv("BOTEAR_SECRET_KEY"))
	if err != nil {
		slog.Error("clave de cifrado", "error", err)
		os.Exit(1)
	}
	connectors, err := app.ParseConnectors(svc.Env("BOTEAR_CONNECTORS", "telegram=http://connector-telegram:8082"), svc.Env("BOTEAR_CONNECTOR_TOKEN", token))
	if err != nil {
		slog.Error("conectores", "error", err)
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
		DB: db, Sealer: sealer, Connectors: connectors, PublicURL: os.Getenv("BOTEAR_PUBLIC_URL"),
		FlowExists: func(ctx context.Context, orgID, flowID string) (bool, error) {
			err := flows.Do(ctx, http.MethodGet, "/internal/orgs/"+url.PathEscape(orgID)+"/flows/"+url.PathEscape(flowID), nil, nil, nil)
			var call *svc.CallError
			if errors.As(err, &call) && call.Status == http.StatusNotFound {
				return false, nil
			}
			return err == nil, err
		},
	}
	a.FlowIssues = func(ctx context.Context, orgID, flowID string) (int, error) {
		var out struct {
			Issues int `json:"issues"`
		}
		err := flows.Do(ctx, http.MethodGet, "/internal/orgs/"+url.PathEscape(orgID)+"/flows/"+url.PathEscape(flowID)+"/issues", nil, nil, &out)
		return out.Issues, err
	}
	// Sin CONVERSATIONS_URL, borrar un bot deja sus conversaciones.
	if convURL := os.Getenv("CONVERSATIONS_URL"); convURL != "" {
		conv := svc.NewClient(convURL, token)
		a.OnDelete = func(ctx context.Context, botID string) error {
			return conv.Do(ctx, http.MethodDelete, "/internal/bots/"+url.PathEscape(botID), nil, nil, nil)
		}
	}
	svc.Serve("bots", ":"+svc.Env("PORT", "8085"), svc.RequireInternalToken(token, a.Routes()))
}
