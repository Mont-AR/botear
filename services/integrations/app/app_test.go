package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/pkg/svc/svctest"
	"github.com/Mont-AR/botear/services/integrations/migrations"
)

const testKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

var (
	owner = &svc.Identity{UserID: "u1", OrgID: "o1", Role: "owner"}
	agent = &svc.Identity{UserID: "u2", OrgID: "o1", Role: "r_agent", Access: svc.Access{Permissions: []string{"flows.view"}}}
	other = &svc.Identity{UserID: "u9", OrgID: "o2", Role: "owner"}
)

type harness struct {
	t     *testing.T
	app   *App
	inUse string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	sealer, err := svc.NewSealer(testKey)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t}
	h.app = &App{
		DB:       svctest.DB(t, migrations.FS),
		Sealer:   sealer,
		Outbound: svc.Outbound{AllowLocal: true, AllowLoopback: true},
		InUse:    func(context.Context, string, string) (string, error) { return h.inUse, nil },
	}
	return h
}

func (h *harness) do(method, path string, id *svc.Identity, body any, out any) (int, string) {
	h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if id != nil {
		svc.SetIdentity(req.Header, *id)
	}
	rec := httptest.NewRecorder()
	h.app.Routes().ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatalf("%s %s: %v (%s)", method, path, err, rec.Body.String())
		}
	}
	return rec.Code, rec.Body.String()
}

func (h *harness) create(baseURL, header, secret string) Connection {
	h.t.Helper()
	var c Connection
	code, body := h.do("POST", "/v1/api-connections", owner, map[string]string{"name": "Turnos", "baseUrl": baseURL, "authHeader": header, "secret": secret}, &c)
	if code != 201 {
		h.t.Fatalf("crear: %d %s", code, body)
	}
	return c
}

func TestCrearYListarSinSecreto(t *testing.T) {
	h := newHarness(t)
	c := h.create("https://api.example.com/v1/", "Authorization", "Bearer s3creto")
	if c.BaseURL != "https://api.example.com/v1" || !c.SecretSet || c.AuthHeader != "Authorization" {
		t.Fatalf("conexión: %+v", c)
	}
	code, body := h.do("GET", "/v1/api-connections", agent, nil, nil)
	if code != 200 || strings.Contains(body, "s3creto") || !strings.Contains(body, c.ID) {
		t.Fatalf("listar: %d %s", code, body)
	}
	// Sin ver flujos, la lista viene vacía.
	if code, body := h.do("GET", "/v1/api-connections", &svc.Identity{UserID: "u3", OrgID: "o1", Role: "r_bots", Access: svc.Access{Permissions: []string{"bots.view"}}}, nil, nil); code != 200 || strings.Contains(body, c.ID) {
		t.Fatalf("sin ver flujos: %d %s", code, body)
	}
	if _, body := h.do("GET", "/v1/api-connections", other, nil, nil); strings.Contains(body, c.ID) {
		t.Fatal("otra organización ve la conexión")
	}
	var raw []byte
	_ = h.app.DB.QueryRow(context.Background(), `SELECT secret FROM api_connections WHERE id = $1`, c.ID).Scan(&raw)
	if bytes.Contains(raw, []byte("s3creto")) {
		t.Fatal("el secreto quedó sin cifrar")
	}
}

func TestSoloElDuenoCambia(t *testing.T) {
	h := newHarness(t)
	if code, _ := h.do("POST", "/v1/api-connections", agent, map[string]string{"name": "X", "baseUrl": "https://a.example.com"}, nil); code != 403 {
		t.Fatalf("agente: %d", code)
	}
}

func TestValidaURL(t *testing.T) {
	h := newHarness(t)
	for _, u := range []string{"ftp://x.example.com", "https://169.254.169.254", "http://localhost:3000", "https://a.example.com/?key=1"} {
		if code, _ := h.do("POST", "/v1/api-connections", owner, map[string]string{"name": "X", "baseUrl": u}, nil); code != 400 {
			t.Errorf("%s: %d", u, code)
		}
	}
	h.app.Outbound.AllowLocal = false
	if code, _ := h.do("POST", "/v1/api-connections", owner, map[string]string{"name": "X", "baseUrl": "http://host.docker.internal:3000"}, nil); code != 400 {
		t.Errorf("http en modo nube: %d", code)
	}
}

func TestCambiarURLPideElSecretoDeNuevo(t *testing.T) {
	h := newHarness(t)
	c := h.create("https://a.example.com", "X-Key", "uno")
	path := "/v1/api-connections/" + c.ID
	if code, _ := h.do("PUT", path, owner, map[string]string{"name": "T", "baseUrl": "https://b.example.com", "authHeader": "X-Key"}, nil); code != 400 {
		t.Fatalf("sin secreto: %d", code)
	}
	var got Connection
	if code, body := h.do("PUT", path, owner, map[string]string{"name": "T", "baseUrl": "https://a.example.com", "authHeader": "X-Key"}, &got); code != 200 || !got.SecretSet {
		t.Fatalf("misma URL conserva el secreto: %d %s", code, body)
	}
	if code, _ := h.do("PUT", path, owner, map[string]string{"name": "T", "baseUrl": "https://a.example.com"}, &got); code != 200 || got.SecretSet {
		t.Fatalf("sin encabezado se borra el secreto: %+v", got)
	}
}

func TestBorrarConexionEnUso(t *testing.T) {
	h := newHarness(t)
	c := h.create("https://a.example.com", "", "")
	h.inUse = "Turnos"
	if code, body := h.do("DELETE", "/v1/api-connections/"+c.ID, owner, nil, nil); code != 409 || !strings.Contains(body, "Turnos") {
		t.Fatalf("en uso: %d %s", code, body)
	}
	h.inUse = ""
	if code, _ := h.do("DELETE", "/v1/api-connections/"+c.ID, owner, nil, nil); code != 204 {
		t.Fatalf("borrar: %d", code)
	}
}

func TestEndpoints(t *testing.T) {
	h := newHarness(t)
	c := h.create("https://a.example.com", "", "")
	path := "/v1/api-connections/" + c.ID + "/endpoints"
	eps := []map[string]any{{"method": "GET", "path": "/turnos", "description": "Lista", "source": "manual", "response": map[string]any{"type": "array"}}}
	var got Connection
	if code, body := h.do("PUT", path, owner, map[string]any{"endpoints": eps}, &got); code != 200 || len(got.Endpoints) != 1 || got.Endpoints[0].ID == "" {
		t.Fatalf("guardar: %d %s", code, body)
	}
	bad := []map[string]any{{"method": "DELETE", "path": "/x", "source": "manual"}}
	if code, _ := h.do("PUT", path, owner, map[string]any{"endpoints": bad}, nil); code != 400 {
		t.Fatalf("DELETE: %d", code)
	}
	bad = []map[string]any{{"method": "GET", "path": "/../admin", "source": "manual"}}
	if code, _ := h.do("PUT", path, owner, map[string]any{"endpoints": bad}, nil); code != 400 {
		t.Fatalf("..: %d", code)
	}
	// Lo que agrega una IA guarda cuál fue.
	eps[0]["addedBy"] = "Gemini (gemini-3-flash)"
	if code, body := h.do("PUT", path, owner, map[string]any{"endpoints": eps}, &got); code != 200 || got.Endpoints[0].AddedBy != "Gemini (gemini-3-flash)" {
		t.Fatalf("autor: %d %s", code, body)
	}
	eps[0]["addedBy"] = strings.Repeat("x", MaxAddedBy+1)
	if code, _ := h.do("PUT", path, owner, map[string]any{"endpoints": eps}, nil); code != 400 {
		t.Fatalf("autor largo: %d", code)
	}
}

func TestLlamar(t *testing.T) {
	h := newHarness(t)
	var gotHeader, gotBody string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Key")
		b := new(bytes.Buffer)
		_, _ = b.ReadFrom(r.Body)
		gotBody = b.String()
		switch r.URL.Path {
		case "/v1/turnos":
			_, _ = w.Write([]byte(`{"turnos":[{"hora":"10:00"}]}`))
		case "/v1/redirige":
			http.Redirect(w, r, "https://otro.example.com", http.StatusFound)
		default:
			http.Error(w, "no", http.StatusNotFound)
		}
	}))
	defer api.Close()
	c := h.create(api.URL+"/v1", "X-Key", "clave")
	callPath := "/internal/orgs/o1/api-connections/" + c.ID + "/call"

	var res struct {
		Status   int
		Response map[string]any
	}
	code, body := h.do("POST", callPath, nil, CallRequest{Method: "POST", Path: "/turnos?dia=hoy", Body: `{"a":1}`}, &res)
	if code != 200 || res.Response["turnos"] == nil || gotHeader != "clave" || gotBody != `{"a":1}` {
		t.Fatalf("llamada: %d %s header=%q body=%q", code, body, gotHeader, gotBody)
	}
	if code, _ := h.do("POST", callPath, nil, CallRequest{Method: "GET", Path: "/nada"}, nil); code != svc.StatusUpstream {
		t.Fatalf("404 de la API: %d", code)
	}
	if code, _ := h.do("POST", callPath, nil, CallRequest{Method: "GET", Path: "/redirige"}, nil); code != svc.StatusUpstream {
		t.Fatalf("redirección: %d", code)
	}
	if code, _ := h.do("POST", callPath, nil, CallRequest{Method: "GET", Path: "//evil.example.com"}, nil); code != 400 {
		t.Fatalf("ruta fuera de la conexión: %d", code)
	}
	if code, _ := h.do("POST", "/internal/orgs/o2/api-connections/"+c.ID+"/call", nil, CallRequest{Method: "GET", Path: "/turnos"}, nil); code != 404 {
		t.Fatalf("otra organización: %d", code)
	}
}
