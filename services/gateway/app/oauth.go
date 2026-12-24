package app

import (
	"net/http"
	"strings"

	"github.com/Mont-AR/botear/pkg/svc"
)

// OAuth del MCP en la nube. El gateway publica los metadatos (RFC 9728 y RFC 8414), manda a la
// persona a la pantalla de aprobar y pasa el registro y el endpoint de tokens a users, que guarda
// todo. Los clientes (ChatGPT, Claude web y otros) llaman desde sus servidores o desde un
// navegador: estas rutas no usan la cookie, así que aceptan pedidos de cualquier origen.
const (
	oauthScope = "mcp"
	// maxAuthorizeQuery acota lo que se pasa a la pantalla de aprobar.
	maxAuthorizeQuery = 8 << 10
	// Límites por IP: registrarse es público y barato de abusar; los tokens los piden los
	// servidores de cada app por muchas personas a la vez.
	RegisterBurst, RegisterPerMinute = 20, 10
	TokenBurst, TokenPerMinute       = 300, 300
)

// oauthOn dice si se ofrece OAuth: solo en la nube y con la dirección pública configurada.
func (a *App) oauthOn() bool { return a.Mode == "cloud" && a.PublicURL != "" }

func (a *App) publicURL() string { return strings.TrimRight(a.PublicURL, "/") }

// resourceMetadataURL es donde el cliente encuentra cómo pedir acceso al MCP.
func (a *App) resourceMetadataURL() string {
	return a.publicURL() + "/.well-known/oauth-protected-resource/mcp"
}

func (a *App) oauthRoutes(mux *http.ServeMux) {
	a.registerLimit = newLimiter(RegisterBurst, RegisterPerMinute)
	a.tokenLimit = newLimiter(TokenBurst, TokenPerMinute)
	mux.HandleFunc("/.well-known/oauth-protected-resource", a.cors(a.protectedResource))
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", a.cors(a.protectedResource))
	mux.HandleFunc("/.well-known/oauth-authorization-server", a.cors(a.authServerMetadata))
	mux.HandleFunc("GET /oauth/authorize", a.authorize)
	mux.HandleFunc("/oauth/register", a.cors(a.limitedBy(a.registerLimit, a.oauthPass("/v1/oauth/register"))))
	mux.HandleFunc("/oauth/token", a.cors(a.limitedBy(a.tokenLimit, a.oauthPass("/v1/oauth/token"))))
}

// cors deja que una app llame desde un navegador. Sin cookies ni credenciales: Allow-Origin *.
func (a *App) cors(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.oauthOn() {
			svc.Error(w, http.StatusNotFound, svc.CodeNotFound, "Not found.")
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, MCP-Protocol-Version")
		h.Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

func onlyMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method != method {
		w.Header().Set("Allow", method+", OPTIONS")
		svc.Error(w, http.StatusMethodNotAllowed, svc.CodeInvalid, "Use "+method+".")
		return false
	}
	return true
}

func (a *App) protectedResource(w http.ResponseWriter, r *http.Request) {
	if !onlyMethod(w, r, http.MethodGet) {
		return
	}
	svc.JSON(w, http.StatusOK, map[string]any{
		"resource":                 a.publicURL() + "/mcp",
		"resource_name":            "Botear",
		"authorization_servers":    []string{a.publicURL()},
		"scopes_supported":         []string{oauthScope},
		"bearer_methods_supported": []string{"header"},
	})
}

func (a *App) authServerMetadata(w http.ResponseWriter, r *http.Request) {
	if !onlyMethod(w, r, http.MethodGet) {
		return
	}
	base := a.publicURL()
	svc.JSON(w, http.StatusOK, map[string]any{
		"issuer":                                         base,
		"authorization_endpoint":                         base + "/oauth/authorize",
		"token_endpoint":                                 base + "/oauth/token",
		"registration_endpoint":                          base + "/oauth/register",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"scopes_supported":                               []string{oauthScope},
		"authorization_response_iss_parameter_supported": true,
	})
}

// authorize manda al navegador a la pantalla de aprobar con los mismos parámetros. La pantalla es
// parte del frontend: ahí la persona entra si hace falta, ve qué app pide acceso y a qué sitio
// vuelve, y elige la organización.
func (a *App) authorize(w http.ResponseWriter, r *http.Request) {
	if !a.oauthOn() {
		http.NotFound(w, r)
		return
	}
	if len(r.URL.RawQuery) > maxAuthorizeQuery {
		svc.Error(w, http.StatusRequestURITooLong, svc.CodeInvalid, "The authorization request is too long.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/#/authorize?"+r.URL.RawQuery, http.StatusFound)
}

// oauthPass pasa el pedido a users tal cual: el registro va en JSON y los tokens en un formulario.
func (a *App) oauthPass(upstreamPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !onlyMethod(w, r, http.MethodPost) {
			return
		}
		a.forward(w, r, "users", upstreamPath, nil)
	}
}
