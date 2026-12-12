// Package svc reúne lo que comparten los servicios de Botear: respuestas JSON,
// identidad que agrega el gateway, llamadas internas, base de datos y arranque.
// No tiene lógica de negocio.
package svc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// MaxBodyBytes es el tamaño máximo de un pedido.
const MaxBodyBytes = 1 << 20

// Encabezados que agrega el gateway. Cualquier otro origen los pierde en el gateway.
const (
	HeaderUser          = "X-Botear-User"
	HeaderOrg           = "X-Botear-Org"
	HeaderRole          = "X-Botear-Role"
	HeaderInternalToken = "X-Botear-Internal-Token"
)

// Env devuelve una variable de entorno o un valor por defecto.
func Env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// NewID arma un id aleatorio con prefijo, por ejemplo "f_3a9c…".
func NewID(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// JSON escribe una respuesta JSON.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// Códigos de error que entiende el frontend.
const (
	CodeInvalid      = "invalid"
	CodeNotFound     = "not_found"
	CodeForbidden    = "forbidden"
	CodeConflict     = "conflict"
	CodeUnauthorized = "unauthorized"
	CodeUnavailable  = "unavailable"
)

// Error escribe un error con la forma {"error":{"code","message"}}.
func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// Decode lee un cuerpo JSON de hasta 1 MB. Si falla, ya respondió.
func Decode(w http.ResponseWriter, r *http.Request, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			Error(w, http.StatusRequestEntityTooLarge, CodeInvalid, "The request is over 1 MB.")
		} else {
			Error(w, http.StatusBadRequest, CodeInvalid, "The request body is not valid JSON.")
		}
		return false
	}
	return true
}

// Identity es quién hace el pedido, según el gateway.
type Identity struct {
	UserID string `json:"userId"`
	OrgID  string `json:"orgId"`
	Role   string `json:"role"`
}

// IsOwner indica si es el dueño de la organización.
func (i Identity) IsOwner() bool { return i.Role == "owner" }

// IdentityFrom lee la identidad que agregó el gateway.
func IdentityFrom(r *http.Request) (Identity, bool) {
	id := Identity{UserID: r.Header.Get(HeaderUser), OrgID: r.Header.Get(HeaderOrg), Role: r.Header.Get(HeaderRole)}
	return id, id.UserID != "" && id.OrgID != ""
}

// Authed exige identidad en el pedido.
func Authed(next func(http.ResponseWriter, *http.Request, Identity)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := IdentityFrom(r)
		if !ok {
			Error(w, http.StatusUnauthorized, CodeUnauthorized, "Sign in to continue.")
			return
		}
		next(w, r, id)
	}
}

// RequireInternalToken exige el token interno en todo salvo /healthz.
// Así, solo el gateway y los otros servicios pueden llamar a un servicio.
func RequireInternalToken(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(r.Header.Get(HeaderInternalToken))) != 1 {
			Error(w, http.StatusUnauthorized, CodeUnauthorized, "Missing internal token.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Health agrega GET /healthz.
func Health(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

// Serve levanta el servidor y lo apaga ordenadamente con SIGINT o SIGTERM.
// Cada respuesta tiene hasta 30 segundos.
func Serve(name, addr string, handler http.Handler) {
	ServeWith(name, addr, handler, 30*time.Second)
}

// ServeWith es Serve con otro tiempo máximo por respuesta, para servicios que esperan a un
// modelo de IA.
func ServeWith(name, addr string, handler http.Handler, write time.Duration) {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      write,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	slog.Info(name+" escuchando", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error(name+" terminó", "error", err)
		os.Exit(1)
	}
}
