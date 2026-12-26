package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// En las pruebas, el proceso del sandbox es el mismo binario de pruebas con esta variable.
func TestMain(m *testing.M) {
	if os.Getenv("BOTEAR_MCP_SANDBOX") == "1" {
		os.Exit(RunSandbox(os.Stdin, os.Stdout))
	}
	os.Exit(m.Run())
}

// fake hace de flows, bots, integrations, ai y conversations a la vez.
type fake struct {
	mu    sync.Mutex
	flows map[string]map[string]any
	next  int
	seen  []string
	// endpoints son los de la conexión api1.
	endpoints []map[string]any
}

const starter = `{"schemaVersion":1,"start":"a","nodes":{"a":{"message":"Hi","options":[{"label":"Ok","next":"b"}],"position":{"x":0,"y":0}},"b":{"message":"Bye","options":[],"position":{"x":0,"y":160}}}}`

func newFake(t *testing.T) (*fake, *httptest.Server) {
	f := &fake{flows: map[string]map[string]any{}}
	mux := http.NewServeMux()
	ident := func(next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(svc.HeaderInternalToken) != "internal" {
				svc.Error(w, 401, svc.CodeUnauthorized, "no token")
				return
			}
			f.mu.Lock()
			f.seen = append(f.seen, r.Method+" "+r.URL.Path+" as "+r.Header.Get(svc.HeaderUser)+"/"+r.Header.Get(svc.HeaderOrg)+"/"+r.Header.Get(svc.HeaderRole))
			f.mu.Unlock()
			next(w, r)
		}
	}
	insert := func(name, description string, definition json.RawMessage) map[string]any {
		f.next++
		flow := map[string]any{"id": fmt.Sprintf("f%d", f.next), "name": name, "description": description, "isExample": false, "definition": definition, "createdBy": "u1", "updatedAt": 1}
		f.flows[flow["id"].(string)] = flow
		return flow
	}
	mux.HandleFunc("GET /v1/flows", ident(func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		list := []map[string]any{}
		for i := 1; i <= f.next; i++ {
			if flow, ok := f.flows[fmt.Sprintf("f%d", i)]; ok {
				list = append(list, flow)
			}
		}
		svc.JSON(w, 200, map[string]any{"flows": list, "examples": []map[string]any{{"id": "ex", "name": "Example", "description": "", "isExample": true, "definition": json.RawMessage(starter), "updatedAt": 0}}})
	}))
	mux.HandleFunc("POST /v1/flows", ident(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		svc.JSON(w, 201, insert(req.Name, "", json.RawMessage(starter)))
	}))
	mux.HandleFunc("POST /v1/flows/import", ident(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name, Description string
			Definition        json.RawMessage
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		svc.JSON(w, 201, map[string]any{"flow": insert(req.Name, req.Description, req.Definition), "clearedConnections": 0})
	}))
	mux.HandleFunc("GET /v1/flows/{id}", ident(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "big" {
			// Sin escapar: al volver a codificarlo, cada < ocupa seis bytes.
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"big","name":"` + strings.Repeat("<", 2<<20) + `"}`))
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		flow, ok := f.flows[r.PathValue("id")]
		if !ok {
			svc.Error(w, 404, svc.CodeNotFound, "Flow not found.")
			return
		}
		svc.JSON(w, 200, flow)
	}))
	mux.HandleFunc("PUT /v1/flows/{id}", ident(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name       string
			Definition json.RawMessage
			Version    *int64
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		flow, ok := f.flows[r.PathValue("id")]
		if !ok {
			svc.Error(w, 404, svc.CodeNotFound, "Flow not found.")
			return
		}
		// Como el servicio de flujos: con una versión vieja no guarda.
		current := flow["updatedAt"].(int)
		if req.Version != nil && *req.Version != int64(current) {
			svc.Error(w, 409, svc.CodeConflict, "This flow changed since you opened it, so nothing was saved.")
			return
		}
		flow["name"], flow["definition"], flow["updatedAt"] = req.Name, req.Definition, current+1
		svc.JSON(w, 200, flow)
	}))
	mux.HandleFunc("POST /v1/flows/validate", ident(func(w http.ResponseWriter, _ *http.Request) {
		svc.JSON(w, 200, map[string]any{"issues": []any{}})
	}))
	mux.HandleFunc("POST /v1/flows/simulate", ident(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			State struct{ NodeID *string } `json:"state"`
			Input string
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.State.NodeID == nil {
			svc.JSON(w, 200, map[string]any{"state": map[string]any{"nodeId": "a"}, "replies": []string{"Hi"}, "options": []string{"Ok"}, "handoff": false, "trace": []string{}})
			return
		}
		svc.JSON(w, 200, map[string]any{"state": map[string]any{"nodeId": "b"}, "replies": []string{"You said " + req.Input}, "options": []string{}, "handoff": false, "trace": []string{}})
	}))
	mux.HandleFunc("GET /v1/bots", ident(func(w http.ResponseWriter, _ *http.Request) {
		svc.JSON(w, 200, map[string]any{"bots": []any{map[string]any{"id": "b1", "name": "Shop", "service": "telegram", "flowId": "f1", "status": "paused",
			"connection": map[string]any{"webhookToken": "SECRET-WEBHOOK", "status": "connected"}}}})
	}))
	mux.HandleFunc("GET /v1/api-connections", ident(func(w http.ResponseWriter, _ *http.Request) {
		svc.JSON(w, 200, map[string]any{"connections": []any{map[string]any{"id": "api1", "name": "CRM", "baseUrl": "https://crm.example", "authHeader": "X-Key", "secretSet": true, "endpoints": f.endpoints}}})
	}))
	mux.HandleFunc("PUT /v1/api-connections/{id}/endpoints", ident(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Endpoints []map[string]any }
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		if req.Endpoints[len(req.Endpoints)-1]["method"] == "PUT" {
			svc.Error(w, 400, svc.CodeInvalid, "Flows can only call GET and POST endpoints.")
			return
		}
		f.endpoints = req.Endpoints
		svc.JSON(w, 200, map[string]any{"id": r.PathValue("id"), "name": "CRM", "baseUrl": "https://crm.example", "authHeader": "X-Key", "secretSet": true, "endpoints": f.endpoints})
	}))
	mux.HandleFunc("GET /v1/ai-connections", ident(func(w http.ResponseWriter, _ *http.Request) {
		svc.JSON(w, 200, map[string]any{"connections": []any{map[string]any{"id": "ai1", "name": "Claude", "provider": "anthropic", "model": "claude-opus-5-5", "baseUrl": "", "secretSet": true}}})
	}))
	mux.HandleFunc("GET /v1/conversations", ident(func(w http.ResponseWriter, _ *http.Request) {
		svc.JSON(w, 200, map[string]any{
			"conversations": []any{map[string]any{"id": "c1", "botId": "b1"}, map[string]any{"id": "c2", "botId": "b2"}},
			"messages":      []any{map[string]any{"conversationId": "c1", "direction": "in", "body": "hola", "createdAt": 1}},
		})
	}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

func newApp(t *testing.T, limits Limits) (*fake, http.Handler) {
	f, srv := newFake(t)
	a := &App{
		Upstreams:     Upstreams{Flows: srv.URL, Bots: srv.URL, Integrations: srv.URL, AI: srv.URL, Conversations: srv.URL},
		InternalToken: "internal",
		Limits:        limits,
		Sandbox:       []string{os.Args[0]},
		SandboxEnv:    []string{"BOTEAR_MCP_SANDBOX=1"},
	}
	return f, a.Routes()
}

func rpc(t *testing.T, h http.Handler, body string, headers ...string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set(svc.HeaderUser, "u1")
	req.Header.Set(svc.HeaderOrg, "o1")
	req.Header.Set(svc.HeaderRole, "owner")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("respuesta que no es JSON: %s", rec.Body.String())
		}
	}
	return rec.Code, out
}

func execute(t *testing.T, h http.Handler, code string) (string, bool) {
	t.Helper()
	args, _ := json.Marshal(map[string]any{"code": code})
	status, out := rpc(t, h, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"execute","arguments":`+string(args)+`}}`)
	if status != 200 || out["result"] == nil {
		t.Fatalf("execute: %d %v", status, out)
	}
	result := out["result"].(map[string]any)
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	return text, result["isError"].(bool)
}

func TestProtocolo(t *testing.T) {
	_, h := newApp(t, Limits{})
	status, out := rpc(t, h, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	result, _ := out["result"].(map[string]any)
	if status != 200 || result["protocolVersion"] != "2025-06-18" || result["instructions"] == "" {
		t.Fatalf("initialize: %d %v", status, out)
	}
	_, out = rpc(t, h, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`)
	if out["result"].(map[string]any)["protocolVersion"] != ProtocolVersions[0] {
		t.Fatalf("versión desconocida: %v", out)
	}
	if status, _ := rpc(t, h, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); status != http.StatusAccepted {
		t.Fatalf("notificación: %d", status)
	}
	if status, _ := rpc(t, h, `{"jsonrpc":"2.0","id":2,"method":"ping"}`, "MCP-Protocol-Version", "2000-01-01"); status != http.StatusBadRequest {
		t.Fatalf("encabezado de versión: %d", status)
	}
	_, out = rpc(t, h, `{"jsonrpc":"2.0","id":"x","method":"tools/list"}`)
	tools := out["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 2 || out["id"] != "x" {
		t.Fatalf("tools/list: %v", out)
	}
	_, out = rpc(t, h, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"docs","arguments":{}}}`)
	text := out["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "declare const botear") {
		t.Fatalf("docs: %s", text)
	}
	cases := map[string]int{
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`:                    codeMethodNotFound,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"rm"}}`: codeInvalidParams,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":"no"}`:          codeInvalidParams,
		`[{"jsonrpc":"2.0","id":7,"method":"ping"}]`:                            codeInvalidRequest,
		`{"jsonrpc":"1.0","id":8,"method":"ping"}`:                              codeInvalidRequest,
		`{nope`: codeParse,
	}
	for body, code := range cases {
		_, out := rpc(t, h, body)
		e, _ := out["error"].(map[string]any)
		if e == nil || int(e["code"].(float64)) != code {
			t.Errorf("%s: %v", body, out)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
		t.Fatalf("GET: %d", rec.Code)
	}
	// Sin identidad no hay nada.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sin identidad: %d", rec.Code)
	}
}

func TestCrearExportarImportar(t *testing.T) {
	f, h := newApp(t, Limits{})
	out, failed := execute(t, h, `
		const flow = botear.flows.create({ name: 'Ventas', description: 'Precios', definition: {
			schemaVersion: 1, start: 'a', nodes: {
				a: { message: 'Hola', options: [{ label: 'CRM', next: 'api' }], position: { x: 0, y: 0 } },
				api: { kind: 'api', connectionId: 'api1', method: 'GET', path: '/x', onSuccess: 'ia', onError: 'ia', position: { x: 0, y: 160 } },
				ia: { kind: 'ai', connectionId: 'ai1', message: 'Pregunta', options: [], position: { x: 0, y: 320 } },
			} } });
		const file = botear.flows.export(flow.id);
		file.connections.api1.name = ' crm ';
		file.connections.ai1.name = 'Otra IA';
		const copy = botear.flows.import(JSON.stringify(file), { name: 'Copia' });
		const saved = botear.flows.get(copy.flow.id);
		return { file, copy, api: saved.definition.nodes.api.connectionId, ai: saved.definition.nodes.ia.connectionId, list: botear.flows.list().map(f => f.name) };
	`)
	if failed {
		t.Fatal(out)
	}
	var res struct {
		File struct {
			Format      string
			Version     int
			Description string
			Connections map[string]struct{ Kind, Name string }
		}
		Copy struct {
			Flow                   struct{ Name string }
			StepsWithoutConnection int
		}
		API, AI string
		List    []string
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if res.File.Format != "botear-flow" || res.File.Version != 1 || res.File.Description != "Precios" || res.File.Connections["api1"].Kind != "api" {
		t.Fatalf("archivo: %s", out)
	}
	if strings.Contains(out, "crm.example") {
		t.Fatalf("el archivo no lleva la URL de la conexión: %s", out)
	}
	if res.Copy.Flow.Name != "Copia" || res.Copy.StepsWithoutConnection != 1 || res.API != "api1" || res.AI != "" {
		t.Fatalf("importar: %s", out)
	}
	if strings.Join(res.List, ",") != "Ventas,Copia,Example" {
		t.Fatalf("lista: %v", res.List)
	}
	for _, line := range f.seen {
		if !strings.HasSuffix(line, " as u1/o1/owner") {
			t.Fatalf("llamada sin la identidad: %s", line)
		}
	}
}

func TestGuardarVersionInvalida(t *testing.T) {
	_, h := newApp(t, Limits{})
	out, _ := execute(t, h, `
		const flow = botear.flows.create('Nuevo');
		try { botear.flows.save(flow.id, { name: 'Otro', version: '12' }); return 'guardó'; }
		catch (e) { return e.message; }
	`)
	if !strings.Contains(out, "version is the updatedAt") {
		t.Fatalf("salida: %s", out)
	}
}

func TestGuardarConVersionVieja(t *testing.T) {
	_, h := newApp(t, Limits{})
	out, failed := execute(t, h, `
		const flow = botear.flows.create('Nuevo');
		const first = botear.flows.save(flow.id, { name: 'Uno', version: flow.updatedAt });
		// Sin version (o con null) toma la del flujo recién leído, así que guarda.
		const second = botear.flows.save(flow.id, { name: 'Dos' });
		const third = botear.flows.save(flow.id, { name: 'Dos', version: null });
		let stale;
		try { botear.flows.save(flow.id, { name: 'Viejo', version: flow.updatedAt }); stale = 'guardó'; }
		catch (e) { stale = e.code + ': ' + e.message; }
		return [first.updatedAt, second.updatedAt, third.updatedAt, stale, botear.flows.get(flow.id).name].join(' | ');
	`)
	if failed || !strings.Contains(out, "2 | 3 | 4 | conflict: This flow changed") || !strings.HasSuffix(strings.TrimSpace(out), "| Dos\"") {
		t.Fatalf("salida: %s", out)
	}
}

func TestGuardarProbarYBots(t *testing.T) {
	_, h := newApp(t, Limits{})
	out, failed := execute(t, h, `
		const flow = botear.flows.create('Nuevo');
		const renamed = botear.flows.save(flow.id, { name: 'Otro' });
		console.log('guardado', renamed.name, renamed.definition.start);
		const chat = await botear.flows.chat(flow.id, ['hola']);
		const bots = botear.bots.list();
		return { chat, issues: botear.flows.validate(flow), bots, ia: botear.connections.ai(), convs: botear.conversations.list({ botId: 'b1' }) };
	`)
	if failed {
		t.Fatal(out)
	}
	if !strings.HasPrefix(out, "guardado Otro a\n\nResult:\n") || !strings.Contains(out, "You said hola") || !strings.Contains(out, `"issues": []`) {
		t.Fatalf("salida: %s", out)
	}
	if strings.Contains(out, "SECRET-WEBHOOK") || strings.Contains(out, "webhookToken") {
		t.Fatalf("el token del webhook no sale: %s", out)
	}
	if !strings.Contains(out, `"body": "hola"`) || strings.Contains(out, `"c2"`) {
		t.Fatalf("conversaciones: %s", out)
	}
	out, _ = execute(t, h, `return botear.conversations.list({ messages: 0 })[0].messages.length`)
	if out != "0" {
		t.Fatalf("sin mensajes: %s", out)
	}
}

func TestAgregarEndpoints(t *testing.T) {
	f, h := newApp(t, Limits{})
	f.endpoints = []map[string]any{{"id": "ep_1", "method": "GET", "path": "/viejo", "description": "d", "source": "detected", "addedBy": "Gemini", "response": map[string]any{"type": "string"}}}
	out, failed := execute(t, h, `
		const saved = botear.connections.addEndpoints('api1', [
			{ method: 'get', path: ' /turnos ', description: 'Turnos', responseExample: [{ id: 1, nota: null }, { id: 2, nota: 'SECRETO', extra: true }] },
			{ method: 'POST', path: '/turnos', responseExample: '{"ok":true}' },
		]);
		botear.connections.addEndpoints('api1', { method: 'GET', path: '/suelto' });
		const errors = [];
		for (const [id, list] of [
			['api1', [{ method: 'GET', path: '/nuevo' }, { method: 'GET', path: '/viejo' }]],
			['api1', [{ method: 'GET', path: '/a' }, { method: 'GET', path: '/a' }]],
			['api1', [{ method: 'GET', path: '/b', responseExample: '{mal' }]],
			['api1', [{ method: 'PUT', path: '/c' }]],
			['otra', [{ method: 'GET', path: '/d' }]],
			['api1', []], ['api1', [{ path: '/e' }]], ['api1', undefined],
		]) try { botear.connections.addEndpoints(id, list); errors.push('ok'); } catch (e) { errors.push(e.status); }
		return { saved, errors: errors.join() };
	`)
	if failed || !strings.Contains(out, `"errors": "409,409,400,400,404,400,400,400"`) || strings.Contains(out, "X-Key") || strings.Contains(out, "secretSet") {
		t.Fatalf("salida: %s", out)
	}
	raw, _ := json.Marshal(f.endpoints)
	want := `[{"addedBy":"Gemini","description":"d","id":"ep_1","method":"GET","path":"/viejo","response":{"type":"string"},"source":"detected"},` +
		`{"addedBy":"MCP","description":"Turnos","method":"GET","path":"/turnos","response":{"items":{"fields":[{"name":"id","schema":{"type":"number"}},{"name":"nota","schema":{"type":"string"}},{"name":"extra","schema":{"type":"boolean"}}],"type":"object"},"type":"array"},"source":"manual"},` +
		`{"addedBy":"MCP","description":"","method":"POST","path":"/turnos","response":{"fields":[{"name":"ok","schema":{"type":"boolean"}}],"type":"object"},"source":"manual"},` +
		`{"addedBy":"MCP","description":"","method":"GET","path":"/suelto","response":null,"source":"manual"}]`
	if string(raw) != want {
		t.Fatalf("guardado:\n%s\nquería:\n%s", raw, want)
	}
}

func TestExpresionQueNoTermina(t *testing.T) {
	_, h := newApp(t, Limits{Timeout: 500 * time.Millisecond})
	start := time.Now()
	out, failed := execute(t, h, "return /^(a+)+(?=x)\\1b$/.test('a'.repeat(28) + 'c')")
	if !failed || !strings.Contains(out, "was stopped") || time.Since(start) > 500*time.Millisecond+killGrace+time.Second {
		t.Fatalf("expresión: %q en %v", out, time.Since(start))
	}
	if out, failed := execute(t, h, `return 1`); failed || out != "1" {
		t.Fatalf("después: %q", out)
	}
}

func TestDatosGrandes(t *testing.T) {
	_, h := newApp(t, Limits{})
	// Una respuesta grande pasa entera; datos que no se pueden mandar dan un error que el
	// código puede atajar, y las llamadas siguientes siguen bien.
	out, failed := execute(t, h, `const r = [];
		r.push(botear.flows.get('big').name.length)
		try { botear.flows.create({ name: 'x', definition: { big: 'y'.repeat(2e6) } }) } catch (e) { r.push(e.status) }
		try { botear.flows.create({ name: 'x', definition: { big: '"'.repeat(6e5) } }) } catch (e) { r.push(e.status) }
		try { botear.flows.get('x'.repeat(9e6)) } catch (e) { r.push(e.status) }
		r.push(botear.flows.list().length > 0)
		return r`)
	if failed || strings.Join(strings.Fields(out), "") != "[2097152,413,413,404,true]" {
		t.Fatalf("grandes: %q", out)
	}
	out, _ = execute(t, h, `return botear.conversations.list({ messages: Infinity })[0].messages.length`)
	if out != "1" {
		t.Fatalf("todos los mensajes: %q", out)
	}
}

func TestMemoria(t *testing.T) {
	_, h := newApp(t, Limits{Timeout: 20 * time.Second, MaxHeapBytes: 64 << 20})
	// Un bloque enorme de una vez y uno que crece de a poco: los dos cortan solo esa corrida.
	for _, code := range []string{
		`return 'ab'.repeat(6e8).length`,
		`const a = []; for (;;) a.push({ x: 'y'.repeat(100) + a.length })`,
	} {
		out, failed := execute(t, h, code)
		if !failed || !strings.Contains(out, "too much memory") {
			t.Fatalf("%.30q: %q", code, out)
		}
	}
	// Con algo de memoria, normal.
	if out, failed := execute(t, h, `return new Array(1e6).fill('abc').join('').length`); failed || out != "3000000" {
		t.Fatalf("normal: %q", out)
	}
}

func TestSalidaCortadaSinRomperLetras(t *testing.T) {
	o := &output{limit: 5}
	o.write("abcdñ")
	if got := o.b.String(); got != "abcd" || !o.cut {
		t.Fatalf("%q", got)
	}
}

func TestErrores(t *testing.T) {
	_, h := newApp(t, Limits{Timeout: 300 * time.Millisecond, MaxCalls: 3, MaxCodeBytes: 2000, MaxOutputBytes: 200, Concurrent: 1, QueueWait: time.Second})
	cases := []struct {
		code, want string
		failed     bool
	}{
		{`return botear.flows.get('nope')`, "BotearError: Flow not found. (status 404)", true},
		{`try { botear.flows.get('../users') } catch (e) { return e.status + ' ' + e.message }`, `404 Not found: the id is not valid.`, false},
		{`return botear.flows.get(5)`, "Pass the flow id as a string.", true},
		{`for (;;) {}`, "was stopped", true},
		{`for (let i = 0; i < 5; i++) botear.flows.list()`, "more than 3 calls", true},
		{`return 'x'.repeat(1000)`, "output cut at 0 KB", false},
		{`return (`, "SyntaxError: code.js: Line 2", true},
		{`throw 'boom'`, "Error: boom", true},
		{`return typeof __call + typeof __log + typeof require + typeof fetch`, `"undefinedundefinedundefinedundefined"`, false},
		{`await new Promise(() => {})`, "didn't finish", true},
		{`function f() { return f() } f()`, "Error", true},
		{strings.Repeat("x", 2001), "longer than", true},
		{`   `, "Send the JavaScript", true},
		{`botear.flows = null; return botear.flows === null`, "false", false},
		{`return botear.flows.create({ name: 'A', description: 'B' })`, "only be saved together with a definition", true},
	}
	for _, c := range cases {
		out, failed := execute(t, h, c.code)
		if !strings.Contains(out, c.want) {
			t.Errorf("%.40q: quería %q, salió %q", c.code, c.want, out)
		}
		if failed != c.failed {
			t.Errorf("%.40q: error %v", c.code, failed)
		}
	}
	// Borrar lo que usa el servidor no lo rompe.
	if out, failed := execute(t, h, `delete globalThis.__json; globalThis.__json = 5; return 1`); failed || out != "1" {
		t.Fatalf("__json: %q", out)
	}
	out, failed := execute(t, h, `const x = 1`)
	if failed || !strings.Contains(out, "Nothing was returned") {
		t.Fatalf("sin return: %q", out)
	}
	// El error de una línea dice la línea del código.
	out, _ = execute(t, h, "const a = 1;\nnull.x")
	if !strings.Contains(out, "code.js:2") {
		t.Fatalf("línea: %q", out)
	}
}

func TestCorridasALaVez(t *testing.T) {
	_, h := newApp(t, Limits{Timeout: 300 * time.Millisecond, MaxCalls: 10, MaxCodeBytes: 1000, MaxOutputBytes: 1000, Concurrent: 1, QueueWait: 50 * time.Millisecond})
	done := make(chan string)
	go func() {
		out, _ := execute(t, h, `for (;;) {}`)
		done <- out
	}()
	time.Sleep(50 * time.Millisecond)
	out, failed := execute(t, h, `return 1`)
	if !failed || !strings.Contains(out, "busy") {
		t.Fatalf("con el lugar ocupado: %q", out)
	}
	<-done
	if out, failed := execute(t, h, `return 1`); failed || out != "1" {
		t.Fatalf("después: %q", out)
	}
}

// Cada corrida termina con su proceso cerrado, sin dejar procesos colgados.
func TestSinProcesosColgados(t *testing.T) {
	_, h := newApp(t, Limits{})
	for i := 0; i < 5; i++ {
		if out, failed := execute(t, h, `return 1`); failed || out != "1" {
			t.Fatalf("corrida: %q", out)
		}
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Skip("sin /proc")
	}
	me := fmt.Sprint(os.Getpid())
	for _, e := range entries {
		stat, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(fields) > 1 && fields[0] == "Z" && fields[1] == me {
			t.Fatalf("proceso colgado: %s", e.Name())
		}
	}
}

// Una organización no ocupa todos los lugares: otra puede correr a la vez.
func TestCorridasPorOrganizacion(t *testing.T) {
	_, h := newApp(t, Limits{Timeout: 2 * time.Second, Concurrent: 4, PerOrg: 2, QueueWait: 50 * time.Millisecond})
	// Sin t.Fatalf: se llama también desde otras goroutines.
	run := func(org, code string) string {
		args, _ := json.Marshal(map[string]any{"code": code})
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"execute","arguments":`+string(args)+`}}`))
		req.Header.Set(svc.HeaderUser, "u1")
		req.Header.Set(svc.HeaderOrg, org)
		req.Header.Set(svc.HeaderRole, "owner")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out struct {
			Result struct {
				Content []struct{ Text string } `json:"content"`
			} `json:"result"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Result.Content) == 0 {
			return "bad answer: " + rec.Body.String()
		}
		return out.Result.Content[0].Text
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); run("o1", `for (;;) {}`) }()
	}
	time.Sleep(300 * time.Millisecond)
	if out := run("o1", `return 1`); !strings.Contains(out, "already has 2 runs going. Wait") {
		t.Errorf("misma organización: %q", out)
	}
	// Con dos esperando, la siguiente se rechaza enseguida.
	var waiting sync.WaitGroup
	for i := 0; i < 2; i++ {
		waiting.Add(1)
		go func() { defer waiting.Done(); run("o1", `return 1`) }()
	}
	time.Sleep(20 * time.Millisecond)
	start := time.Now()
	if out := run("o1", `return 1`); !strings.Contains(out, "and 2 waiting") || time.Since(start) > 40*time.Millisecond {
		t.Errorf("con la fila llena: %q en %v", out, time.Since(start))
	}
	waiting.Wait()
	if out := run("o2", `return 1`); out != "1" {
		t.Errorf("otra organización: %q", out)
	}
	wg.Wait()
	if out := run("o1", `return 1`); out != "1" {
		t.Errorf("después: %q", out)
	}
}

// Con un lugar de la organización que se libera pronto, la corrida espera en vez de fallar.
func TestEsperaLugarDeOrganizacion(t *testing.T) {
	_, h := newApp(t, Limits{Timeout: 5 * time.Second, Concurrent: 4, PerOrg: 1, QueueWait: 5 * time.Second})
	type answer struct {
		body string
		end  time.Time
	}
	done := make(chan answer, 1)
	go func() {
		args, _ := json.Marshal(map[string]any{"code": "const end = Date.now() + 500; while (Date.now() < end) {} return 'a'"})
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"execute","arguments":`+string(args)+`}}`))
		req.Header.Set(svc.HeaderUser, "u1")
		req.Header.Set(svc.HeaderOrg, "o1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		done <- answer{rec.Body.String(), time.Now()}
	}()
	time.Sleep(100 * time.Millisecond)
	secondStart := time.Now()
	out, failed := execute(t, h, `return 'b'`)
	secondEnd := time.Now()
	first := <-done
	if failed || out != `"b"` {
		t.Fatalf("segunda: %q", out)
	}
	if !strings.Contains(first.body, `\"a\"`) {
		t.Fatalf("primera: %s", first.body)
	}
	// La segunda esperó a que la primera liberara el lugar (la primera dura 500 ms).
	if secondEnd.Sub(secondStart) < 300*time.Millisecond {
		t.Fatalf("la segunda no esperó: %v", secondEnd.Sub(secondStart))
	}
}
