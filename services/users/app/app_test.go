package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/pkg/svc/svctest"
	"github.com/Mont-AR/botear/services/users/migrations"
)

func newApp(t *testing.T, mode string) http.Handler {
	return (&App{DB: svctest.DB(t, migrations.FS), Mode: mode}).Routes()
}

func do(t *testing.T, h http.Handler, method, path, body string, id *svc.Identity) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if id != nil {
		req.Header.Set(svc.HeaderUser, id.UserID)
		req.Header.Set(svc.HeaderOrg, id.OrgID)
		req.Header.Set(svc.HeaderRole, id.Role)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

const owner = `{"name":"Fabricio","email":"Owner@Example.com","password":"una-clave-larga","organization":"MontAR","timeZone":"America/Argentina/Buenos_Aires"}`

func TestPasswordHash(t *testing.T) {
	hash, err := HashPassword("secreto123")
	if err != nil || !CheckPassword("secreto123", hash) || CheckPassword("otra", hash) || CheckPassword("secreto123", "basura") {
		t.Fatal("hash check failed")
	}
}

func TestSetupCreatesOwnerOnce(t *testing.T) {
	h := newApp(t, "local")
	if _, out := do(t, h, "GET", "/v1/setup", "", nil); out["needsSetup"] != true {
		t.Fatalf("setup = %v", out)
	}
	code, out := do(t, h, "POST", "/v1/setup", owner, nil)
	if code != 201 || out["token"] == "" || out["organization"].(map[string]any)["name"] != "MontAR" || out["user"].(map[string]any)["email"] != "owner@example.com" {
		t.Fatalf("got %d %v", code, out)
	}
	if _, out := do(t, h, "GET", "/v1/setup", "", nil); out["needsSetup"] != false {
		t.Fatalf("setup = %v", out)
	}
	if code, _ := do(t, h, "POST", "/v1/setup", strings.Replace(owner, "Owner@", "otro@", 1), nil); code != 409 {
		t.Fatalf("second setup got %d", code)
	}
}

func TestSetupRaceCreatesOneOwner(t *testing.T) {
	h := newApp(t, "local")
	var wg sync.WaitGroup
	codes := make(chan int, 4)
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := do(t, h, "POST", "/v1/setup", strings.Replace(owner, "Owner@", "o"+string(rune('a'+i))+"@", 1), nil)
			codes <- code
		}()
	}
	wg.Wait()
	close(codes)
	created := 0
	for c := range codes {
		if c == 201 {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("created %d owners", created)
	}
}

func TestSetupValidatesAndCloudModeIsClosed(t *testing.T) {
	h := newApp(t, "local")
	for _, body := range []string{
		strings.Replace(owner, "una-clave-larga", "corta", 1),
		strings.Replace(owner, "Owner@Example.com", "no-es-correo", 1),
		strings.Replace(owner, `"MontAR"`, `"  "`, 1),
		strings.Replace(owner, "America/Argentina/Buenos_Aires", "Marte/Base", 1),
	} {
		if code, _ := do(t, h, "POST", "/v1/setup", body, nil); code != 400 {
			t.Errorf("got %d for %s", code, body)
		}
	}
	if code, _ := do(t, newApp(t, "cloud"), "POST", "/v1/setup", owner, nil); code != 403 {
		t.Fatalf("cloud got %d", code)
	}
}

func TestLoginResolveAndRevoke(t *testing.T) {
	h := newApp(t, "local")
	do(t, h, "POST", "/v1/setup", owner, nil)
	if code, _ := do(t, h, "POST", "/v1/login", `{"email":"owner@example.com","password":"mala-clave"}`, nil); code != 401 {
		t.Fatalf("wrong password got %d", code)
	}
	if code, _ := do(t, h, "POST", "/v1/login", `{"email":"nadie@example.com","password":"x"}`, nil); code != 401 {
		t.Fatalf("unknown email got %d", code)
	}
	code, out := do(t, h, "POST", "/v1/login", `{"email":" OWNER@example.com ","password":"una-clave-larga"}`, nil)
	if code != 200 {
		t.Fatalf("login got %d %v", code, out)
	}
	token := out["token"].(string)
	code, id := do(t, h, "POST", "/internal/sessions/resolve", `{"token":"`+token+`"}`, nil)
	if code != 200 || id["role"] != "owner" || id["orgId"] == "" {
		t.Fatalf("resolve got %d %v", code, id)
	}
	if code, _ := do(t, h, "POST", "/internal/sessions/revoke", `{"token":"`+token+`"}`, nil); code != 204 {
		t.Fatalf("revoke got %d", code)
	}
	if code, _ := do(t, h, "POST", "/internal/sessions/resolve", `{"token":"`+token+`"}`, nil); code != 401 {
		t.Fatalf("revoked session got %d", code)
	}
}

func TestMeAndSettings(t *testing.T) {
	h := newApp(t, "local")
	_, s := do(t, h, "POST", "/v1/setup", owner, nil)
	_, raw := do(t, h, "POST", "/internal/sessions/resolve", `{"token":"`+s["token"].(string)+`"}`, nil)
	id := &svc.Identity{UserID: raw["userId"].(string), OrgID: raw["orgId"].(string), Role: raw["role"].(string)}
	if code, _ := do(t, h, "GET", "/v1/me", "", nil); code != 401 {
		t.Fatalf("anonymous me got %d", code)
	}
	if _, out := do(t, h, "GET", "/v1/me", "", id); out["organization"].(map[string]any)["name"] != "MontAR" {
		t.Fatalf("me = %v", out)
	}
	if code, out := do(t, h, "PUT", "/v1/organization", `{"name":"Mont AR","timeZone":"UTC"}`, id); code != 200 || out["name"] != "Mont AR" {
		t.Fatalf("got %d %v", code, out)
	}
	agent := *id
	agent.Role = "agent"
	if code, _ := do(t, h, "PUT", "/v1/organization", `{"name":"X","timeZone":"UTC"}`, &agent); code != 403 {
		t.Fatalf("agent got %d", code)
	}
}

// Lo que piden los otros servicios según contracts/accounts/v1.md.
func TestContratoDeCuentas(t *testing.T) {
	h := newApp(t, "local")
	_, s := do(t, h, "POST", "/v1/setup", owner, nil)
	_, id := do(t, h, "POST", "/internal/sessions/resolve", `{"token":"`+s["token"].(string)+`"}`, nil)
	path := "/internal/orgs/" + id["orgId"].(string) + "/members/"
	if code, out := do(t, h, "GET", path+id["userId"].(string), "", nil); code != 200 || out["role"] != "owner" || out["orgId"] != id["orgId"] {
		t.Fatalf("miembro: %d %v", code, out)
	}
	if code, _ := do(t, h, "GET", path+"otro", "", nil); code != 404 {
		t.Fatalf("miembro desconocido: %d", code)
	}
	if code, _ := do(t, h, "GET", "/internal/orgs/otra/members/"+id["userId"].(string), "", nil); code != 404 {
		t.Fatalf("miembro de otra organización: %d", code)
	}
	who := &svc.Identity{UserID: id["userId"].(string), OrgID: id["orgId"].(string), Role: "owner"}
	if code, out := do(t, h, "GET", "/v1/members", "", who); code != 200 || len(out["members"].([]any)) != 1 || out["members"].([]any)[0].(map[string]any)["role"] != "owner" {
		t.Fatalf("miembros: %d %v", code, out)
	}
	if code, out := do(t, h, "GET", "/v1/members", "", &svc.Identity{UserID: "x", OrgID: "otra", Role: "owner"}); code != 200 || len(out["members"].([]any)) != 0 {
		t.Fatalf("miembros de otra organización: %d %v", code, out)
	}
	if code, out := do(t, h, "GET", "/v1/roles", "", who); code != 200 || len(out["roles"].([]any)) != 0 {
		t.Fatalf("roles: %d %v", code, out)
	}
	if code, out := do(t, h, "POST", "/v1/signup", `{}`, nil); code != 404 || out["error"] == nil {
		t.Fatalf("ruta de la nube: %d %v", code, out)
	}
}
