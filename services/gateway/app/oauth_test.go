package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func cloudHarness(t *testing.T) *harness {
	return newHarnessWith(t, func(a *App) { a.Mode, a.PublicURL = "cloud", "https://botear.example" })
}

func TestOAuthSoloEnLaNube(t *testing.T) {
	h := newHarness(t)
	for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-authorization-server", "/oauth/authorize?client_id=x"} {
		if rec := h.req("GET", p, "", nil); rec.Code != 404 {
			t.Errorf("%s en local: %d", p, rec.Code)
		}
	}
	if rec := h.req("POST", "/oauth/token", "grant_type=x", nil); rec.Code != 404 {
		t.Errorf("tokens en local: %d", rec.Code)
	}
	// Sin OAuth, el 401 del MCP no manda a buscar metadatos.
	if rec := h.req("POST", "/mcp", "{}", nil); strings.Contains(rec.Header().Get("WWW-Authenticate"), "resource_metadata") {
		t.Errorf("WWW-Authenticate en local: %q", rec.Header().Get("WWW-Authenticate"))
	}
}

func TestOAuthMetadatosYRutas(t *testing.T) {
	h := cloudHarness(t)
	rec := h.req("POST", "/mcp", "{}", nil)
	if rec.Code != 401 || !strings.Contains(rec.Header().Get("WWW-Authenticate"), `resource_metadata="https://botear.example/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("401 del MCP: %d %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
	for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		rec := h.req("GET", p, "", nil)
		var meta map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &meta)
		if rec.Code != 200 || meta["resource"] != "https://botear.example/mcp" || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("%s: %d %v", p, rec.Code, meta)
		}
	}
	rec = h.req("GET", "/.well-known/oauth-authorization-server", "", nil)
	var as map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &as)
	if as["issuer"] != "https://botear.example" || as["token_endpoint"] != "https://botear.example/oauth/token" ||
		as["code_challenge_methods_supported"].([]any)[0] != "S256" {
		t.Fatalf("metadatos del servidor: %v", as)
	}
	// Preflight de CORS, sin cookies.
	if rec := h.req("OPTIONS", "/oauth/token", "", map[string]string{"Origin": "https://inspector.example"}); rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("preflight: %d %v", rec.Code, rec.Header())
	}

	// Autorizar lleva a la pantalla del frontend con los mismos parámetros.
	rec = h.req("GET", "/oauth/authorize?response_type=code&client_id=cli_1&state=a%2Fb", "", nil)
	if rec.Code != 302 || rec.Header().Get("Location") != "/#/authorize?response_type=code&client_id=cli_1&state=a%2Fb" {
		t.Fatalf("authorize: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := h.req("GET", "/oauth/authorize?x="+strings.Repeat("a", maxAuthorizeQuery), "", nil); rec.Code != http.StatusRequestURITooLong {
		t.Errorf("pedido largo: %d", rec.Code)
	}

	// El registro y los tokens van a users tal cual, sin cookie ni identidad.
	h.users = nil
	rec = h.req("POST", "/oauth/token", "grant_type=refresh_token&refresh_token=bor_x", map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Cookie": CookieName + "=good-session"})
	if rec.Code != 200 || len(h.users) != 1 || h.users[0].Path != "/v1/oauth/token" || h.users[0].User != "" || h.users[0].Cookie != "" {
		t.Fatalf("tokens: %d %+v", rec.Code, h.users)
	}
	if rec := h.req("GET", "/oauth/token", "", nil); rec.Code != 405 {
		t.Errorf("GET de tokens: %d", rec.Code)
	}
	h.users = nil
	if rec := h.req("POST", "/oauth/register", `{"redirect_uris":["https://a.example/cb"]}`, nil); rec.Code != 200 || h.users[0].Path != "/v1/oauth/register" {
		t.Fatalf("registro: %d %+v", rec.Code, h.users)
	}

	// La pantalla de aprobar usa la sesión, como el resto de /api; las demás rutas de OAuth no.
	h.users = nil
	if rec := h.req("POST", "/api/oauth/approve", `{}`, session); rec.Code != 200 || h.users[len(h.users)-1].Path != "/v1/oauth/approve" || h.users[len(h.users)-1].User != "u1" {
		t.Fatalf("aprobar: %d %+v", rec.Code, h.users)
	}
	if rec := h.req("POST", "/api/oauth/approve", `{}`, map[string]string{"Cookie": CookieName + "=good-session"}); rec.Code != 403 {
		t.Errorf("aprobar sin el encabezado del cliente: %d", rec.Code)
	}
	if rec := h.req("POST", "/api/oauth/token", `{}`, session); rec.Code != 404 {
		t.Errorf("/api/oauth/token: %d", rec.Code)
	}
}

func TestLimiteDelRegistroDeApps(t *testing.T) {
	h := cloudHarness(t)
	for i := 0; i < RegisterBurst; i++ {
		if rec := h.req("POST", "/oauth/register", `{}`, nil); rec.Code != 200 {
			t.Fatalf("registro %d: %d", i, rec.Code)
		}
	}
	if rec := h.req("POST", "/oauth/register", `{}`, nil); rec.Code != 429 {
		t.Fatalf("después de la ráfaga: %d", rec.Code)
	}
	// El endpoint de tokens tiene su propio balde.
	if rec := h.req("POST", "/oauth/token", "", nil); rec.Code != 200 {
		t.Fatalf("tokens: %d", rec.Code)
	}
}
