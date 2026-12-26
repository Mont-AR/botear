// Conector de Telegram: cumple el contrato de canales v1.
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

	"github.com/Mont-AR/botear/services/connector-telegram/connector"
	"github.com/Mont-AR/botear/services/connector-telegram/telegram"
)

func main() {
	addr := ":" + envOr("PORT", "8082")
	token := os.Getenv("BOTEAR_CONNECTOR_TOKEN")
	srv := &http.Server{
		Addr:              addr,
		Handler:           connector.New(telegram.NewClient(os.Getenv("TELEGRAM_API_URL")), token),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
	}
	slog.Info("connector-telegram escuchando", "addr", addr, "token", token != "")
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
		slog.Error("connector-telegram terminó", "error", err)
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
