// Servicio conversations: recibe mensajes por webhook o consulta, responde con el flujo
// del bot y guarda las conversaciones.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/services/conversations/app"
	"github.com/Mont-AR/botear/services/conversations/migrations"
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
	// Un mensaje puede pasar por llamadas a APIs o a la IA: el motor tiene más tiempo que los demás servicios.
	engine := svc.NewClient(svc.Env("ENGINE_URL", "http://engine:8081"), token)
	engine.HTTP.Timeout = 90 * time.Second
	a := &app.App{
		DB:             db,
		Engine:         engine,
		ConnectorToken: svc.Env("BOTEAR_CONNECTOR_TOKEN", token),
		Deps: app.ServiceDeps{
			Bots:  svc.NewClient(svc.Env("BOTS_URL", "http://bots:8085"), token),
			Flows: svc.NewClient(svc.Env("FLOWS_URL", "http://flows:8084"), token),
			Users: svc.NewClient(svc.Env("USERS_URL", "http://users:8083"), token),
		},
	}
	every, err := time.ParseDuration(svc.Env("BOTEAR_POLL_INTERVAL", "2s"))
	if err != nil {
		slog.Error("BOTEAR_POLL_INTERVAL", "error", err)
		os.Exit(1)
	}
	pollCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	polling := make(chan struct{})
	go func() {
		defer close(polling)
		a.RunPoller(pollCtx, every)
	}()
	// Un webhook espera la respuesta del motor, que puede esperar a un modelo de IA.
	svc.ServeWith("conversations", ":"+svc.Env("PORT", "8086"), a.Routes(token), 100*time.Second)
	// Lo que ya se estaba respondiendo termina antes de salir.
	<-polling
}
