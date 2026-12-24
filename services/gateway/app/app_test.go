package app

import (
	"encoding/json"
	"fmt"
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
	Path, Query, User, Org, Role, Token, Cookie, Spoof, Access, IP, Base string
}

func fakeService(t *testing.T, name string, got *[]seen) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = append(*got, seen{r.URL.Path, r.URL.RawQuery, r.Header.Get(svc.HeaderUser), r.Header.Get(svc.HeaderOrg), r.Header.Get(svc.HeaderRole), r.Header.Get(svc.HeaderInternalToken), r.Header.Get("Cookie"), r.Header.Get("X-Botear-Extra"), r.Header.Get(svc.HeaderAccess), r.Header.Get(svc.HeaderClientIP), r.Header.Get(svc.HeaderBaseURL)})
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
			svc.JSON(w, 200, svc.Identity{UserID: "u2", OrgID: "o1", Role: "member", Access: svc.Access{Permissions: []string{"flows.view"}}})
		case "/mcp":
			b, _ := io.ReadAll(r.Body)
			*got = append(*got, seen{Path: "body", Query: string(b), Token: r.Header.Get("Authorization")})
			svc.JSON(w, 200, map[string]string{"service": name})
		case "/v1/login", "/v1/setup", "/v1/invitations/accept", "/v1/verify":
			if r.Method == http.MethodGet {
				svc.JSON(w, 200, map[string]any{"needsSetup": true, "mode": "local"})
				return
			}
			svc.JSON(w, 200, map[string]any{"token": "good-session", "expiresAt": time.Now().Add(time.Hour), "user": map[string]string{"id": "u1"}, "organization": map[string]string{"name": "Org"}})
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

func newHarness(t *testing.T) *harness { return newHarnessWith(t, nil) }

func newHarnessWith(t *testing.T, configure func(*App)) *harness {
	h := &harness{t: t}
	users := fakeService(t, "users", &h.users)
	other := fakeService(t, "other", &h.other)
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>botear</html>"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log(1)"), 0o644)
	a := &App{Upstreams: Upstreams{Users: users.URL, Flows: other.URL, Bots: other.URL, Conversations: other.URL, Integrations: other.URL, AI: other.URL, MCP: other.URL}, InternalToken: "internal", StaticDir: dir}
	if configure != nil {
		configure(a)
	}
	h.h = a.Routes()
	return h
}

func (h *harness) req(method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	return h.reqHost("example.com", method, path, body, headers)
}

func (h *harness) reqHost(host, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = host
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

func TestEnlaceDeInvitacion(t *testing.T) {
	h := newHarness(t)
	// Ver la invitación no pide sesión ni pasa una identidad.
	if rec := h.req("POST", "/api/invitations/lookup", `{"token":"t"}`, map[string]string{svc.HeaderUser: "u_falso"}); rec.Code != 403 {
		t.Fatalf("lookup sin encabezado: %d", rec.Code)
	}
	if rec := h.req("POST", "/api/invitations/lookup", `{"token":"t"}`, map[string]string{svc.HeaderUser: "u_falso", ClientHeader: "web"}); rec.Code != 200 {
		t.Fatalf("lookup: %d", rec.Code)
	}
	if last := h.users[len(h.users)-1]; last.Path != "/v1/invitations/lookup" || last.User != "" {
		t.Fatalf("lookup llegó como %+v", last)
	}
	// Aceptarla abre la sesión en la cookie, sin mostrar el token.
	rec := h.req("POST", "/api/invitations/accept", `{"token":"t","name":"N","password":"12345678"}`, map[string]string{ClientHeader: "web"})
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "good-session") || len(rec.Result().Cookies()) != 1 {
		t.Fatalf("aceptar: %d %s", rec.Code, rec.Body.String())
	}
	// Si había otra sesión en el navegador, se cierra.
	h.req("POST", "/api/invitations/accept", `{"token":"t","name":"N","password":"12345678"}`, map[string]string{ClientHeader: "web", "Cookie": CookieName + "=sesion-vieja"})
	if last := h.users[len(h.users)-1]; last.Path != "/internal/sessions/revoke" {
		t.Fatalf("no cerró la sesión anterior: %+v", last)
	}
	if rec := h.req("POST", "/api/invitations/accept", `{}`, nil); rec.Code != 403 {
		t.Fatalf("aceptar sin encabezado: %d", rec.Code)
	}
	// El resto de /api/invitations pide sesión y va a users con la identidad.
	if rec := h.req("GET", "/api/invitations", "", nil); rec.Code != 401 {
		t.Fatalf("lista sin sesión: %d", rec.Code)
	}
	if rec := h.req("GET", "/api/invitations", "", session); rec.Code != 200 {
		t.Fatalf("lista: %d", rec.Code)
	}
	if last := h.users[len(h.users)-1]; last.Path != "/v1/invitations" || last.User != "u1" {
		t.Fatalf("lista llegó como %+v", last)
	}
}

func TestPasaIdentidadYBorraLaFalsa(t *testing.T) {
	h := newHarness(t)
	headers := map[string]string{"Cookie": session["Cookie"], svc.HeaderUser: "intruso", svc.HeaderRole: "owner", "X-Botear-Extra": "x", svc.HeaderInternalToken: "falso", svc.HeaderAccess: `{"permissions":["flows.delete"]}`}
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
	if got.Path != "/mcp" || got.User != "u2" || got.Org != "o1" || got.Role != "member" || got.Token != "internal" || got.Cookie != "" || !strings.Contains(got.Access, `"flows.view"`) {
		t.Fatalf("pedido al servicio: %+v", got)
	}
	if h.other[1].Query != body || h.other[1].Token != "" {
		t.Fatalf("cuerpo o Authorization: %+v", h.other[1])
	}
}

func TestRegistroYConfirmarCorreo(t *testing.T) {
	h := newHarness(t)
	web := map[string]string{ClientHeader: "web"}
	if rec := h.req("POST", "/api/signup", `{"email":"a@example.com"}`, nil); rec.Code != 403 {
		t.Fatalf("registro sin encabezado: %d", rec.Code)
	}
	if rec := h.req("POST", "/api/signup", `{"email":"a@example.com"}`, web); rec.Code != 200 || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("registro: %d", rec.Code)
	}
	if last := h.users[len(h.users)-1]; last.Path != "/v1/signup" || last.User != "" {
		t.Fatalf("registro llegó como %+v", last)
	}
	h.req("POST", "/api/verify/resend", `{"email":"a@example.com"}`, web)
	if last := h.users[len(h.users)-1]; last.Path != "/v1/verify/resend" {
		t.Fatalf("reenvío llegó como %+v", last)
	}
	// Confirmar abre la sesión en la cookie, sin mostrar el token.
	rec := h.req("POST", "/api/verify", `{"token":"t"}`, web)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "good-session") || len(rec.Result().Cookies()) != 1 {
		t.Fatalf("confirmar: %d %s", rec.Code, rec.Body.String())
	}
}

func TestLimitePorIP(t *testing.T) {
	h := newHarness(t)
	web := map[string]string{ClientHeader: "web"}
	for i := 0; i < AuthBurst; i++ {
		if rec := h.req("POST", "/api/login", `{"email":"a@example.com","password":"x"}`, web); rec.Code != 200 {
			t.Fatalf("pedido %d: %d", i, rec.Code)
		}
	}
	rec := h.req("POST", "/api/signup", `{}`, web)
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("después de la ráfaga: %d", rec.Code)
	}
	// Las rutas con sesión y la consulta del estado no cuentan.
	if rec := h.req("GET", "/api/setup", "", nil); rec.Code != 200 {
		t.Fatalf("estado: %d", rec.Code)
	}
	if rec := h.req("GET", "/api/me", "", session); rec.Code != 200 {
		t.Fatalf("con sesión: %d", rec.Code)
	}
}

func TestBaldeDeFichas(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newLimiter(2, 6)
	l.now = func() time.Time { return now }
	if ok, _ := l.allow("a"); !ok {
		t.Fatal("primera")
	}
	if ok, _ := l.allow("a"); !ok {
		t.Fatal("segunda")
	}
	ok, wait := l.allow("a")
	if ok || wait != 10*time.Second {
		t.Fatalf("tercera: %v %v", ok, wait)
	}
	if ok, _ := l.allow("b"); !ok {
		t.Fatal("otra IP")
	}
	now = now.Add(10 * time.Second)
	if ok, _ := l.allow("a"); !ok {
		t.Fatal("después de esperar")
	}
}

func TestIPDetrasDeUnProxy(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/login", nil)
	r.RemoteAddr = "10.0.0.5:4444"
	r.Header.Set("X-Forwarded-For", "1.1.1.1, 203.0.113.9")
	if ip := (&App{}).clientIP(r); ip != "10.0.0.5" {
		t.Fatalf("sin proxy: %s", ip)
	}
	if ip := (&App{TrustProxy: 1}).clientIP(r); ip != "203.0.113.9" {
		t.Fatalf("con un proxy: %s", ip)
	}
	// Con dos proxies, la última entrada la puso el segundo; la que vale es la anterior.
	r.Header.Add("X-Forwarded-For", "10.9.9.9")
	if ip := (&App{TrustProxy: 2}).clientIP(r); ip != "203.0.113.9" {
		t.Fatalf("con dos proxies: %s", ip)
	}
	if ip := (&App{TrustProxy: 5}).clientIP(r); ip != "10.0.0.5" {
		t.Fatalf("menos entradas que proxies: %s", ip)
	}
	r.Header.Set("X-Forwarded-For", "basura")
	if ip := (&App{TrustProxy: 1}).clientIP(r); ip != "10.0.0.5" {
		t.Fatalf("encabezado roto: %s", ip)
	}
}

func TestClaveDelLimite(t *testing.T) {
	if k := limitKey("203.0.113.9"); k != "203.0.113.9" {
		t.Fatalf("ipv4: %s", k)
	}
	a, b := limitKey("2001:db8:1:2:aaaa::1"), limitKey("2001:db8:1:2:bbbb::9")
	if a != b || a != "2001:db8:1:2::/64" {
		t.Fatalf("ipv6: %s %s", a, b)
	}
	if limitKey("2001:db8:1:3::1") == a {
		t.Fatal("otra red ipv6 comparte balde")
	}
}

func TestBaldeCompartidoSiHayDemasiadasIP(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newLimiter(1, 1)
	l.now = func() time.Time { return now }
	if ok, _ := l.allow("frenada"); !ok {
		t.Fatal("primera")
	}
	for i := 0; len(l.buckets) < maxTrackedIPs; i++ {
		l.buckets[fmt.Sprint("ip", i)] = &bucket{tokens: 0, last: now}
	}
	// Una IP nueva usa el balde compartido; la que ya estaba frenada sigue frenada.
	if ok, _ := l.allow("nueva"); !ok {
		t.Fatal("nueva")
	}
	if ok, _ := l.allow("otra-nueva"); ok {
		t.Fatal("el balde compartido no se gasta")
	}
	if ok, _ := l.allow("frenada"); ok {
		t.Fatal("la IP frenada se liberó")
	}
}

// Entre barridos se hace lugar olvidando solo baldes llenos, nunca uno que esté frenando.
func TestHacerLugarEntreBarridos(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newLimiter(2, 1)
	l.now = func() time.Time { return now }
	l.swept = now
	for i := 0; len(l.buckets) < maxTrackedIPs; i++ {
		tokens := 0.0
		if i%2 == 0 {
			tokens = 2
		}
		l.buckets[fmt.Sprint("ip", i)] = &bucket{tokens: tokens, last: now}
	}
	if ok, _ := l.allow("nueva"); !ok {
		t.Fatal("nueva")
	}
	if _, ok := l.buckets["nueva"]; !ok {
		t.Fatal("la IP nueva no tiene balde propio")
	}
	for k, b := range l.buckets {
		if k != "nueva" && b.tokens < 2 && b.tokens != 0 {
			t.Fatalf("%s cambió: %v", k, b.tokens)
		}
	}
	drained := 0
	for _, b := range l.buckets {
		if b.tokens == 0 {
			drained++
		}
	}
	if drained != maxTrackedIPs/2 {
		t.Fatalf("se olvidaron baldes frenados: quedan %d", drained)
	}
}

func TestPasaLaIPAUsers(t *testing.T) {
	h := newHarness(t)
	web := map[string]string{ClientHeader: "web", svc.HeaderClientIP: "6.6.6.6"}
	h.req("POST", "/api/login", `{"email":"a@example.com","password":"x"}`, web)
	h.req("POST", "/api/signup", `{}`, web)
	if len(h.users) != 2 {
		t.Fatalf("users recibió %d pedidos", len(h.users))
	}
	for _, s := range h.users {
		if s.IP == "" || s.IP == "6.6.6.6" {
			t.Fatalf("%s: IP %q", s.Path, s.IP)
		}
	}
}

func TestCambiarDeOrganizacion(t *testing.T) {
	h := newHarness(t)
	if rec := h.req("POST", "/api/session/organization", `{"orgId":"o2"}`, map[string]string{"Cookie": session["Cookie"]}); rec.Code != 403 {
		t.Fatalf("sin encabezado: %d", rec.Code)
	}
	if rec := h.req("POST", "/api/session/organization", `{"orgId":"o2"}`, map[string]string{ClientHeader: "web"}); rec.Code != 401 {
		t.Fatalf("sin sesión: %d", rec.Code)
	}
	n := len(h.users)
	rec := h.req("POST", "/api/session/organization", `{"orgId":"o2"}`, session)
	if rec.Code != 200 || len(h.users) != n+1 || h.users[n].Path != "/internal/sessions/switch" || h.users[n].Token != "internal" {
		t.Fatalf("cambiar: %d %+v", rec.Code, h.users[n:])
	}
	// La sesión sigue en la misma cookie: no se toca.
	if len(rec.Result().Cookies()) != 0 {
		t.Fatalf("cambió la cookie: %+v", rec.Result().Cookies())
	}
	// Crear otra organización va a users con la identidad.
	if rec := h.req("POST", "/api/organizations", `{"name":"Otra"}`, session); rec.Code != 200 {
		t.Fatalf("crear: %d", rec.Code)
	}
	if last := h.users[len(h.users)-1]; last.Path != "/v1/organizations" || last.User != "u1" {
		t.Fatalf("crear llegó como %+v", last)
	}
}
