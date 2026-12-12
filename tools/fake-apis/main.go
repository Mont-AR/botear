// fake-apis imita las APIs externas que usa Botear, para probarlo de punta a punta sin
// claves reales. Nunca se usa en producción.
//
//	GET /stock   API de ejemplo de un negocio. Pide "Authorization: Bearer <FAKE_API_KEY>".
//	GET /test/calls  pedidos que recibió, sin los encabezados.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"
)

type state struct {
	mu    sync.Mutex
	key   string
	calls []map[string]string
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *state) record(r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, map[string]string{"method": r.Method, "path": r.URL.RequestURI()})
}

func (s *state) stock(w http.ResponseWriter, r *http.Request) {
	s.record(r)
	if r.Header.Get("Authorization") != "Bearer "+s.key {
		reply(w, http.StatusUnauthorized, map[string]string{"error": "invalid key"})
		return
	}
	reply(w, http.StatusOK, map[string]any{"items": []map[string]any{
		{"name": "Mate de calabaza", "stock": 12},
		{"name": "Bombilla de alpaca", "stock": 4},
	}})
}

func (s *state) list(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply(w, http.StatusOK, map[string]any{"calls": s.calls})
}

// Handler arma el servidor con la clave que aceptan las APIs simuladas.
func Handler(key string) http.Handler {
	s := &state{key: key, calls: []map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stock", s.stock)
	mux.HandleFunc("GET /test/calls", s.list)
	return mux
}

func main() {
	key := os.Getenv("FAKE_API_KEY")
	if key == "" {
		log.Fatal("falta FAKE_API_KEY")
	}
	addr := ":" + envOr("PORT", "8091")
	log.Printf("fake-apis escuchando en %s", addr)
	log.Fatal(http.ListenAndServe(addr, Handler(key)))
}

func envOr(k, v string) string {
	if x := os.Getenv(k); x != "" {
		return x
	}
	return v
}
