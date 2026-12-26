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
	"github.com/Mont-AR/botear/services/flows/migrations"
)

// fakeEngine imita a engine: un flujo es inválido si algún mensaje está vacío.
func fakeEngine(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/flows/validate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Flow struct {
				Start string `json:"start"`
				Nodes map[string]struct {
					Kind    string `json:"kind"`
					Message string `json:"message"`
				} `json:"nodes"`
			} `json:"flow"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			svc.Error(w, http.StatusBadRequest, "invalid_json", "bad")
			return
		}
		issues := []map[string]any{}
		for id, n := range req.Flow.Nodes {
			if n.Kind == "" && n.Message == "" {
				issues = append(issues, map[string]any{"nodeId": id, "message": "Write a message."})
			}
		}
		svc.JSON(w, http.StatusOK, map[string]any{"issues": issues})
	})
	mux.HandleFunc("POST /v1/flows/step", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input  string `json:"input"`
			AIMode string `json:"aiMode"`
			OrgID  string `json:"orgId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		trace := []string{"ai:" + req.AIMode + ":" + req.OrgID}
		svc.JSON(w, http.StatusOK, map[string]any{"state": map[string]any{"nodeId": "start"}, "replies": []string{"echo:" + req.Input}, "options": []string{}, "handoff": false, "trace": trace})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

type harness struct {
	t     *testing.T
	app   *App
	srv   http.Handler
	usage int
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := svctest.DB(t, migrations.FS)
	h := &harness{t: t}
	h.app = &App{DB: db, Engine: svc.NewClient(fakeEngine(t).URL, "x")}
	h.app.BotUsage = func(context.Context, string, string) (int, error) { return h.usage, nil }
	h.app.APIConnections = func(_ context.Context, org string) ([]string, error) {
		if org == "o1" {
			return []string{"api_ok"}, nil
		}
		return nil, nil
	}
	h.app.AIConnections = func(_ context.Context, org string) ([]string, error) {
		if org == "o1" {
			return []string{"ai_ok"}, nil
		}
		return nil, nil
	}
	if err := h.app.SeedExamples(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.srv = h.app.Routes()
	return h
}

var (
	owner = &svc.Identity{UserID: "u1", OrgID: "o1", Role: "owner"}
	agent = &svc.Identity{UserID: "u2", OrgID: "o1", Role: "r_agent", Access: svc.Access{Permissions: []string{"flows.view", "bots.view"}}}
	other = &svc.Identity{UserID: "u9", OrgID: "o2", Role: "owner"}
)

func (h *harness) do(method, path string, id *svc.Identity, body any, out any) int {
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
	h.srv.ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatalf("%s %s: %v (%s)", method, path, err, rec.Body.String())
		}
	}
	return rec.Code
}

type flowList struct {
	Flows    []Flow       `json:"flows"`
	Options  []FlowOption `json:"options"`
	Examples []Flow       `json:"examples"`
}

func TestCrearGuardarYListar(t *testing.T) {
	h := newHarness(t)
	var created Flow
	if code := h.do("POST", "/v1/flows", owner, map[string]string{"name": "  Recepción  "}, &created); code != 201 {
		t.Fatalf("crear: %d", code)
	}
	if created.Name != "Recepción" || created.IsExample || created.CreatedBy == nil || *created.CreatedBy != "u1" {
		t.Fatalf("flujo creado: %+v", created)
	}
	def := json.RawMessage(`{"start":"a","nodes":{"a":{"message":"Hola","options":[],"position":{"x":0,"y":0}}}}`)
	var saved Flow
	if code := h.do("PUT", "/v1/flows/"+created.ID, owner, map[string]any{"name": "Recepción 2", "definition": def}, &saved); code != 200 {
		t.Fatalf("guardar: %d", code)
	}
	// La forma del frontend se conserva, incluida la lista vacía de opciones.
	if !strings.Contains(string(saved.Definition), `"options":[]`) || saved.Name != "Recepción 2" {
		t.Fatalf("guardado: %s", saved.Definition)
	}
	var list flowList
	h.do("GET", "/v1/flows", agent, nil, &list)
	if len(list.Flows) != 1 || list.Flows[0].ID != created.ID || len(list.Examples) != 2 {
		t.Fatalf("lista: %+v", list)
	}
	h.do("GET", "/v1/flows", other, nil, &list)
	if len(list.Flows) != 0 {
		t.Fatalf("otra organización ve flujos ajenos: %+v", list.Flows)
	}
}

func TestGuardarConVersionNoPisa(t *testing.T) {
	h := newHarness(t)
	var created Flow
	if code := h.do("POST", "/v1/flows", owner, map[string]string{"name": "Ventas"}, &created); code != 200 && code != 201 {
		t.Fatalf("crear: %d", code)
	}
	def := json.RawMessage(`{"start":"a","nodes":{"a":{"message":"Hola","options":[],"position":{"x":0,"y":0}}}}`)
	// Dos guardados seguidos, cada uno con la versión que leyó: el segundo usa la nueva.
	var first, second Flow
	if code := h.do("PUT", "/v1/flows/"+created.ID, owner, map[string]any{"name": "A", "definition": def, "version": created.UpdatedAt}, &first); code != 200 {
		t.Fatalf("primer guardado: %d", code)
	}
	if first.UpdatedAt <= created.UpdatedAt {
		t.Fatalf("la versión no subió: %d -> %d", created.UpdatedAt, first.UpdatedAt)
	}
	if code := h.do("PUT", "/v1/flows/"+created.ID, owner, map[string]any{"name": "B", "definition": def, "version": first.UpdatedAt}, &second); code != 200 || second.UpdatedAt <= first.UpdatedAt {
		t.Fatalf("segundo guardado: %d, versión %d", code, second.UpdatedAt)
	}
	// Con la versión vieja no se guarda y queda lo último.
	var e struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if code := h.do("PUT", "/v1/flows/"+created.ID, owner, map[string]any{"name": "Viejo", "definition": def, "version": first.UpdatedAt}, &e); code != 409 || e.Error.Code != "conflict" {
		t.Fatalf("versión vieja: %d %+v", code, e)
	}
	var now Flow
	h.do("GET", "/v1/flows/"+created.ID, owner, nil, &now)
	if now.Name != "B" || now.UpdatedAt != second.UpdatedAt {
		t.Fatalf("se pisó el guardado: %+v", now)
	}
	// Sin versión se guarda como antes.
	if code := h.do("PUT", "/v1/flows/"+created.ID, owner, map[string]any{"name": "C", "definition": def}, nil); code != 200 {
		t.Fatalf("sin versión: %d", code)
	}
	// Un flujo que no existe sigue siendo 404, con o sin versión.
	if code := h.do("PUT", "/v1/flows/nada", owner, map[string]any{"name": "C", "definition": def, "version": 1}, nil); code != 404 {
		t.Fatalf("inexistente: %d", code)
	}
}

func TestNoGuardaFlujosInvalidos(t *testing.T) {
	h := newHarness(t)
	var created Flow
	h.do("POST", "/v1/flows", owner, map[string]string{"name": "X"}, &created)
	var e struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	bad := json.RawMessage(`{"start":"a","nodes":{"a":{"message":"","options":[],"position":{"x":0,"y":0}}}}`)
	if code := h.do("PUT", "/v1/flows/"+created.ID, owner, map[string]any{"name": "X", "definition": bad}, &e); code != 400 || e.Error.Message != "This flow has 1 issue to fix." {
		t.Fatalf("inválido: %d %+v", code, e)
	}
	api := json.RawMessage(`{"start":"a","nodes":{"a":{"kind":"api","connectionId":"c"}}}`)
	var v struct {
		Issues []Issue `json:"issues"`
	}
	h.do("POST", "/v1/flows/validate", owner, map[string]any{"definition": api}, &v)
	if len(v.Issues) != 1 || !strings.Contains(v.Issues[0].Message, "no longer exists") {
		t.Fatalf("conexión que no existe: %+v", v)
	}
	ok := json.RawMessage(`{"start":"a","nodes":{"a":{"kind":"api","connectionId":"api_ok"}}}`)
	h.do("POST", "/v1/flows/validate", owner, map[string]any{"definition": ok}, &v)
	if len(v.Issues) != 0 {
		t.Fatalf("conexión propia: %+v", v)
	}
	h.do("POST", "/v1/flows/validate", other, map[string]any{"definition": ok}, &v)
	if len(v.Issues) != 1 {
		t.Fatalf("conexión de otra organización: %+v", v)
	}
	if code := h.do("PUT", "/v1/flows/"+created.ID, owner, map[string]any{"name": " ", "definition": bad}, &e); code != 400 || e.Error.Message != "The flow needs a name." {
		t.Fatalf("sin nombre: %d %+v", code, e)
	}
}

func TestPermisos(t *testing.T) {
	h := newHarness(t)
	var created Flow
	h.do("POST", "/v1/flows", owner, map[string]string{"name": "X"}, &created)
	if code := h.do("POST", "/v1/flows", agent, map[string]string{"name": "Y"}, nil); code != 403 {
		t.Fatalf("un asesor crea: %d", code)
	}
	if code := h.do("DELETE", "/v1/flows/"+created.ID, agent, nil, nil); code != 403 {
		t.Fatalf("un asesor borra: %d", code)
	}
	if code := h.do("GET", "/v1/flows/"+created.ID, other, nil, nil); code != 404 {
		t.Fatalf("otra organización lee: %d", code)
	}
	if code := h.do("PUT", "/v1/flows/"+created.ID, other, map[string]any{"name": "Z", "definition": json.RawMessage(DefaultDefinition)}, nil); code != 404 {
		t.Fatalf("otra organización guarda: %d", code)
	}
	if code := h.do("GET", "/v1/flows", nil, nil, nil); code != 401 {
		t.Fatalf("sin identidad: %d", code)
	}
}

func TestEjemplosDuplicarYBorrar(t *testing.T) {
	h := newHarness(t)
	if code := h.do("PUT", "/v1/flows/ex-salon", owner, map[string]any{"name": "Z", "definition": json.RawMessage(DefaultDefinition)}, nil); code != 403 {
		t.Fatalf("editar ejemplo: %d", code)
	}
	if code := h.do("DELETE", "/v1/flows/ex-salon", owner, nil, nil); code != 403 {
		t.Fatalf("borrar ejemplo: %d", code)
	}
	var copy Flow
	if code := h.do("POST", "/v1/flows/ex-salon/duplicate", owner, nil, &copy); code != 201 || copy.IsExample || !strings.HasSuffix(copy.Name, "(copy)") {
		t.Fatalf("duplicar: %d %+v", code, copy)
	}
	h.usage = 1
	if code := h.do("DELETE", "/v1/flows/"+copy.ID, owner, nil, nil); code != 409 {
		t.Fatalf("borrar en uso: %d", code)
	}
	h.usage = 0
	if code := h.do("DELETE", "/v1/flows/"+copy.ID, owner, nil, nil); code != 204 {
		t.Fatalf("borrar: %d", code)
	}
	if code := h.do("GET", "/v1/flows/"+copy.ID, owner, nil, nil); code != 404 {
		t.Fatalf("sigue existiendo: %d", code)
	}
	// Volver a cargar los ejemplos no duplica filas.
	if err := h.app.SeedExamples(context.Background()); err != nil {
		t.Fatal(err)
	}
	var list flowList
	h.do("GET", "/v1/flows", owner, nil, &list)
	if len(list.Examples) != 2 {
		t.Fatalf("ejemplos: %d", len(list.Examples))
	}
}

func TestBorrarSinBotsDisponible(t *testing.T) {
	h := newHarness(t)
	h.app.BotUsage = func(context.Context, string, string) (int, error) {
		return 0, &svc.CallError{Status: 502, Code: svc.CodeUnavailable, Message: "down"}
	}
	var created Flow
	h.do("POST", "/v1/flows", owner, map[string]string{"name": "X"}, &created)
	if code := h.do("DELETE", "/v1/flows/"+created.ID, owner, nil, nil); code != 502 {
		t.Fatalf("borró sin poder consultar los bots: %d", code)
	}
}

func TestSimularEInterno(t *testing.T) {
	h := newHarness(t)
	var res struct {
		Replies []string `json:"replies"`
	}
	if code := h.do("POST", "/v1/flows/simulate", agent, map[string]any{"definition": json.RawMessage(DefaultDefinition), "state": map[string]any{"nodeId": nil}, "input": "hola"}, &res); code != 200 || len(res.Replies) != 1 || res.Replies[0] != "echo:hola" {
		t.Fatalf("simular: %d %+v", code, res)
	}
	var created Flow
	h.do("POST", "/v1/flows", owner, map[string]string{"name": "X"}, &created)
	if code := h.do("GET", "/internal/orgs/o1/flows/"+created.ID, nil, nil, nil); code != 200 {
		t.Fatalf("interno: %d", code)
	}
	if code := h.do("GET", "/internal/orgs/o2/flows/"+created.ID, nil, nil, nil); code != 404 {
		t.Fatalf("interno de otra organización: %d", code)
	}
	if code := h.do("GET", "/internal/orgs/o1/flows/ex-salon", nil, nil, nil); code != 404 {
		t.Fatalf("un bot no usa ejemplos: %d", code)
	}
}

func TestUsoDeConexion(t *testing.T) {
	h := newHarness(t)
	var created Flow
	h.do("POST", "/v1/flows", owner, map[string]string{"name": "Turnos"}, &created)
	def := json.RawMessage(`{"start":"a","nodes":{"a":{"message":"Hola","options":[{"label":"x","next":"b"}],"position":{"x":0,"y":0}},"b":{"kind":"api","connectionId":"api_ok","position":{"x":0,"y":0}}}}`)
	if code := h.do("PUT", "/v1/flows/"+created.ID, owner, map[string]any{"name": "Turnos", "definition": def}, nil); code != 200 {
		t.Fatalf("guardar: %d", code)
	}
	var out struct{ Flow string }
	h.do("GET", "/internal/orgs/o1/api-connections/api_ok/usage", nil, nil, &out)
	if out.Flow != "Turnos" {
		t.Fatalf("uso: %+v", out)
	}
	h.do("GET", "/internal/orgs/o2/api-connections/api_ok/usage", nil, nil, &out)
	if out.Flow != "" {
		t.Fatalf("otra organización: %+v", out)
	}
}

func TestSimulacionNoLlamaAPIs(t *testing.T) {
	h := newHarness(t)
	def := json.RawMessage(`{"start":"a","nodes":{"a":{"message":"Hola","options":[],"position":{"x":0,"y":0}}}}`)
	if code := h.do("POST", "/v1/flows/simulate", owner, map[string]any{"definition": def, "input": "x", "apiMode": "live"}, nil); code != 400 {
		t.Fatalf("live en el chat de prueba: %d", code)
	}
}

func TestPasosDeIA(t *testing.T) {
	h := newHarness(t)
	var v struct {
		Issues []Issue `json:"issues"`
	}
	ai := func(id string) json.RawMessage {
		return json.RawMessage(`{"start":"a","nodes":{"a":{"kind":"ai","connectionId":"` + id + `","message":"Hola"}}}`)
	}
	h.do("POST", "/v1/flows/validate", owner, map[string]any{"definition": ai("ai_otro")}, &v)
	if len(v.Issues) != 1 || !strings.Contains(v.Issues[0].Message, "AI connection no longer exists") {
		t.Fatalf("conexión de IA que no existe: %+v", v.Issues)
	}
	h.do("POST", "/v1/flows/validate", owner, map[string]any{"definition": ai("ai_ok")}, &v)
	if len(v.Issues) != 0 {
		t.Fatalf("conexión de IA válida: %+v", v.Issues)
	}
	// El chat de prueba responde con el modelo de verdad, con la organización de quien prueba.
	var res struct{ Trace []string }
	h.do("POST", "/v1/flows/simulate", owner, map[string]any{"definition": ai("ai_ok"), "input": "x"}, &res)
	if len(res.Trace) != 1 || res.Trace[0] != "ai:live:o1" {
		t.Fatalf("simulación: %+v", res.Trace)
	}
	h.do("POST", "/v1/flows/simulate", owner, map[string]any{"definition": ai("ai_ok"), "input": "x", "apiMode": "error"}, &res)
	if res.Trace[0] != "ai:error:o1" {
		t.Fatalf("simulación de un fallo: %+v", res.Trace)
	}
	// No se borra una conexión que usa un flujo.
	var created Flow
	h.do("POST", "/v1/flows", owner, map[string]string{"name": "Asistente"}, &created)
	if code := h.do("PUT", "/v1/flows/"+created.ID, owner, map[string]any{"name": "Asistente", "definition": ai("ai_ok")}, nil); code != 200 {
		t.Fatalf("guardar: %d", code)
	}
	var out struct{ Flow string }
	h.do("GET", "/internal/orgs/o1/ai-connections/ai_ok/usage", nil, nil, &out)
	if out.Flow != "Asistente" {
		t.Fatalf("uso: %+v", out)
	}
}

func TestImportar(t *testing.T) {
	h := newHarness(t)
	def := json.RawMessage(`{"start":"a","nodes":{"a":{"message":"Hola","options":[{"label":"x","next":"b"}],"position":{"x":1.5,"y":0}},"b":{"kind":"api","connectionId":"api_ok","position":{"x":0,"y":0}},"c":{"kind":"ai","connectionId":"ai_de_otro","position":{"x":0,"y":0}}}}`)
	var out struct {
		Flow               Flow
		ClearedConnections int
	}
	if code := h.do("POST", "/v1/flows/import", owner, map[string]any{"name": " Turnos ", "description": "De otra instalación", "definition": def}, &out); code != 201 {
		t.Fatalf("importar: %d", code)
	}
	if out.Flow.Name != "Turnos" || out.Flow.Description != "De otra instalación" || out.Flow.IsExample || out.ClearedConnections != 1 {
		t.Fatalf("importado: %+v", out)
	}
	var saved struct {
		Nodes map[string]struct {
			ConnectionID string `json:"connectionId"`
			Position     struct{ X float64 }
		} `json:"nodes"`
	}
	_ = json.Unmarshal(out.Flow.Definition, &saved)
	if saved.Nodes["b"].ConnectionID != "api_ok" || saved.Nodes["c"].ConnectionID != "" || saved.Nodes["a"].Position.X != 1.5 {
		t.Fatalf("conexiones: %+v", saved)
	}
	var list flowList
	h.do("GET", "/v1/flows", owner, nil, &list)
	if len(list.Flows) != 1 {
		t.Fatalf("lista: %d", len(list.Flows))
	}

	// Un archivo que no es un flujo, sin nombre, o de alguien que no es el dueño.
	for _, bad := range []any{json.RawMessage(`[1]`), json.RawMessage(`{"start":"a"}`), json.RawMessage(`"x"`)} {
		if code := h.do("POST", "/v1/flows/import", owner, map[string]any{"name": "X", "definition": bad}, nil); code != 400 {
			t.Fatalf("no es un flujo %s: %d", bad, code)
		}
	}
	if code := h.do("POST", "/v1/flows/import", owner, map[string]any{"name": " ", "definition": def}, nil); code != 400 {
		t.Fatalf("sin nombre: %d", code)
	}
	if code := h.do("POST", "/v1/flows/import", owner, map[string]any{"name": "X", "description": strings.Repeat("a", 501), "definition": def}, nil); code != 400 {
		t.Fatalf("descripción larga: %d", code)
	}
	if code := h.do("POST", "/v1/flows/import", agent, map[string]any{"name": "X", "definition": def}, nil); code != 403 {
		t.Fatalf("agente: %d", code)
	}
}

func TestProblemasDeUnFlujo(t *testing.T) {
	h := newHarness(t)
	for message, want := range map[string]int{"Hola": 0, "": 1} {
		var out struct{ Flow Flow }
		def := map[string]any{"start": "s", "nodes": map[string]any{"s": map[string]any{"message": message}}}
		if code := h.do("POST", "/v1/flows/import", owner, map[string]any{"name": "X", "definition": def}, &out); code != 201 {
			t.Fatalf("importar: %d", code)
		}
		f := out.Flow
		var found struct{ Issues int }
		if code := h.do("GET", "/internal/orgs/o1/flows/"+f.ID+"/issues", nil, nil, &found); code != 200 || found.Issues != want {
			t.Errorf("%q: %d %+v", message, code, found)
		}
		if code := h.do("GET", "/internal/orgs/o2/flows/"+f.ID+"/issues", nil, nil, nil); code != 404 {
			t.Errorf("otra organización: %d", code)
		}
	}
}
