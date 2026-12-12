// Servicio flows: guarda los flujos de cada organización y los de ejemplo.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/services/flows/app"
	"github.com/Mont-AR/botear/services/flows/migrations"
)

func main() {
	ctx := context.Background()
	token := os.Getenv("BOTEAR_INTERNAL_TOKEN")
	db, err := svc.OpenDB(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		slog.Error("base de datos", "error", err)
		os.Exit(1)
	}
	if err := svc.Migrate(ctx, db, migrations.FS); err != nil {
		slog.Error("migraciones", "error", err)
		os.Exit(1)
	}
	engineURL := svc.Env("ENGINE_URL", "http://engine:8081")
	a := &app.App{DB: db, Engine: svc.NewClient(engineURL, token)}
	// El chat de prueba puede esperar a un modelo de IA.
	a.Simulator = &svc.Client{BaseURL: engineURL, Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
	if err := a.SeedExamples(ctx); err != nil {
		slog.Error("flujos de ejemplo", "error", err)
		os.Exit(1)
	}
	// Sin BOTS_URL no se controla si un bot usa el flujo antes de borrarlo.
	if botsURL := os.Getenv("BOTS_URL"); botsURL != "" {
		bots := svc.NewClient(botsURL, token)
		a.BotUsage = func(ctx context.Context, orgID, flowID string) (int, error) {
			var res struct {
				Bots int `json:"bots"`
			}
			err := bots.Do(ctx, "GET", "/internal/orgs/"+url.PathEscape(orgID)+"/flows/"+url.PathEscape(flowID)+"/usage", nil, nil, &res)
			return res.Bots, err
		}
	}
	// Sin INTEGRATIONS_URL no se controla que las conexiones de los pasos de API existan.
	if integrationsURL := os.Getenv("INTEGRATIONS_URL"); integrationsURL != "" {
		integrations := svc.NewClient(integrationsURL, token)
		a.APIConnections = func(ctx context.Context, orgID string) ([]string, error) {
			var res struct {
				IDs []string `json:"ids"`
			}
			err := integrations.Do(ctx, "GET", "/internal/orgs/"+url.PathEscape(orgID)+"/api-connections", nil, nil, &res)
			return res.IDs, err
		}
	}
	// Sin AI_URL no se controla que las conexiones de los pasos de IA existan.
	if aiURL := os.Getenv("AI_URL"); aiURL != "" {
		ai := svc.NewClient(aiURL, token)
		a.AIConnections = func(ctx context.Context, orgID string) ([]string, error) {
			var res struct {
				IDs []string `json:"ids"`
			}
			err := ai.Do(ctx, "GET", "/internal/orgs/"+url.PathEscape(orgID)+"/ai-connections", nil, nil, &res)
			return res.IDs, err
		}
		// Crear un flujo conversando espera más que otras llamadas: lo corta el contexto del pedido.
		slow := &svc.Client{BaseURL: aiURL, Token: token, HTTP: &http.Client{}}
		a.Complete = func(ctx context.Context, orgID, connectionID string, req app.AIRequest) (string, error) {
			var res struct {
				Text string `json:"text"`
			}
			path := "/internal/orgs/" + url.PathEscape(orgID) + "/ai-connections/" + url.PathEscape(connectionID) + "/complete"
			err := slow.Do(ctx, "POST", path, nil, req, &res)
			if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", &app.AIError{Message: "The AI took too long to answer. Try again, or ask for a smaller flow."}
			}
			return res.Text, err
		}
	}
	// El servidor espera al chat de prueba y a la charla para crear flujos con la IA.
	svc.ServeWith("flows", ":"+svc.Env("PORT", "8084"), svc.RequireInternalToken(token, a.Routes()), app.AssistantBudget+10*time.Second)
}
