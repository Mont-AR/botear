// Package app es la puerta de entrada de Botear: sirve el frontend, maneja la sesión y
// pasa cada pedido al servicio que corresponde con la identidad de quien lo hace.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// CookieName es la cookie de sesión.
const CookieName = "botear_session"

// ClientHeader lo manda el frontend en cada cambio. Un formulario de otro sitio no puede
// mandarlo sin una consulta previa (CORS), que el gateway no autoriza.
const ClientHeader = "X-Botear-Client"

// Upstreams son las URL internas de cada servicio.
type Upstreams struct {
	Users, Flows, Bots, Conversations, Integrations, AI, MCP string
}

// App es el gateway.
type App struct {
	Upstreams     Upstreams
	InternalToken string
	// StaticDir tiene el frontend compilado. Vacío: no se sirve.
	StaticDir string
	// SecureCookie marca la cookie como Secure (con HTTPS).
	SecureCookie bool
	// TrustProxy es cuántos proxies de confianza hay adelante (0: ninguno). Con eso se toma la IP
	// de quien pide de X-Forwarded-For.
	TrustProxy int
	// Mode es local o cloud. PublicURL es la dirección pública, sin barra al final. Las apps se
	// conectan al MCP con OAuth por esa dirección y, en local, también por esta computadora.
	Mode      string
	PublicURL string

	users         *svc.Client
	proxies       map[string]*httputil.ReverseProxy
	authLimit     *limiter
	registerLimit *limiter
	tokenLimit    *limiter
}

// Routes arma el manejador.
func (a *App) Routes() http.Handler {
	a.users = svc.NewClient(a.Upstreams.Users, a.InternalToken)
	a.authLimit = newLimiter(AuthBurst, AuthPerMinute)
	a.proxies = map[string]*httputil.ReverseProxy{}
	for name, raw := range map[string]string{"users": a.Upstreams.Users, "flows": a.Upstreams.Flows, "bots": a.Upstreams.Bots, "conversations": a.Upstreams.Conversations, "integrations": a.Upstreams.Integrations, "ai": a.Upstreams.AI, "mcp": a.Upstreams.MCP} {
		u, err := url.Parse(raw)
		if err != nil || raw == "" {
			slog.Error("gateway: URL de servicio inválida", "servicio", name)
			continue
		}
		a.proxies[name] = a.proxy(u)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		svc.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/setup", a.passPublic("/v1/setup"))
	mux.HandleFunc("POST /api/setup", a.limited(a.startSession("/v1/setup")))
	mux.HandleFunc("POST /api/login", a.limited(a.startSession("/v1/login")))
	mux.HandleFunc("POST /api/signup", a.limited(a.passPublic("/v1/signup")))
	mux.HandleFunc("POST /api/verify", a.limited(a.startSession("/v1/verify")))
	mux.HandleFunc("POST /api/verify/resend", a.limited(a.passPublic("/v1/verify/resend")))
	mux.HandleFunc("POST /api/password/forgot", a.limited(a.passPublic("/v1/password/forgot")))
	mux.HandleFunc("POST /api/password/reset", a.limited(a.startSession("/v1/password/reset")))
	// El enlace de invitación es público: con él se ve a qué organización se entra y se crea la cuenta.
	mux.HandleFunc("POST /api/invitations/lookup", a.limited(a.passPublic("/v1/invitations/lookup")))
	mux.HandleFunc("POST /api/invitations/accept", a.limited(a.startSession("/v1/invitations/accept")))
	mux.HandleFunc("POST /api/logout", a.logout)
	mux.HandleFunc("POST /api/session/organization", a.switchOrganization)
	mux.HandleFunc("/api/", a.api)
	mux.HandleFunc("POST /webhooks/{botId}", a.webhook)
	// Algunos servicios (Meta) verifican la URL con un GET antes de usarla.
	mux.HandleFunc("GET /webhooks/{botId}", a.webhook)
	mux.HandleFunc("/mcp", a.mcp)
	a.oauthRoutes(mux)
	mux.HandleFunc("/", a.static)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

// stripIdentity borra los encabezados internos que llegan de afuera.
func stripIdentity(h http.Header) {
	for k := range h {
		if strings.HasPrefix(strings.ToLower(k), "x-botear-") && !strings.EqualFold(k, ClientHeader) {
			h.Del(k)
		}
	}
}

func (a *App) proxy(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			// El pedido ya trae la identidad y el token que puso el gateway (ver forward).
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			slog.Warn("gateway: servicio no disponible", "error", err)
			svc.Error(w, http.StatusBadGateway, svc.CodeUnavailable, "A Botear service is not available. Try again in a moment.")
		},
	}
}

// forward manda el pedido a un servicio con la ruta dada y, si hay, la identidad.
func (a *App) forward(w http.ResponseWriter, r *http.Request, service, upstreamPath string, id *svc.Identity) {
	p := a.proxies[service]
	if p == nil {
		svc.Error(w, http.StatusBadGateway, svc.CodeUnavailable, "A Botear service is not available.")
		return
	}
	out := r.Clone(r.Context())
	stripIdentity(out.Header)
	// El proxy borra lo que nombre Connection: así, quien pide podría sacar la identidad.
	out.Header.Del("Connection")
	out.Header.Del("Cookie")
	out.Header.Set(svc.HeaderInternalToken, a.InternalToken)
	if service == "users" {
		// users limita los intentos de entrar por correo e IP.
		out.Header.Set(svc.HeaderClientIP, limitKey(a.clientIP(r)))
		if base := a.baseURL(r); base != "" {
			out.Header.Set(svc.HeaderBaseURL, base)
		}
	}
	if id != nil {
		svc.SetIdentity(out.Header, *id)
	}
	out.URL.Path = upstreamPath
	out.URL.RawPath = ""
	p.ServeHTTP(w, out)
}

func (a *App) passPublic(upstreamPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if unsafeMethod(r.Method) && r.Header.Get(ClientHeader) == "" {
			svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Missing client header.")
			return
		}
		a.forward(w, r, "users", upstreamPath, nil)
	}
}

// route dice a qué servicio va una ruta de /api/, por su primer segmento.
func route(rest string) (string, bool) {
	first, _, _ := strings.Cut(rest, "/")
	switch rest {
	case "oauth/check", "oauth/approve", "oauth/deny":
		// La pantalla de aprobar una app, con la sesión de este navegador.
		return "users", true
	}
	switch first {
	case "me", "members", "organization", "organizations", "roles", "invitations":
		return "users", true
	case "flows":
		return "flows", true
	case "bots", "services":
		return "bots", true
	case "conversations":
		return "conversations", true
	case "api-connections":
		return "integrations", true
	case "ai-connections":
		return "ai", true
	}
	return "", false
}

func (a *App) identity(r *http.Request) (svc.Identity, error) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return svc.Identity{}, &svc.CallError{Status: http.StatusUnauthorized, Code: svc.CodeUnauthorized, Message: "Sign in to continue."}
	}
	var id svc.Identity
	err = a.users.Do(r.Context(), http.MethodPost, "/internal/sessions/resolve", nil, map[string]string{"token": c.Value}, &id)
	return id, err
}

func unsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

func (a *App) api(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/")
	clean := path.Clean("/" + rest)
	if clean != "/"+strings.TrimSuffix(rest, "/") || strings.Contains(rest, "..") {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Not found.")
		return
	}
	service, ok := route(rest)
	if !ok {
		svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Not found.")
		return
	}
	if unsafeMethod(r.Method) && r.Header.Get(ClientHeader) == "" {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Missing client header.")
		return
	}
	id, err := a.identity(r)
	if err != nil {
		var call *svc.CallError
		if errors.As(err, &call) && call.Status == http.StatusUnauthorized {
			a.clearCookie(w)
		}
		svc.Pass(w, err)
		return
	}
	a.forward(w, r, service, "/v1/"+rest, &id)
}

func (a *App) setCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", Expires: expires,
		MaxAge: int(time.Until(expires).Seconds()), HttpOnly: true, Secure: a.SecureCookie, SameSite: http.SameSiteStrictMode,
	})
}

func (a *App) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.SecureCookie, SameSite: http.SameSiteStrictMode})
}

// startSession pasa setup, login, confirmar el correo o aceptar una invitación a users y guarda el token en la cookie.
// El token no llega al navegador en el cuerpo: el JavaScript nunca lo ve.
func (a *App) startSession(upstreamPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(ClientHeader) == "" {
			svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Missing client header.")
			return
		}
		var body json.RawMessage
		if !svc.Decode(w, r, &body) {
			return
		}
		var out struct {
			Token        string          `json:"token"`
			ExpiresAt    time.Time       `json:"expiresAt"`
			User         json.RawMessage `json:"user"`
			Organization json.RawMessage `json:"organization"`
		}
		ctx := svc.WithClientIP(r.Context(), limitKey(a.clientIP(r)))
		if err := a.users.Do(ctx, http.MethodPost, upstreamPath, nil, body, &out); err != nil {
			svc.Pass(w, err)
			return
		}
		// Si ya había otra sesión en este navegador, se cierra: la cookie nueva la reemplaza y
		// después ya no habría cómo cerrarla.
		if c, err := r.Cookie(CookieName); err == nil && c.Value != "" && c.Value != out.Token {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			if err := a.users.Do(ctx, http.MethodPost, "/internal/sessions/revoke", nil, map[string]string{"token": c.Value}, nil); err != nil {
				slog.Warn("gateway: no se pudo cerrar la sesión anterior", "error", err)
			}
			cancel()
		}
		a.setCookie(w, out.Token, out.ExpiresAt)
		svc.JSON(w, http.StatusOK, map[string]any{"user": out.User, "organization": out.Organization})
	}
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(ClientHeader) == "" {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Missing client header.")
		return
	}
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if err := a.users.Do(ctx, http.MethodPost, "/internal/sessions/revoke", nil, map[string]string{"token": c.Value}, nil); err != nil {
			slog.Warn("gateway: no se pudo cerrar la sesión", "error", err)
		}
	}
	a.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// switchOrganization pasa la sesión de este navegador a otra organización de la persona. La
// cookie no cambia: la misma sesión queda en la otra organización.
func (a *App) switchOrganization(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(ClientHeader) == "" {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Missing client header.")
		return
	}
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		svc.Error(w, http.StatusUnauthorized, svc.CodeUnauthorized, "Sign in to continue.")
		return
	}
	var in struct {
		OrgID string `json:"orgId"`
	}
	if !svc.Decode(w, r, &in) {
		return
	}
	var out json.RawMessage
	if err := a.users.Do(r.Context(), http.MethodPost, "/internal/sessions/switch", nil,
		map[string]string{"token": c.Value, "orgId": in.OrgID}, &out); err != nil {
		var call *svc.CallError
		if errors.As(err, &call) && call.Status == http.StatusUnauthorized {
			a.clearCookie(w)
		}
		svc.Pass(w, err)
		return
	}
	svc.JSON(w, http.StatusOK, out)
}

// mcp es el servidor MCP para usar Botear desde un harness (Claude, ChatGPT, Gemini y otros).
// Se entra con el token de una app conectada por OAuth o con uno personal, como Bearer y
// nunca con la cookie: así un sitio no puede usar la sesión del navegador. Un pedido de un navegador de otro sitio (Origin distinto) se rechaza.
func (a *App) mcp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		svc.Error(w, http.StatusMethodNotAllowed, svc.CodeInvalid, "Use POST.")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && !sameOrigin(origin, r.Host) {
		svc.Error(w, http.StatusForbidden, svc.CodeForbidden, "Requests from other sites are not allowed.")
		return
	}
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	token = strings.TrimSpace(token)
	if !strings.EqualFold(scheme, "Bearer") || token == "" {
		w.Header().Set("WWW-Authenticate", a.bearerChallenge(r, ""))
		svc.Error(w, http.StatusUnauthorized, svc.CodeUnauthorized, "Sign in to Botear from your tool, or send a token from Botear's settings as Authorization: Bearer <token>.")
		return
	}
	var id svc.Identity
	if err := a.users.Do(r.Context(), http.MethodPost, "/internal/tokens/resolve", nil, map[string]string{"token": token}, &id); err != nil {
		var call *svc.CallError
		if errors.As(err, &call) && call.Status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", a.bearerChallenge(r, "invalid_token"))
		}
		svc.Pass(w, err)
		return
	}
	r.Header.Del("Authorization")
	a.forward(w, r, "mcp", "/mcp", &id)
}

// bearerChallenge arma WWW-Authenticate. Con OAuth, dice dónde están los metadatos del recurso:
// así una app encuentra sola cómo pedir acceso (RFC 9728 §5.1).
func (a *App) bearerChallenge(r *http.Request, errCode string) string {
	v := `Bearer realm="Botear"`
	if errCode != "" {
		v += `, error="` + errCode + `"`
	}
	if base := a.baseURL(r); base != "" {
		v += `, resource_metadata="` + base + `/.well-known/oauth-protected-resource/mcp", scope="` + oauthScope + `"`
	}
	return v
}

// sameOrigin dice si un Origin es el de este mismo Botear.
func sameOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && strings.EqualFold(u.Host, host)
}

// webhook pasa el pedido crudo a conversations, que lo valida con el conector.
func (a *App) webhook(w http.ResponseWriter, r *http.Request) {
	a.forward(w, r, "conversations", "/webhooks/"+r.PathValue("botId"), nil)
}

// static sirve el frontend. Las rutas que no son archivos devuelven index.html.
func (a *App) static(w http.ResponseWriter, r *http.Request) {
	if a.StaticDir == "" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	file := filepath.Join(a.StaticDir, filepath.FromSlash(clean))
	if info, err := os.Stat(file); err == nil && !info.IsDir() {
		if strings.HasPrefix(clean, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFile(w, r, file)
		return
	}
	index, err := os.Open(filepath.Join(a.StaticDir, "index.html"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer index.Close()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.Copy(w, index)
}
