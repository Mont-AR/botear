// Package svc reúne lo que comparten los servicios de Botear: respuestas JSON,
// identidad que agrega el gateway, llamadas internas, base de datos y arranque.
// No tiene lógica de negocio.
package svc

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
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
	HeaderAccess        = "X-Botear-Access"
	HeaderInternalToken = "X-Botear-Internal-Token"
	// HeaderBaseURL es la dirección con la que quien pide ve a esta instalación. Vacía si no se
	// conoce: sin ella no hay OAuth.
	HeaderBaseURL = "X-Botear-Base-URL"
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

// HeaderPrefix es el de los encabezados internos de Botear.
const HeaderPrefix = "X-Botear-"

// CleanText quita el carácter nulo, que PostgreSQL no guarda en un texto.
func CleanText(s string) string { return strings.ReplaceAll(s, "\x00", "") }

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
	CodeRateLimited  = "rate_limited"
)

// Error escribe un error con la forma {"error":{"code","message"}}.
func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// Decode lee un cuerpo JSON de hasta 1 MB, sin el carácter nulo de sus textos. Si falla, ya respondió.
func Decode(w http.ResponseWriter, r *http.Request, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err == nil {
		err = json.NewDecoder(bytes.NewReader(withoutNull(raw))).Decode(into)
	}
	if err != nil {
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

// withoutNull quita de un JSON el carácter nulo, que PostgreSQL rechaza en un texto y en un jsonb.
func withoutNull(raw []byte) []byte {
	null := []byte(`\u0000`)
	if !bytes.Contains(raw, null) {
		return raw
	}
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); {
		switch {
		case raw[i] != '\\' || i+1 == len(raw):
			out = append(out, raw[i])
			i++
		case bytes.HasPrefix(raw[i:], null):
			i += len(null)
		default: // otro escape: una barra escapada antes de u0000 es solo texto
			out = append(out, raw[i], raw[i+1])
			i += 2
		}
	}
	return out
}

// Identity es quién hace el pedido, según el gateway.
type Identity struct {
	UserID string `json:"userId"`
	OrgID  string `json:"orgId"`
	Role   string `json:"role"`
	// Access son los permisos de su rol. El dueño no los necesita: puede todo.
	Access Access `json:"access"`
}

// OwnerRole es el rol de quien creó la organización: puede todo.
const OwnerRole = "owner"

// IsOwner indica si es el dueño de la organización.
func (i Identity) IsOwner() bool { return i.Role == OwnerRole }

// Can dice si tiene el permiso. Para los de conversaciones alcanza con tenerlo en algún bot;
// para actuar sobre una conversación se usa CanOnBot.
func (i Identity) Can(permission string) bool {
	if i.IsOwner() {
		return true
	}
	if !IsConversationPermission(permission) {
		return contains(i.Access.Permissions, permission)
	}
	if contains(i.Access.ConversationDefault, permission) {
		return true
	}
	for _, list := range i.Access.ConversationOverrides {
		if contains(list, permission) {
			return true
		}
	}
	return false
}

// CanOnBot dice si tiene el permiso de conversaciones en ese bot.
func (i Identity) CanOnBot(permission, botID string) bool {
	if i.IsOwner() {
		return true
	}
	if list, ok := i.Access.ConversationOverrides[botID]; ok {
		return contains(list, permission)
	}
	return contains(i.Access.ConversationDefault, permission)
}

// BotsWith reparte los bots según el permiso: si vale por defecto, devuelve los bots donde no
// vale (excluded); si no, los únicos donde vale (only). Sirve para filtrar en la base de datos.
func (i Identity) BotsWith(permission string) (byDefault bool, ids []string) {
	byDefault = i.IsOwner() || contains(i.Access.ConversationDefault, permission)
	ids = []string{}
	if i.IsOwner() {
		return byDefault, ids
	}
	for bot, list := range i.Access.ConversationOverrides {
		if contains(list, permission) != byDefault {
			ids = append(ids, bot)
		}
	}
	return byDefault, ids
}

// Allowed responde 403 si no tiene el permiso.
func Allowed(w http.ResponseWriter, id Identity, permission string) bool {
	if id.Can(permission) {
		return true
	}
	Error(w, http.StatusForbidden, CodeForbidden, "You don't have permission to do this.")
	return false
}

// AllowedOnBot responde 403 si no tiene el permiso de conversaciones en ese bot.
func AllowedOnBot(w http.ResponseWriter, id Identity, permission, botID string) bool {
	if id.CanOnBot(permission, botID) {
		return true
	}
	Error(w, http.StatusForbidden, CodeForbidden, "You don't have permission to do this on this bot.")
	return false
}

// OwnerOnly responde 403 si no es el dueño.
func OwnerOnly(w http.ResponseWriter, id Identity) bool {
	if id.IsOwner() {
		return true
	}
	Error(w, http.StatusForbidden, CodeForbidden, "Only the organization owner can do this.")
	return false
}

// IdentityFrom lee la identidad que agregó el gateway. Si los permisos no se pueden leer, no tiene ninguno.
func IdentityFrom(r *http.Request) (Identity, bool) {
	id := Identity{UserID: r.Header.Get(HeaderUser), OrgID: r.Header.Get(HeaderOrg), Role: r.Header.Get(HeaderRole)}
	if raw := r.Header.Get(HeaderAccess); raw != "" && !id.IsOwner() {
		var access Access
		if json.Unmarshal([]byte(raw), &access) == nil {
			id.Access = access.Normalize()
		}
	}
	return id, id.UserID != "" && id.OrgID != ""
}

// SetIdentity pone la identidad en los encabezados de un pedido a otro servicio.
func SetIdentity(h http.Header, id Identity) {
	h.Set(HeaderUser, id.UserID)
	h.Set(HeaderOrg, id.OrgID)
	h.Set(HeaderRole, id.Role)
	h.Del(HeaderAccess)
	if !id.IsOwner() {
		if raw, err := json.Marshal(id.Access); err == nil {
			h.Set(HeaderAccess, string(raw))
		}
	}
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

// ShutdownTimeout es lo que esperan los pedidos en curso al apagar. Docker espera un poco más
// (stop_grace_period en deploy/docker-compose.yml).
const ShutdownTimeout = 25 * time.Second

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
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), ShutdownTimeout)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	slog.Info(name+" escuchando", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error(name+" terminó", "error", err)
		os.Exit(1)
	}
	// ListenAndServe vuelve apenas empieza el apagado: falta que terminen los pedidos en curso.
	<-done
}
