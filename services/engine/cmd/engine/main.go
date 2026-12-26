// Servicio engine: valida flujos y calcula la respuesta a cada mensaje.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Mont-AR/botear/services/engine/server"
)

func main() {
	addr := ":" + envOr("PORT", "8081")
	srv := &http.Server{
		Addr: addr,
		Handler: server.New(&server.Remote{
			IntegrationsURL: envOr("INTEGRATIONS_URL", "http://integrations:8087"),
			AIURL:           envOr("AI_URL", "http://ai:8088"),
			InternalToken:   os.Getenv("BOTEAR_INTERNAL_TOKEN"),
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		// Un mensaje puede encadenar hasta 5 llamadas a APIs, o esperar a un modelo de IA.
		WriteTimeout: 90 * time.Second,
	}
	slog.Info("engine escuchando", "addr", addr)
	// Al apagar, espera a que terminen los pedidos en curso.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("engine terminó", "error", err)
		os.Exit(1)
	}
	<-done
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
