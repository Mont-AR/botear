package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/pkg/svc/oauth"
	"github.com/Mont-AR/botear/pkg/svc/svctest"
	"github.com/Mont-AR/botear/services/users/migrations"
)

const verifier = "una-verificacion-pkce-bastante-larga-para-el-test-0123456789"

// install es una instalación local con su dueño, detrás de un gateway en localhost:8080.
type install struct {
	t *testing.T
	// plain es el servicio sin la dirección que agrega el gateway.
	h, plain http.Handler
	app      *App
	owner    svc.Identity
}

func newInstall(t *testing.T) *install {
	t.Helper()
	a := &App{DB: svctest.DB(t, migrations.FS), Mode: "local"}
	plain := a.Routes()
	tm := &install{t: t, app: a, plain: plain, h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set(svc.HeaderBaseURL, "http://localhost:8080")
		plain.ServeHTTP(w, r)
	})}
	code, out := do(t, tm.h, "POST", "/v1/setup", owner, nil)
	if code != 201 {
		t.Fatalf("setup: %d %v", code, out)
	}
	_, id := do(t, tm.h, "POST", "/internal/sessions/resolve", `{"token":"`+out["token"].(string)+`"}`, nil)
	tm.owner = svc.Identity{UserID: id["userId"].(string), OrgID: id["orgId"].(string), Role: id["role"].(string)}
	return tm
}

func challenge(v string) string {
	sum := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// tokenForm llama al endpoint de tokens con un formulario, como los clientes de OAuth.
func (tm *install) tokenForm(form url.Values) (int, map[string]any) {
	tm.t.Helper()
	req := httptest.NewRequest("POST", "/v1/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	tm.h.ServeHTTP(rec, req)
	if rec.Header().Get("Cache-Control") != "no-store" {
		tm.t.Errorf("el endpoint de tokens tiene que decir no-store")
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (tm *install) resolveToken(token string) int {
	tm.t.Helper()
	code, _ := do(tm.t, tm.h, "POST", "/internal/tokens/resolve", `{"token":"`+token+`"}`, nil)
	return code
}

func authBody(clientID, redirect, extra string) string {
	return `{"responseType":"code","clientId":"` + clientID + `","redirectUri":"` + redirect + `","codeChallenge":"` + challenge(verifier) +
		`","codeChallengeMethod":"S256","state":"xyz","scope":"mcp","resource":"http://localhost:8080/mcp"` + extra + `}`
}

func TestOAuthDelMCP(t *testing.T) {
	tm := newInstall(t)
	const redirect = "http://127.0.0.1:19876/callback"
	register := `{"client_name":"OpenCode","redirect_uris":["` + redirect + `"],"grant_types":["authorization_code","refresh_token"],"token_endpoint_auth_method":"none"}`
	// Sin la dirección que pone el gateway no hay OAuth.
	if code, _ := do(t, tm.plain, "POST", "/v1/oauth/register", register, nil); code != 404 {
		t.Fatalf("registro sin dirección: %d", code)
	}

	for _, bad := range []string{
		`{"redirect_uris":["http://evil.example/cb"]}`,
		`{"redirect_uris":["https://a.example/cb#x"]}`,
		`{"redirect_uris":["javascript:alert(1)"]}`,
		`{"redirect_uris":["file:///etc/passwd"]}`,
		`{"redirect_uris":["https://user:pass@a.example/cb"]}`,
		`{"redirect_uris":[]}`,
		`{"redirect_uris":["https://a.example/cb"],"grant_types":["client_credentials"]}`,
	} {
		if code, out := do(t, tm.h, "POST", "/v1/oauth/register", bad, nil); code != 400 || out["error"] == nil {
			t.Errorf("registro %s: %d %v", bad, code, out)
		}
	}
	for _, ok := range []string{"http://127.0.0.1:3334/cb", "cursor://anysphere.cursor-retrieval/oauth/callback", "com.example.app:/cb"} {
		if code, out := do(t, tm.h, "POST", "/v1/oauth/register", `{"redirect_uris":["`+ok+`"]}`, nil); code != 201 {
			t.Errorf("registro de %s: %d %v", ok, code, out)
		}
	}
	code, reg := do(t, tm.h, "POST", "/v1/oauth/register", register, nil)
	if code != 201 || reg["token_endpoint_auth_method"] != "none" || reg["client_secret"] != nil {
		t.Fatalf("registro: %d %v", code, reg)
	}
	client := reg["client_id"].(string)

	// La pantalla de aprobar valida el pedido antes de mostrar nada.
	for name, body := range map[string]string{
		"cliente":   authBody("cli_otro", redirect, ""),
		"vuelta":    authBody(client, "https://evil.example/cb", ""),
		"pkce":      strings.Replace(authBody(client, redirect, ""), `"S256"`, `"plain"`, 1),
		"recurso":   strings.Replace(authBody(client, redirect, ""), "localhost:8080/mcp", "otro.example/mcp", 1),
		"respuesta": strings.Replace(authBody(client, redirect, ""), `"responseType":"code"`, `"responseType":"token"`, 1),
	} {
		if code, _ := do(t, tm.h, "POST", "/v1/oauth/check", body, &tm.owner); code != 400 {
			t.Errorf("check con %s mal: %d", name, code)
		}
	}
	code, info := do(t, tm.h, "POST", "/v1/oauth/check", authBody(client, redirect, ""), &tm.owner)
	if code != 200 || info["clientName"] != "OpenCode" || info["redirectHost"] != "127.0.0.1:19876" {
		t.Fatalf("check: %d %v", code, info)
	}
	// Rechazar vuelve con access_denied.
	_, denied := do(t, tm.h, "POST", "/v1/oauth/deny", authBody(client, redirect, ""), &tm.owner)
	if to, _ := url.Parse(denied["redirectTo"].(string)); to.Query().Get("error") != "access_denied" || to.Query().Get("state") != "xyz" {
		t.Errorf("rechazar: %v", denied)
	}
	// No se aprueba para una organización ajena.
	if code, _ := do(t, tm.h, "POST", "/v1/oauth/approve", authBody(client, redirect, `,"orgId":"org_ajena"`), &tm.owner); code != 404 {
		t.Errorf("organización ajena: %d", code)
	}

	approve := func() string {
		t.Helper()
		code, out := do(t, tm.h, "POST", "/v1/oauth/approve", authBody(client, redirect, ""), &tm.owner)
		if code != 200 {
			t.Fatalf("aprobar: %d %v", code, out)
		}
		to, _ := url.Parse(out["redirectTo"].(string))
		if to.Host != "127.0.0.1:19876" || to.Query().Get("state") != "xyz" || to.Query().Get("iss") != "http://localhost:8080" {
			t.Fatalf("vuelta: %s", to)
		}
		return to.Query().Get("code")
	}
	exchange := func(code, v string) (int, map[string]any) {
		return tm.tokenForm(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect},
			"client_id": {client}, "code_verifier": {v}, "resource": {"http://localhost:8080/mcp"}})
	}

	authCode := approve()
	if status, out := exchange(authCode, verifier+"x"); status != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("verificador equivocado: %d %v", status, out)
	}
	status, tokens := exchange(authCode, verifier)
	if status != 200 || tokens["token_type"] != "Bearer" || !strings.HasPrefix(tokens["access_token"].(string), oauth.AccessTokenPrefix) {
		t.Fatalf("cambiar el código: %d %v", status, tokens)
	}
	access, refresh := tokens["access_token"].(string), tokens["refresh_token"].(string)
	_, resolved := do(t, tm.h, "POST", "/internal/tokens/resolve", `{"token":"`+access+`"}`, nil)
	if resolved["orgId"] != tm.owner.OrgID || resolved["userId"] != tm.owner.UserID {
		t.Fatalf("el token no da la identidad: %v", resolved)
	}
	// Volver a usar el código corta la conexión que salió de él.
	if status, _ := exchange(authCode, verifier); status != 400 {
		t.Errorf("código usado dos veces: %d", status)
	}
	if tm.resolveToken(access) != 401 {
		t.Error("el código reusado no cortó la conexión")
	}

	// Una conexión nueva: renovar rota los dos tokens.
	_, tokens = exchange(approve(), verifier)
	access, refresh = tokens["access_token"].(string), tokens["refresh_token"].(string)
	renew := func(rt, cid string) (int, map[string]any) {
		return tm.tokenForm(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}, "client_id": {cid}})
	}
	if status, _ := renew(refresh, "cli_otro"); status != 400 {
		t.Errorf("renovar con otro cliente: %d", status)
	}
	status, renewed := renew(refresh, client)
	if status != 200 || renewed["refresh_token"] == refresh {
		t.Fatalf("renovar: %d %v", status, renewed)
	}
	if tm.resolveToken(access) != 401 || tm.resolveToken(renewed["access_token"].(string)) != 200 {
		t.Error("renovar no cambió el token de acceso")
	}
	// Si la respuesta se perdió y la app reintenta enseguida con el anterior, recibe los mismos tokens.
	status, retried := renew(refresh, client)
	if status != 200 || retried["access_token"] != renewed["access_token"] || retried["refresh_token"] != renewed["refresh_token"] {
		t.Fatalf("reintento dentro de la gracia: %d %v", status, retried)
	}
	// Pasado ese rato, que vuelva a llegar uno ya usado corta la conexión, aunque haya rotado más veces.
	if status, retried = renew(retried["refresh_token"].(string), client); status != 200 {
		t.Fatalf("segunda renovación: %d", status)
	}
	if _, err := tm.app.DB.Exec(context.Background(), `UPDATE oauth_used_refresh_tokens SET used_at = now() - interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	if status, _ := renew(refresh, client); status != 400 {
		t.Errorf("renovación reusada: %d", status)
	}
	if tm.resolveToken(retried["access_token"].(string)) != 401 {
		t.Error("la renovación reusada no cortó la conexión")
	}

	// Lista y desconectar, solo de la persona y su organización.
	_, tokens = exchange(approve(), verifier)
	_, list := do(t, tm.h, "GET", "/v1/me/apps", "", &tm.owner)
	apps := list["apps"].([]any)
	if len(apps) != 1 || apps[0].(map[string]any)["name"] != "OpenCode" {
		t.Fatalf("apps: %v", list)
	}
	appID := apps[0].(map[string]any)["id"].(string)
	other := svc.Identity{UserID: "u_otra", OrgID: tm.owner.OrgID, Role: "member"}
	if code, _ := do(t, tm.h, "DELETE", "/v1/me/apps/"+appID, "", &other); code != 404 {
		t.Errorf("otra persona desconecta: %d", code)
	}
	if code, _ := do(t, tm.h, "DELETE", "/v1/me/apps/"+appID, "", &tm.owner); code != 204 {
		t.Errorf("desconectar: %d", code)
	}
	if tm.resolveToken(tokens["access_token"].(string)) != 401 {
		t.Error("desconectar no cortó el token")
	}
	if status, out := tm.tokenForm(url.Values{"grant_type": {"password"}, "client_id": {client}}); status != 400 || out["error"] != "unsupported_grant_type" {
		t.Errorf("otro grant: %d %v", status, out)
	}
}

func TestLimpiezaDeApps(t *testing.T) {
	tm := newInstall(t)
	ctx := context.Background()
	if _, err := tm.app.DB.Exec(ctx, `INSERT INTO oauth_clients (id, name, redirect_uris, created_at, last_used_at) VALUES
		('nueva', 'x', '{}', now(), NULL), ('abandonada', 'x', '{}', now() - interval '31 days', NULL),
		('usada', 'x', '{}', now() - interval '1 year', now() - interval '31 days'), ('vieja', 'x', '{}', now() - interval '1 year', now() - interval '200 days')`); err != nil {
		t.Fatal(err)
	}
	if err := tm.app.OAuth().Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := tm.app.DB.QueryRow(ctx, `SELECT string_agg(id, ',' ORDER BY id) FROM oauth_clients`).Scan(&left); err != nil || left != "nueva,usada" {
		t.Errorf("quedaron %q (%v)", left, err)
	}
}

// Una app que se vuelve a conectar varias veces a la vez no traba la base ni deja dos conexiones.
func TestConexionesALaVez(t *testing.T) {
	tm := newInstall(t)
	const redirect = "http://127.0.0.1:19876/callback"
	_, reg := do(t, tm.h, "POST", "/v1/oauth/register", `{"redirect_uris":["`+redirect+`"]}`, nil)
	client := reg["client_id"].(string)
	var wg sync.WaitGroup
	for range 6 {
		_, out := do(t, tm.h, "POST", "/v1/oauth/approve", authBody(client, redirect, ""), &tm.owner)
		to, _ := url.Parse(out["redirectTo"].(string))
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, tokens := tm.tokenForm(url.Values{"grant_type": {"authorization_code"}, "code": {to.Query().Get("code")},
				"redirect_uri": {redirect}, "client_id": {client}, "code_verifier": {verifier}})
			if status != 200 {
				t.Errorf("cambiar el código: %d %v", status, tokens)
			}
		}()
	}
	wg.Wait()
	_, list := do(t, tm.h, "GET", "/v1/me/apps", "", &tm.owner)
	if apps := list["apps"].([]any); len(apps) != 1 {
		t.Errorf("conexiones: %v", apps)
	}
}
