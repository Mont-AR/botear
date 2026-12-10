// Package example es un servicio mínimo que muestra cómo se usa pkg/config.
package example

import (
	"encoding/json"
	"net/http"

	"github.com/Mont-AR/botear/pkg/config"
)

// NewHandler devuelve el router del servicio.
func NewHandler(cfg config.Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "mode": string(cfg.Mode)})
	})
	return mux
}
