// Conector de WhatsApp (Cloud API de Meta): cumple el contrato de canales v1.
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

	"github.com/Mont-AR/botear/services/connector-whatsapp/connector"
	"github.com/Mont-AR/botear/services/connector-whatsapp/whatsapp"
)

func main() {
	addr := ":" + envOr("PORT", "8089")
	token := os.Getenv("BOTEAR_CONNECTOR_TOKEN")
	srv := &http.Server{
		Addr:              addr,
		Handler:           connector.New(whatsapp.NewClient(os.Getenv("WHATSAPP_API_URL")), token),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	slog.Info("connector-whatsapp escuchando", "addr", addr, "token", token != "")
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
		slog.Error("connector-whatsapp terminó", "error", err)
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
