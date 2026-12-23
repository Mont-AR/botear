package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// seen guarda lo que recibió un servicio falso.
type seen struct {
	Path, Query, User, Org, Role, Token, Cookie, Spoof string
}

func fakeService(t *testing.T, name string, got *[]seen) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = append(*got, seen{r.URL.Path, r.URL.RawQuery, r.Header.Get(svc.HeaderUser), r.Header.Get(svc.HeaderOrg), r.Header.Get(svc.HeaderRole), r.Header.Get(svc.HeaderInternalToken), r.Header.Get("Cookie"), r.Header.Get("X-Botear-Extra")})
		switch r.URL.Path {
		case "/internal/sessions/resolve":
			var in struct{ Token string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Token != "good-session" {
				svc.Error(w, 401, svc.CodeUnauthorized, "Your session expired. Sign in again.")
				return
			}
			svc.JSON(w, 200, svc.Identity{UserID: "u1", OrgID: "o1", Role: "owner"})
		case "/internal/tokens/resolve":
			var in struct{ Token string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Token != "btr_good" {
				svc.Error(w, 401, svc.CodeUnauthorized, "The token is not valid or has expired.")
				return
			}
			svc.JSON(w, 200, svc.Identity{UserID: "u2", OrgID: "o1", Role: "member"})
		case "/mcp":
			b, _ := io.ReadAll(r.Body)
			*got = append(*got, seen{Path: "body", Query: string(b), Token: r.Header.Get("Authorization")})
			svc.JSON(w, 200, map[string]string{"service": name})
		case "/v1/login", "/v1/setup":
			if r.Method == http.MethodGet {
				svc.JSON(w, 200, map[string]any{"needsSetup": true, "mode": "local"})
				return
			}
			svc.JSON(w, 200, map[string]any{"token": "good-session", "expiresAt": time.Now().Add(time.Hour), "user": map[string]string{"id": "u1"}, "settings": map[string]string{"name": "Negocio"}})
		default:
			svc.JSON(w, 200, map[string]string{"service": name})
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type harness struct {
	t     *testing.T
	h     http.Handler
	users []seen
	other []seen
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t}
	users := fakeService(t, "users", &h.users)
	other := fakeService(t, "other", &h.other)
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>botear</html>"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log(1)"), 0o644)
	a := &App{Upstreams: Upstreams{Users: users.URL, Flows: other.URL, Bots: other.URL, Conversations: other.URL, Integrations: other.URL, AI: other.URL, MCP: other.URL}, InternalToken: "internal", StaticDir: dir}
	h.h = a.Routes()
	return h
}

func (h *harness) req(method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, r)
	return rec
}

var session = map[string]string{"Cookie": CookieName + "=good-session", ClientHeader: "web"}

func TestLoginGuardaCookieSinMostrarToken(t *testing.T) {
	h := newHarness(t)
	rec := h.req("POST", "/api/login", `{"email":"a@b.c","password":"12345678"}`, map[string]string{ClientHeader: "web"})
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "good-session") {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	c := rec.Result().Cookies()
	if len(c) != 1 || c[0].Value != "good-session" || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie: %+v", c)
	}
	// Sin el encabezado del cliente, un formulario de otro sitio no puede iniciar sesión.
	if rec := h.req("POST", "/api/login", `{}`, nil); rec.Code != 403 {
		t.Fatalf("sin encabezado: %d", rec.Code)
	}
	if rec := h.req("GET", "/api/setup", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "needsSetup") {
		t.Fatalf("estado de setup: %d", rec.Code)
	}
}

func TestPasaIdentidadYBorraLaFalsa(t *testing.T) {
	h := newHarness(t)
	headers := map[string]string{"Cookie": session["Cookie"], svc.HeaderUser: "intruso", svc.HeaderRole: "owner", "X-Botear-Extra": "x", svc.HeaderInternalToken: "falso"}
	rec := h.req("GET", "/api/flows/f1?x=1", "", headers)
	if rec.Code != 200 {
		t.Fatalf("pedido: %d %s", rec.Code, rec.Body.String())
	}
	got := h.other[len(h.other)-1]
	want := seen{Path: "/v1/flows/f1", Query: "x=1", User: "u1", Org: "o1", Role: "owner", Token: "internal"}
	if got != want {
		t.Fatalf("recibió %+v, se esperaba %+v", got, want)
	}
	// Sin sesión, ni siquiera llega al servicio.
	n := len(h.other)
	if rec := h.req("GET", "/api/flows", "", map[string]string{svc.HeaderUser: "u1", svc.HeaderOrg: "o1"}); rec.Code != 401 || len(h.other) != n {
		t.Fatalf("sin sesión: %d", rec.Code)
	}
	// Una sesión vencida borra la cookie.
	rec = h.req("GET", "/api/me", "", map[string]string{"Cookie": CookieName + "=vieja"})
	if rec.Code != 401 || len(rec.Result().Cookies()) != 1 || rec.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("sesión vencida: %d %+v", rec.Code, rec.Result().Cookies())
	}
}

func TestCambiosExigenEncabezado(t *testing.T) {
	h := newHarness(t)
	if rec := h.req("POST", "/api/flows", `{"name":"x"}`, map[string]string{"Cookie": session["Cookie"]}); rec.Code != 403 {
		t.Fatalf("sin encabezado: %d", rec.Code)
	}
	if rec := h.req("POST", "/api/flows", `{"name":"x"}`, session); rec.Code != 200 {
		t.Fatalf("con encabezado: %d", rec.Code)
	}
	if rec := h.req("GET", "/api/nada", "", session); rec.Code != 404 {
		t.Fatalf("ruta desconocida: %d", rec.Code)
	}
	if rec := h.req("GET", "/api/flows/../internal/x", "", session); rec.Code == 200 {
		t.Fatalf("ruta con ..: %d", rec.Code)
	}
}

func TestLogout(t *testing.T) {
	h := newHarness(t)
	rec := h.req("POST", "/api/logout", "", session)
	if rec.Code != 204 || h.users[len(h.users)-1].Path != "/internal/sessions/revoke" || rec.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("logout: %d", rec.Code)
	}
}

func TestWebhookYArchivos(t *testing.T) {
	h := newHarness(t)
	rec := h.req("POST", "/webhooks/b1", `{}`, map[string]string{svc.HeaderOrg: "o9", "Cookie": session["Cookie"]})
	got := h.other[len(h.other)-1]
	if rec.Code != 200 || got.Path != "/webhooks/b1" || got.Org != "" || got.Cookie != "" {
		t.Fatalf("webhook: %d %+v", rec.Code, got)
	}
	// La verificación del webhook (GET) va a conversations, no al frontend.
	before := len(h.other)
	rec = h.req("GET", "/webhooks/b1?hub.challenge=1", "", nil)
	if rec.Code != 200 || len(h.other) != before+1 || h.other[before].Path != "/webhooks/b1" {
		t.Fatalf("verificación: %d %+v", rec.Code, h.other[before:])
	}
	rec = h.req("GET", "/assets/app.js", "", nil)
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != 200 || string(body) != "console.log(1)" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("archivo: %d %s", rec.Code, body)
	}
	rec = h.req("GET", "/flows/abc", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "botear") || rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("ruta del frontend: %d", rec.Code)
	}
	if rec := h.req("GET", "/../../etc/passwd", "", nil); strings.Contains(rec.Body.String(), "root:") {
		t.Fatal("salió de la carpeta del frontend")
	}
}

func TestMCPConToken(t *testing.T) {
	h := newHarness(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	// Sin token, o con la cookie de la sesión: no entra.
	for _, headers := range []map[string]string{nil, session, {"Authorization": "Basic abc"}, {"Authorization": "Bearer "}} {
		rec := h.req(http.MethodPost, "/mcp", body, headers)
		if rec.Code != 401 || !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Bearer") {
			t.Fatalf("%v: %d %q", headers, rec.Code, rec.Header().Get("WWW-Authenticate"))
		}
	}
	rec := h.req(http.MethodPost, "/mcp", body, map[string]string{"Authorization": "Bearer btr_bad"})
	if rec.Code != 401 || !strings.Contains(rec.Header().Get("WWW-Authenticate"), "invalid_token") {
		t.Fatalf("token malo: %d %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
	rec = h.req(http.MethodPost, "/mcp", body, map[string]string{"Authorization": "Bearer btr_good", "Origin": "https://evil.example"})
	if rec.Code != 403 {
		t.Fatalf("otro origen: %d", rec.Code)
	}
	if rec := h.req(http.MethodGet, "/mcp", "", map[string]string{"Authorization": "Bearer btr_good"}); rec.Code != 405 || rec.Header().Get("Allow") != "POST" {
		t.Fatalf("GET: %d", rec.Code)
	}
	h.other = nil
	rec = h.req(http.MethodPost, "/mcp", body, map[string]string{"Authorization": "bearer btr_good", "Origin": "http://example.com", "X-Botear-User": "admin", "Cookie": CookieName + "=good-session"})
	if rec.Code != 200 || len(h.other) != 2 {
		t.Fatalf("token bueno: %d %v", rec.Code, h.other)
	}
	got := h.other[0]
	if got.Path != "/mcp" || got.User != "u2" || got.Org != "o1" || got.Role != "member" || got.Token != "internal" || got.Cookie != "" {
		t.Fatalf("pedido al servicio: %+v", got)
	}
	if h.other[1].Query != body || h.other[1].Token != "" {
		t.Fatalf("cuerpo o Authorization: %+v", h.other[1])
	}
}
