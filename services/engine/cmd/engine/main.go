// Servicio engine: valida flujos y calcula la respuesta a cada mensaje.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/Mont-AR/botear/services/engine/server"
)

func main() {
	addr := ":" + envOr("PORT", "8081")
	srv := &http.Server{
		Addr:              addr,
		Handler:           server.New(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
	}
	slog.Info("engine escuchando", "addr", addr)
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("engine terminó", "error", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
