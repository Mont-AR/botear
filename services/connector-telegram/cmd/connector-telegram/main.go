// Conector de Telegram: cumple el contrato de canales v1.
package main

import (
	"log/slog"
	"net/http"
	"os"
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
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("connector-telegram terminó", "error", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
