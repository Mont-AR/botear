// e2e recorre los criterios de una instalación local de Botear contra el gateway y un Telegram simulado.
//
//	e2e -fase crear      instala, crea la cuenta, el flujo, el bot y lo conecta a Telegram
//	e2e -fase verificar  después de reiniciar los servicios: el flujo y el bot siguen guardados y el bot responde
//	e2e -fase whatsapp   con una URL pública: conecta un bot a WhatsApp y le escribe
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	email     = "duena@example.com"
	password  = "una-clave-larga-de-prueba"
	flowName  = "Turnos peluquería"
	botName   = "Soporte"
	saludo    = "¡Hola! Soy el bot de prueba de Botear."
	opcion    = "I want more information"
	respuesta = "Tell us what you need and we'll answer here."
	stockHola = "¿Qué querés consultar?"
)

var (
	gateway  = env("GATEWAY_URL", "http://gateway:8080")
	telegram = env("TELEGRAM_URL", "http://fake-telegram:8090")
	whatsapp = env("WHATSAPP_URL", "http://fake-whatsapp:8092")
	token    = env("TELEGRAM_TOKEN", "123456:TEST-TOKEN")
	apisURL  = env("FAKE_APIS_URL", "http://fake-apis:8091")
	apiKey   = env("FAKE_API_KEY", "test-api-key")
	client   *http.Client
	fallas   int
)

func env(k, v string) string {
	if x := os.Getenv(k); x != "" {
		return x
	}
	return v
}

type resp struct {
	Code   int
	Body   []byte
	Header http.Header
}

func (r resp) json(v any) { _ = json.Unmarshal(r.Body, v) }

func do(method, url string, body any) resp {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Botear-Client", "e2e")
	res, err := client.Do(req)
	if err != nil {
		return resp{Code: 0, Body: []byte(err.Error())}
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{Code: res.StatusCode, Body: b, Header: res.Header}
}

func api(method, path string, body any) resp { return do(method, gateway+"/api"+path, body) }

// criterio corre una comprobación y muestra si pasó.
func criterio(nombre string, f func() error) bool {
	if err := f(); err != nil {
		fallas++
		fmt.Printf("✗ %s: %v\n", nombre, err)
		return false
	}
	fmt.Printf("✓ %s\n", nombre)
	return true
}

func esperar(cada time.Duration, hasta time.Duration, f func() error) error {
	limite := time.Now().Add(hasta)
	for {
		err := f()
		if err == nil || time.Now().After(limite) {
			return err
		}
		time.Sleep(cada)
	}
}

func expect(r resp, code int, que string) error {
	if r.Code != code {
		return fmt.Errorf("%s: esperaba %d y llegó %d: %s", que, code, r.Code, strings.TrimSpace(string(r.Body)))
	}
	return nil
}

type flow struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Definition map[string]any `json:"definition"`
	UpdatedAt  int64          `json:"updatedAt"`
}

type bot struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	FlowID     string `json:"flowId"`
	Connection struct {
		Status  string  `json:"status"`
		Mode    *string `json:"mode"`
		Address *string `json:"address"`
	} `json:"connection"`
}

type enviado struct {
	ChatID any    `json:"chat_id"`
	Text   string `json:"text"`
}

func enviados() []enviado {
	r := do("GET", telegram+"/test/sent", nil)
	var out struct{ Sent []enviado }
	r.json(&out)
	return out.Sent
}

// escribir simula que un contacto le escribe al bot y espera la respuesta en Telegram.
func escribir(chat int64, texto, espera string) error {
	antes := len(enviados())
	if r := do("POST", telegram+"/test/messages", map[string]any{"chatId": chat, "name": "Ana", "username": "ana_prueba", "text": texto}); r.Code != 201 {
		return fmt.Errorf("no se pudo simular el mensaje: %d", r.Code)
	}
	return esperar(500*time.Millisecond, 30*time.Second, func() error {
		for _, m := range enviados()[antes:] {
			if strings.HasPrefix(m.Text, espera) && fmt.Sprint(m.ChatID) == fmt.Sprint(chat) {
				return nil
			}
		}
		return fmt.Errorf("el bot no respondió %q a %q en 30 s", espera, texto)
	})
}

func crear() {
	var flowID, botID string
	criterio("Instalar localmente: el gateway responde y sirve la interfaz", func() error {
		err := esperar(time.Second, 90*time.Second, func() error {
			return expect(api("GET", "/setup", nil), 200, "GET /api/setup")
		})
		if err != nil {
			return err
		}
		r := do("GET", gateway+"/", nil)
		if r.Code != 200 || !strings.Contains(strings.ToLower(string(r.Body)), "<!doctype html") {
			return fmt.Errorf("GET / no devolvió la interfaz (%d)", r.Code)
		}
		return nil
	})
	criterio("Generar el usuario local: cuenta del dueño y sesión", func() error {
		var s struct{ NeedsSetup bool }
		api("GET", "/setup", nil).json(&s)
		if !s.NeedsSetup {
			return fmt.Errorf("la instalación ya tenía una cuenta; la prueba necesita una base nueva")
		}
		r := api("POST", "/setup", map[string]any{"name": "Ana Dueña", "organization": "Peluquería Prueba", "email": email, "password": password, "timeZone": "America/Argentina/Buenos_Aires"})
		if r.Code != 200 && r.Code != 201 {
			return expect(r, 201, "POST /api/setup")
		}
		if strings.Contains(string(r.Body), "token") {
			return fmt.Errorf("la respuesta del setup trae un token")
		}
		if c := r.Header.Get("Set-Cookie"); !strings.Contains(c, "HttpOnly") {
			return fmt.Errorf("la cookie de sesión no es HttpOnly: %q", c)
		}
		return expect(api("GET", "/me", nil), 200, "GET /api/me")
	})
	criterio("Crear flujos: flujo nuevo y chat de prueba", func() error {
		r := api("POST", "/flows", map[string]any{"name": "Turnos"})
		if err := expect(r, 201, "POST /api/flows"); err != nil {
			return err
		}
		var f flow
		r.json(&f)
		flowID = f.ID
		sim := api("POST", "/flows/simulate", map[string]any{"definition": f.Definition, "state": nil, "input": nil, "apiMode": "error"})
		return expect(sim, 200, "POST /api/flows/simulate")
	})
	criterio("Guardar el flujo: cambios guardados", func() error {
		var f flow
		api("GET", "/flows/"+flowID, nil).json(&f)
		nodes := f.Definition["nodes"].(map[string]any)
		nodes["start"].(map[string]any)["message"] = saludo
		if err := expect(api("PUT", "/flows/"+flowID, map[string]any{"name": flowName, "definition": f.Definition}), 200, "PUT /api/flows"); err != nil {
			return err
		}
		var back flow
		api("GET", "/flows/"+flowID, nil).json(&back)
		if back.Name != flowName {
			return fmt.Errorf("el nombre guardado es %q", back.Name)
		}
		return nil
	})
	criterio("Crear un bot de Telegram con ese flujo", func() error {
		r := api("POST", "/bots", map[string]any{"name": botName, "service": "telegram", "flowId": flowID})
		if err := expect(r, 201, "POST /api/bots"); err != nil {
			return err
		}
		var b bot
		r.json(&b)
		botID = b.ID
		return nil
	})
	criterio("Asociar el bot a Telegram: token, prueba de conexión y respuesta a un contacto", func() error {
		api("PUT", "/bots/"+botID+"/connection", map[string]any{"values": map[string]string{}, "secrets": map[string]string{"botToken": "999:TOKEN-EQUIVOCADO"}})
		if r := api("POST", "/bots/"+botID+"/connection/test", nil); r.Code != 400 {
			return fmt.Errorf("un token equivocado debería fallar y respondió %d", r.Code)
		}
		if err := expect(api("PUT", "/bots/"+botID+"/connection", map[string]any{"values": map[string]string{}, "secrets": map[string]string{"botToken": token}}), 200, "guardar conexión"); err != nil {
			return err
		}
		r := api("POST", "/bots/"+botID+"/connection/test", nil)
		if err := expect(r, 200, "probar conexión"); err != nil {
			return err
		}
		var b bot
		r.json(&b)
		if b.Connection.Status != "connected" || b.Connection.Mode == nil || *b.Connection.Mode != "polling" {
			return fmt.Errorf("conexión inesperada: %s", r.Body)
		}
		if strings.Contains(string(api("GET", "/bots/"+botID, nil).Body), token) {
			return fmt.Errorf("la API devuelve el token del bot")
		}
		if err := escribir(555, "hola", saludo); err != nil {
			return err
		}
		if err := escribir(555, opcion, respuesta); err != nil {
			return err
		}
		var c struct {
			Conversations []struct{ ContactName string }
			Messages      []struct{ Body string }
		}
		api("GET", "/conversations", nil).json(&c)
		if len(c.Conversations) != 1 || len(c.Messages) < 4 {
			return fmt.Errorf("se esperaba 1 conversación con 4 mensajes: %d conversaciones, %d mensajes", len(c.Conversations), len(c.Messages))
		}
		return nil
	})
	criterio("Pausar el bot: los mensajes se guardan sin responder, y al reanudarlo solo responde los nuevos", func() error {
		estado := func(s string) error {
			return expect(api("PUT", "/bots/"+botID+"/status", map[string]string{"status": s}), 200, "pasar el bot a "+s)
		}
		if err := estado("paused"); err != nil {
			return err
		}
		antes := len(enviados())
		if r := do("POST", telegram+"/test/messages", map[string]any{"chatId": 555, "name": "Ana", "username": "ana_prueba", "text": "mensaje en pausa"}); r.Code != 201 {
			return fmt.Errorf("no se pudo simular el mensaje: %d", r.Code)
		}
		if err := esperar(500*time.Millisecond, 15*time.Second, func() error {
			if !strings.Contains(string(api("GET", "/conversations", nil).Body), "mensaje en pausa") {
				return fmt.Errorf("el mensaje no se guardó con el bot pausado")
			}
			return nil
		}); err != nil {
			return err
		}
		if err := estado("active"); err != nil {
			return err
		}
		// Dos consultas de margen: si fuera a responder el mensaje viejo, lo haría acá.
		time.Sleep(5 * time.Second)
		if n := len(enviados()) - antes; n != 0 {
			return fmt.Errorf("respondió %d veces a un mensaje que llegó en pausa", n)
		}
		return escribir(555, "hola", "")
	})
	conectarAPI(botID, flowID)
	aiID := conectarIA()
	pasoIA(botID, flowID, aiID)
	crearConIA(aiID)
	asistente(aiID)
	importarFlujo(flowID)
	mcpModoCodigo(flowID)
	oauthLocal()
	volverAlInicio()
	guardadoConVersion()
}

// guardadoConVersion guarda con la versión leída y comprueba que una versión vieja no pisa nada.
func guardadoConVersion() {
	criterio("Guardar un flujo con una versión vieja no pisa lo guardado mientras tanto", func() error {
		r := api("POST", "/flows", map[string]any{"name": "Versiones"})
		if err := expect(r, 201, "POST /api/flows"); err != nil {
			return err
		}
		var creado flow
		r.json(&creado)
		defer api("DELETE", "/flows/"+creado.ID, nil)
		guardar := func(nombre string, version int64) resp {
			return api("PUT", "/flows/"+creado.ID, map[string]any{"name": nombre, "definition": creado.Definition, "version": version})
		}
		r = guardar("Primero", creado.UpdatedAt)
		if err := expect(r, 200, "PUT /api/flows con la versión leída"); err != nil {
			return err
		}
		var primero flow
		r.json(&primero)
		if err := expect(guardar("Viejo", creado.UpdatedAt), 409, "PUT /api/flows con una versión vieja"); err != nil {
			return err
		}
		var ahora flow
		api("GET", "/flows/"+creado.ID, nil).json(&ahora)
		if ahora.Name != "Primero" || ahora.UpdatedAt != primero.UpdatedAt {
			return fmt.Errorf("el guardado viejo pisó el nuevo: %s (%d)", ahora.Name, ahora.UpdatedAt)
		}
		return nil
	})
}

// volverAlInicio guarda un flujo con una vuelta al inicio de cada tipo y lo prueba en el chat de prueba.
func volverAlInicio() {
	criterio("Volver al inicio y empezar de nuevo: el flujo se guarda y el chat conserva o borra lo guardado", func() error {
		pos := map[string]any{"x": 0, "y": 0}
		def := map[string]any{"schemaVersion": 1, "start": "inicio", "nodes": map[string]any{
			"inicio": map[string]any{"message": "Hola {{nombre}}", "options": []any{map[string]any{"label": "Empezar", "next": "nombre"}}, "position": pos},
			"nombre": map[string]any{"message": "¿Nombre?", "options": []any{}, "saveAs": "nombre", "freeText": map[string]any{"next": "menu"}, "position": pos},
			"menu": map[string]any{"message": "Listo", "options": []any{
				map[string]any{"label": "Volver", "next": "volver"},
				map[string]any{"label": "Reiniciar", "next": "reiniciar"},
			}, "position": pos},
			"volver":    map[string]any{"kind": "goto", "mode": "start", "message": "Volvemos, {{nombre}}", "position": pos},
			"reiniciar": map[string]any{"kind": "goto", "mode": "restart", "message": "", "position": pos},
		}}
		r := api("POST", "/flows", map[string]any{"name": "Menú con vuelta"})
		if err := expect(r, 201, "POST /api/flows"); err != nil {
			return err
		}
		var creado flow
		r.json(&creado)
		defer api("DELETE", "/flows/"+creado.ID, nil)
		if err := expect(api("PUT", "/flows/"+creado.ID, map[string]any{"name": "Menú con vuelta", "definition": def}), 200, "PUT /api/flows con vuelta al inicio"); err != nil {
			return err
		}
		leido := api("GET", "/flows/"+creado.ID, nil)
		if err := expect(leido, 200, "GET /api/flows"); err != nil {
			return err
		}
		var guardado flow
		leido.json(&guardado)
		nodos, _ := guardado.Definition["nodes"].(map[string]any)
		volver, _ := nodos["volver"].(map[string]any)
		reiniciar, _ := nodos["reiniciar"].(map[string]any)
		if volver["kind"] != "goto" || volver["mode"] != "start" || volver["message"] != "Volvemos, {{nombre}}" || reiniciar["mode"] != "restart" {
			return fmt.Errorf("las vueltas guardadas quedaron así: %v, %v", volver, reiniciar)
		}
		// El chat de prueba usa lo que se guardó.
		def = guardado.Definition
		type sim struct {
			State struct {
				NodeID    *string        `json:"nodeId"`
				Variables map[string]any `json:"variables"`
			} `json:"state"`
			Replies []string `json:"replies"`
		}
		charlar := func(inputs ...string) (sim, error) {
			var out sim
			var state any
			for _, input := range append([]string{"hola"}, inputs...) {
				r := api("POST", "/flows/simulate", map[string]any{"definition": def, "state": state, "input": input, "apiMode": "sample"})
				if err := expect(r, 200, "POST /api/flows/simulate"); err != nil {
					return out, err
				}
				out = sim{}
				r.json(&out)
				state = out.State
			}
			return out, nil
		}
		volvio, err := charlar("1", "Ana", "1")
		if err != nil {
			return err
		}
		if len(volvio.Replies) != 2 || volvio.Replies[0] != "Volvemos, Ana" || !strings.HasPrefix(volvio.Replies[1], "Hola Ana") || volvio.State.Variables["nombre"] != "Ana" {
			return fmt.Errorf("volver al inicio: %+v", volvio)
		}
		empezo, err := charlar("1", "Ana", "2")
		if err != nil {
			return err
		}
		if len(empezo.Replies) != 1 || !strings.HasPrefix(empezo.Replies[0], "Hola \n") || len(empezo.State.Variables) != 0 {
			return fmt.Errorf("empezar de nuevo: %+v", empezo)
		}
		return nil
	})
}

// mcpLlamar manda un mensaje JSON-RPC a /mcp con un token, como lo haría un harness.
func mcpLlamar(token string, msg map[string]any) (int, map[string]any) {
	b, _ := json.Marshal(msg)
	req, _ := http.NewRequest("POST", gateway+"/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := (&http.Client{Timeout: 70 * time.Second}).Do(req)
	if err != nil {
		return 0, nil
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// mcpModoCodigo usa Botear desde un harness: crea un token, se conecta por MCP y con código
// lista, exporta, importa y prueba un flujo.
func mcpModoCodigo(flowID string) {
	criterio("MCP en modo código: con un token, el harness lista, exporta, importa y prueba flujos y agrega un endpoint a una API", func() error {
		r := api("POST", "/me/tokens", map[string]any{"name": "e2e", "expiresInDays": 1})
		if err := expect(r, 201, "POST /api/me/tokens"); err != nil {
			return err
		}
		var created struct {
			Token struct{ ID string }
			Value string
		}
		r.json(&created)
		if !strings.HasPrefix(created.Value, "btr_") {
			return fmt.Errorf("el token no tiene el formato esperado")
		}
		if strings.Contains(string(api("GET", "/me/tokens", nil).Body), created.Value) {
			return fmt.Errorf("la lista de tokens muestra el valor")
		}
		if code, _ := mcpLlamar("", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}); code != 401 {
			return fmt.Errorf("sin token se esperaba 401 y respondió %d", code)
		}
		code, out := mcpLlamar(created.Value, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize",
			"params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "e2e", "version": "1"}}})
		result, _ := out["result"].(map[string]any)
		if code != 200 || result["protocolVersion"] != "2025-06-18" {
			return fmt.Errorf("initialize: %d %v", code, out)
		}
		_, out = mcpLlamar(created.Value, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
		if tools, _ := out["result"].(map[string]any)["tools"].([]any); len(tools) != 2 {
			return fmt.Errorf("tools/list: %v", out)
		}
		code_ := fmt.Sprintf(`
			const file = botear.flows.export(%q);
			const copy = botear.flows.import(file, { name: 'Desde MCP' });
			const test = botear.flows.chat(copy.flow.id, []);
			const api = botear.connections.api().find(c => c.name === 'Stock');
			botear.connections.addEndpoints(api.id, [{ method: 'GET', path: '/desde-mcp', responseExample: { ok: true } }]);
			return { names: botear.flows.list().map(f => f.name), copy: copy.flow.id, greeting: test.transcript[0].text };
		`, flowID)
		_, out = mcpLlamar(created.Value, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call",
			"params": map[string]any{"name": "execute", "arguments": map[string]any{"code": code_}}})
		result, _ = out["result"].(map[string]any)
		content, _ := result["content"].([]any)
		if result == nil || result["isError"] != false || len(content) != 1 {
			return fmt.Errorf("execute: %v", out)
		}
		text, _ := content[0].(map[string]any)["text"].(string)
		var got struct {
			Names    []string
			Copy     string
			Greeting string
		}
		if err := json.Unmarshal([]byte(text), &got); err != nil || got.Copy == "" || !strings.HasPrefix(got.Greeting, saludo) || !strings.Contains(strings.Join(got.Names, "|"), "Desde MCP") {
			return fmt.Errorf("execute devolvió %s", text)
		}
		var apis struct {
			Connections []struct {
				Name      string
				Endpoints []struct{ ID, Path string }
			}
		}
		api("GET", "/api-connections", nil).json(&apis)
		paths := ""
		for _, c := range apis.Connections {
			for _, e := range c.Endpoints {
				if c.Name == "Stock" && e.ID != "" {
					paths += e.Path + " "
				}
			}
		}
		if paths != "/stock /desde-mcp " {
			return fmt.Errorf("endpoints después de agregar uno por MCP: %q", paths)
		}
		if err := expect(api("DELETE", "/me/tokens/"+created.Token.ID, nil), 204, "DELETE /api/me/tokens/:id"); err != nil {
			return err
		}
		if code, _ := mcpLlamar(created.Value, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "ping"}); code != 401 {
			return fmt.Errorf("con el token borrado se esperaba 401 y respondió %d", code)
		}
		return nil
	})
}

// importarFlujo exporta un flujo como lo hace la interfaz y lo importa como flujo nuevo. Un paso
// que apunta a una conexión de otra instalación queda sin conexión.
func importarFlujo(flowID string) {
	criterio("Importar y exportar flujos: el flujo exportado vuelve como flujo nuevo", func() error {
		var f flow
		if err := expect(api("GET", "/flows/"+flowID, nil), 200, "GET /api/flows/:id"); err != nil {
			return err
		}
		api("GET", "/flows/"+flowID, nil).json(&f)
		nodes, _ := f.Definition["nodes"].(map[string]any)
		if nodes == nil {
			return fmt.Errorf("el flujo no tiene pasos")
		}
		nodes["externo"] = map[string]any{"kind": "api", "connectionId": "api_de_otra_instalacion", "method": "GET", "path": "/x", "position": map[string]any{"x": 0, "y": 0}}
		r := api("POST", "/flows/import", map[string]any{"name": flowName + " (importado)", "description": "Exportado", "definition": f.Definition})
		if err := expect(r, 201, "POST /api/flows/import"); err != nil {
			return err
		}
		var out struct {
			Flow               flow
			ClearedConnections int
		}
		r.json(&out)
		imported, _ := out.Flow.Definition["nodes"].(map[string]any)
		start, _ := imported["start"].(map[string]any)
		externo, _ := imported["externo"].(map[string]any)
		if out.Flow.ID == flowID || start["message"] != saludo || out.ClearedConnections != 1 || externo["connectionId"] != "" {
			return fmt.Errorf("el flujo importado no es el esperado: %+v", out)
		}
		if r := api("POST", "/flows/import", map[string]any{"name": "Roto", "definition": map[string]any{"start": "a"}}); r.Code != 400 {
			return fmt.Errorf("importar algo que no es un flujo: se esperaba 400 y respondió %d", r.Code)
		}
		return nil
	})
}

// llamadas cuenta los pedidos que recibieron las APIs simuladas en una ruta.
func llamadas(path string) int {
	var calls struct{ Calls []map[string]string }
	do("GET", apisURL+"/test/calls", nil).json(&calls)
	n := 0
	for _, c := range calls.Calls {
		if c["path"] == path {
			n++
		}
	}
	return n
}

// conectarIA conecta modelos simulados con la forma de la API de Claude y la de OpenAI, y
// prueba cada conexión. La clave queda cifrada y nunca vuelve.
func conectarIA() (claudeID string) {
	criterio("Conectar la IA: Claude y un proveedor con la forma de OpenAI listan sus modelos y responden la prueba", func() error {
		conexiones := []struct{ provider, model, url, effort string }{
			{"anthropic", "claude-opus-5-5", apisURL + "/anthropic", "medium"},
			{"deepseek", "deepseek-chat", apisURL + "/openai/v1", ""},
			{"gemini", "deepseek-chat", apisURL + "/openai/v1", ""},
			{"groq", "deepseek-chat", apisURL + "/openai/v1", ""},
			{"openrouter", "deepseek-chat", apisURL + "/openai/v1", ""},
			// OpenCode habla con Claude de una forma y con los demás de otra, según su catálogo.
			{"opencode", "claude-haiku-5-5", apisURL + "/opencode", ""},
			{"opencode", "glm-5.3", apisURL + "/opencode", ""},
		}
		for _, c := range conexiones {
			// El formulario muestra los modelos que ofrece el proveedor con esa URL y esa clave.
			r := api("POST", "/ai-connections/models", map[string]any{"provider": c.provider, "baseUrl": c.url, "secret": apiKey})
			if err := expect(r, 200, "POST /api/ai-connections/models ("+c.provider+")"); err != nil {
				return err
			}
			var list struct {
				Models []struct {
					ID      string
					Efforts []string
				}
			}
			r.json(&list)
			if !slices.ContainsFunc(list.Models, func(m struct {
				ID      string
				Efforts []string
			}) bool {
				return m.ID == c.model
			}) {
				return fmt.Errorf("%s listó %+v", c.provider, list.Models)
			}
			if c.provider == "anthropic" && len(list.Models[0].Efforts) != 5 {
				return fmt.Errorf("Claude no informó los niveles de esfuerzo: %+v", list.Models[0])
			}
			r = api("POST", "/ai-connections", map[string]any{"name": "Asistente " + c.provider + " " + c.model, "provider": c.provider, "model": c.model, "baseUrl": c.url, "secret": apiKey, "effort": c.effort})
			if err := expect(r, 201, "POST /api/ai-connections ("+c.provider+")"); err != nil {
				return err
			}
			if strings.Contains(string(r.Body), apiKey) {
				return fmt.Errorf("la API devuelve la clave de la IA")
			}
			var created struct{ ID, Effort string }
			r.json(&created)
			if created.Effort != c.effort {
				return fmt.Errorf("la conexión guardó el esfuerzo %q y se esperaba %q", created.Effort, c.effort)
			}
			if c.provider == "anthropic" {
				claudeID = created.ID
			}
			r = api("POST", "/ai-connections/"+created.ID+"/test", nil)
			if err := expect(r, 200, "probar la conexión ("+c.provider+")"); err != nil {
				return err
			}
			var t struct{ Reply string }
			r.json(&t)
			if t.Reply != "Connection OK." {
				return fmt.Errorf("%s respondió %q", c.provider, t.Reply)
			}
		}
		if err := expect(api("PUT", "/ai-connections/tasks", map[string]any{"tasks": map[string]string{"assistant": claudeID}}), 200, "elegir la IA del asistente"); err != nil {
			return err
		}
		if strings.Contains(string(api("GET", "/ai-connections", nil).Body), apiKey) {
			return fmt.Errorf("la lista de conexiones a la IA devuelve la clave")
		}
		// Una clave equivocada da un error claro y no rompe nada, también al probar sin guardar.
		mal := map[string]any{"name": "Clave mala", "provider": "openai", "model": "gpt", "baseUrl": apisURL + "/openai/v1", "secret": "mala"}
		if r := api("POST", "/ai-connections/test", mal); r.Code != 424 || !strings.Contains(string(r.Body), "rejected the API key") {
			return fmt.Errorf("probar sin guardar con una clave mala: %d %s", r.Code, r.Body)
		}
		r := api("POST", "/ai-connections", mal)
		var mala struct{ ID string }
		r.json(&mala)
		r = api("POST", "/ai-connections/"+mala.ID+"/test", nil)
		if r.Code != 424 || !strings.Contains(string(r.Body), "rejected the API key") {
			return fmt.Errorf("con una clave mala se esperaba 424 con un mensaje claro: %d %s", r.Code, r.Body)
		}
		if err := expect(api("DELETE", "/ai-connections/"+mala.ID, nil), 204, "borrar la conexión"); err != nil {
			return err
		}
		if n := llamadas("/anthropic/v1/messages") + llamadas("/openai/v1/chat/completions") + llamadas("/opencode/anthropic/v1/messages") + llamadas("/opencode/openai/v1/chat/completions"); n != len(conexiones)+2 {
			return fmt.Errorf("los modelos recibieron %d pedidos y se esperaban %d, uno por conexión y los dos de la clave mala", n, len(conexiones)+2)
		}
		return nil
	})
	return claudeID
}

// pasoIA arma un flujo con un paso de IA que responde con la información del negocio y
// pasa a una persona cuando el contacto lo pide. Lo prueba en el chat de prueba y en Telegram.
func pasoIA(botID, flowID, aiID string) {
	criterio("Paso de IA: responde con la información del flujo y pasa a una persona", func() error {
		if aiID == "" {
			return fmt.Errorf("no hay conexión a la IA")
		}
		const horario = "Abrimos de lunes a viernes de 9 a 18."
		definition := map[string]any{
			"schemaVersion": 1,
			"start":         "inicio",
			"nodes": map[string]any{
				"inicio": map[string]any{"message": "Hola, soy el asistente de Mates del Sur.", "options": []any{map[string]any{"label": "Consultas", "next": "ia"}}, "position": map[string]int{"x": 0, "y": 0}},
				"ia": map[string]any{
					"kind": "ai", "connectionId": aiID, "message": "Preguntame lo que quieras.",
					"instructions": "Respondé corto y con amabilidad.", "knowledge": horario + "\nEnviamos a todo el país.",
					"options": []any{map[string]any{"label": "Hablar con un asesor", "next": "asesor"}},
					"onError": "falla", "position": map[string]int{"x": 0, "y": 160},
				},
				"asesor": map[string]any{"message": "Te paso con una persona del equipo.", "handoff": true, "options": []any{}, "position": map[string]int{"x": 0, "y": 320}},
				"falla":  map[string]any{"message": "No pude responder ahora.", "options": []any{}, "position": map[string]int{"x": 240, "y": 320}},
			},
		}
		r := api("POST", "/flows", map[string]any{"name": "Asistente"})
		if err := expect(r, 201, "POST /api/flows"); err != nil {
			return err
		}
		var f flow
		r.json(&f)
		if err := expect(api("PUT", "/flows/"+f.ID, map[string]any{"name": "Asistente", "definition": definition}), 200, "guardar el flujo con paso de IA"); err != nil {
			return err
		}
		respuesta := "Según la información del negocio: " + horario
		// El chat de prueba responde con el modelo de la conexión.
		var sim struct{ Replies []string }
		r = api("POST", "/flows/simulate", map[string]any{"definition": definition, "state": map[string]any{"nodeId": "ia"}, "input": "¿Qué horario tienen?"})
		if err := expect(r, 200, "chat de prueba con IA"); err != nil {
			return err
		}
		r.json(&sim)
		if len(sim.Replies) != 1 || sim.Replies[0] != respuesta {
			return fmt.Errorf("el chat de prueba respondió %q", sim.Replies)
		}
		if err := expect(api("PUT", "/bots/"+botID, map[string]any{"name": botName, "flowId": f.ID}), 200, "cambiar el flujo del bot"); err != nil {
			return err
		}
		pasos := [][2]string{
			{"hola", "Hola, soy el asistente de Mates del Sur."},
			{"1", "Preguntame lo que quieras."},
			{"¿Qué horario tienen?", respuesta},
			{"¿Y los sábados?", respuesta},
			{"Quiero hablar con un asesor", "Te paso con una persona del equipo."},
		}
		for _, p := range pasos {
			if err := escribir(558, p[0], p[1]); err != nil {
				return err
			}
		}
		// El modelo recibió el flujo, la información del negocio y la conversación anterior.
		var calls struct{ Calls []map[string]string }
		do("GET", apisURL+"/test/calls", nil).json(&calls)
		var sabados map[string]string
		for _, c := range calls.Calls {
			if c["last"] == "¿Y los sábados?" {
				sabados = c
			}
		}
		if sabados == nil || sabados["messages"] != "3" || !strings.Contains(sabados["system"], "Respondé corto") ||
			!strings.Contains(sabados["system"], "Hola, soy el asistente de Mates del Sur.") {
			return fmt.Errorf("el modelo no recibió el contexto esperado: %+v", sabados)
		}
		if r := api("DELETE", "/ai-connections/"+aiID, nil); r.Code != 409 {
			return fmt.Errorf("se pudo borrar una conexión a la IA en uso (%d)", r.Code)
		}
		return expect(api("PUT", "/bots/"+botID, map[string]any{"name": botName, "flowId": flowID}), 200, "volver al flujo del bot")
	})
}

// crearConIA arma un flujo conversando con la IA: la primera versión del modelo simulado trae
// un paso vacío, flows le pide la corrección, después se agrega un cambio y se guarda el flujo.
func crearConIA(aiID string) {
	criterio("Crear un flujo conversando con la IA: arma el borrador, corrige sus problemas y se guarda", func() error {
		if aiID == "" {
			return fmt.Errorf("no hay conexión a la IA")
		}
		type borrador struct {
			Reply      string
			Name       string
			Definition json.RawMessage
			Issues     []map[string]any
		}
		pedido := "Armá un flujo para una pizzería: menú, consultas y pasar con una persona."
		msgs := []map[string]string{{"role": "user", "content": pedido}}
		antes := llamadasConFormato()
		var b borrador
		r := api("POST", "/flows/assistant", map[string]any{"connectionId": aiID, "messages": msgs, "definition": nil})
		if err := expect(r, 200, "POST /api/flows/assistant"); err != nil {
			return err
		}
		r.json(&b)
		if len(b.Issues) != 0 || b.Name != "Pizzería" || !strings.Contains(string(b.Definition), "Muzzarella") {
			return fmt.Errorf("primer borrador: %+v", b)
		}
		if n := llamadasConFormato() - antes; n != 2 {
			return fmt.Errorf("se esperaban 2 llamadas al modelo (borrador y corrección), hubo %d", n)
		}
		msgs = append(msgs, map[string]string{"role": "assistant", "content": b.Reply}, map[string]string{"role": "user", "content": "Agregá las promos"})
		r = api("POST", "/flows/assistant", map[string]any{"connectionId": aiID, "messages": msgs, "definition": b.Definition})
		if err := expect(r, 200, "pedir un cambio"); err != nil {
			return err
		}
		r.json(&b)
		if len(b.Issues) != 0 || !strings.Contains(string(b.Definition), "2x1") {
			return fmt.Errorf("el cambio no llegó al borrador: %+v", b)
		}
		r = api("POST", "/flows", map[string]any{"name": b.Name})
		if err := expect(r, 201, "crear el flujo de la IA"); err != nil {
			return err
		}
		var f flow
		r.json(&f)
		if err := expect(api("PUT", "/flows/"+f.ID, map[string]any{"name": b.Name, "definition": b.Definition}), 200, "guardar el flujo de la IA"); err != nil {
			return err
		}
		var sim struct{ Replies []string }
		r = api("POST", "/flows/simulate", map[string]any{"definition": b.Definition, "input": "hola"})
		if err := expect(r, 200, "probar el flujo de la IA"); err != nil {
			return err
		}
		r.json(&sim)
		if len(sim.Replies) != 1 || !strings.Contains(sim.Replies[0], "¡Hola! Somos la pizzería.") || !strings.Contains(sim.Replies[0], "Promos") {
			return fmt.Errorf("el flujo de la IA respondió %q", sim.Replies)
		}
		return nil
	})
}

// asistente prueba el turno de chat con herramientas que usa la barra del asistente: el modelo
// pide una herramienta, la interfaz la corre y le devuelve el resultado, y el modelo contesta.
func asistente(aiID string) {
	criterio("Asistente de la barra: el modelo pide una herramienta y contesta con su resultado", func() error {
		if aiID == "" {
			return fmt.Errorf("no hay conexión a la IA")
		}
		tools := []map[string]any{{
			"name":        "get_overview",
			"description": "Everything in the person's Botear.",
			"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
		}}
		mensajes := []map[string]any{{"role": "user", "content": "¿Qué flujos tengo?"}}
		r := api("POST", "/ai-connections/"+aiID+"/chat", map[string]any{"system": "You are the assistant inside Botear.", "messages": mensajes, "tools": tools})
		if err := expect(r, 200, "primer turno del asistente"); err != nil {
			return err
		}
		var turno struct {
			Text      string
			ToolCalls []struct {
				ID, Name string
				Input    map[string]any
			}
			Raw json.RawMessage
		}
		r.json(&turno)
		if len(turno.ToolCalls) != 1 || turno.ToolCalls[0].Name != "get_overview" {
			return fmt.Errorf("se esperaba que el modelo pidiera get_overview: %s", r.Body)
		}
		mensajes = append(mensajes,
			map[string]any{"role": "assistant", "content": turno.Text, "toolCalls": turno.ToolCalls, "raw": turno.Raw},
			map[string]any{"role": "tool", "toolCallId": turno.ToolCalls[0].ID, "content": `{"flows":["Pizzería"]}`},
		)
		r = api("POST", "/ai-connections/"+aiID+"/chat", map[string]any{"system": "You are the assistant inside Botear.", "messages": mensajes, "tools": tools})
		if err := expect(r, 200, "segundo turno del asistente"); err != nil {
			return err
		}
		r.json(&turno)
		if len(turno.ToolCalls) != 0 || !strings.Contains(turno.Text, "Pizzería") {
			return fmt.Errorf("el modelo no contestó con el resultado de la herramienta: %s", r.Body)
		}
		return nil
	})
}

// llamadasConFormato cuenta las veces que se le pidió un flujo al modelo simulado.
func llamadasConFormato() int {
	var calls struct{ Calls []map[string]string }
	do("GET", apisURL+"/test/calls", nil).json(&calls)
	n := 0
	for _, c := range calls.Calls {
		if strings.Contains(c["system"], "<flow_format>") {
			n++
		}
	}
	return n
}

// conectarAPI recorre las APIs externas: conexión con secreto cifrado, endpoints, un flujo con
// un paso de API y un bot de verdad que responde con los datos de la API. Al final el bot
// vuelve a su flujo, para que la fase verificar lo encuentre como estaba.
func conectarAPI(botID, flowID string) {
	criterio("Conectar una API externa: el bot responde con los datos de la API", func() error {
		r := api("POST", "/api-connections", map[string]any{"name": "Stock", "baseUrl": apisURL, "authHeader": "Authorization", "secret": "Bearer " + apiKey})
		if err := expect(r, 201, "POST /api/api-connections"); err != nil {
			return err
		}
		if strings.Contains(string(r.Body), apiKey) {
			return fmt.Errorf("la API devuelve el secreto de la conexión")
		}
		var c struct{ ID string }
		r.json(&c)
		// El servidor busca el documento OpenAPI desde la URL de la conexión.
		var found struct{ URL, Document string }
		d := api("POST", "/api-connections/"+c.ID+"/openapi", map[string]any{})
		if err := expect(d, 200, "buscar el documento OpenAPI"); err != nil {
			return err
		}
		d.json(&found)
		if found.URL != strings.TrimRight(apisURL, "/")+"/openapi.json" || !strings.Contains(found.Document, `"/stock"`) {
			return fmt.Errorf("documento OpenAPI inesperado en %s", found.URL)
		}
		endpoints := []map[string]any{{"method": "GET", "path": "/stock", "description": "Stock", "source": "manual", "response": nil}}
		if err := expect(api("PUT", "/api-connections/"+c.ID+"/endpoints", map[string]any{"endpoints": endpoints}), 200, "guardar endpoints"); err != nil {
			return err
		}
		if strings.Contains(string(api("GET", "/api-connections", nil).Body), apiKey) {
			return fmt.Errorf("la lista de conexiones devuelve el secreto")
		}
		definition := map[string]any{
			"schemaVersion": 1,
			"start":         "inicio",
			"nodes": map[string]any{
				"inicio": map[string]any{"message": stockHola, "options": []any{map[string]any{"label": "Stock", "next": "consulta"}}, "position": map[string]int{"x": 0, "y": 0}},
				"consulta": map[string]any{
					"kind": "api", "connectionId": c.ID, "method": "GET", "path": "/stock", "saveAs": "stock",
					"listPath": "items", "itemTemplate": "{{name}}: {{stock}}", "maxItems": 5,
					"sampleResponse": `{"items":[{"name":"Ejemplo","stock":1}]}`,
					"onSuccess":      "lista", "onEmpty": "vacio", "onError": "falla", "position": map[string]int{"x": 0, "y": 160},
				},
				"lista": map[string]any{"message": "Tenemos {{stock.count}} productos:\n\n{{stock.list}}", "options": []any{}, "position": map[string]int{"x": 0, "y": 320}},
				"vacio": map[string]any{"message": "No hay stock.", "options": []any{}, "position": map[string]int{"x": 240, "y": 320}},
				"falla": map[string]any{"message": "No pude consultar el stock.", "options": []any{}, "position": map[string]int{"x": 480, "y": 320}},
			},
		}
		r = api("POST", "/flows", map[string]any{"name": "Stock"})
		if err := expect(r, 201, "POST /api/flows"); err != nil {
			return err
		}
		var f flow
		r.json(&f)
		if err := expect(api("PUT", "/flows/"+f.ID, map[string]any{"name": "Stock", "definition": definition}), 200, "guardar el flujo con paso de API"); err != nil {
			return err
		}
		// El chat de prueba usa la respuesta de ejemplo y nunca llama a la API.
		sim := api("POST", "/flows/simulate", map[string]any{"definition": definition, "state": nil, "input": nil, "apiMode": "live"})
		if sim.Code != 400 {
			return fmt.Errorf("el chat de prueba aceptó llamar a la API de verdad (%d)", sim.Code)
		}
		if err := expect(api("PUT", "/bots/"+botID, map[string]any{"name": botName, "flowId": f.ID}), 200, "cambiar el flujo del bot"); err != nil {
			return err
		}
		if err := escribir(556, "hola", stockHola); err != nil {
			return err
		}
		if err := escribir(556, "1", "Tenemos 2 productos:\n\nMate de calabaza: 12\n\nBombilla de alpaca: 4"); err != nil {
			return err
		}
		if n := llamadas("/stock"); n != 1 {
			return fmt.Errorf("la API recibió %d llamadas y se esperaba 1", n)
		}
		if r := api("DELETE", "/api-connections/"+c.ID, nil); r.Code != 409 {
			return fmt.Errorf("se pudo borrar una conexión en uso (%d)", r.Code)
		}
		return expect(api("PUT", "/bots/"+botID, map[string]any{"name": botName, "flowId": flowID}), 200, "volver al flujo del bot")
	})
}

func verificar() {
	criterio("Guardar el flujo localmente: después de reiniciar, el flujo, el bot y las conexiones a la API y a la IA siguen ahí", func() error {
		if err := esperar(time.Second, 90*time.Second, func() error {
			return expect(api("POST", "/login", map[string]any{"email": email, "password": password}), 200, "POST /api/login")
		}); err != nil {
			return err
		}
		// Los servicios pueden tardar unos segundos más que users en volver.
		return esperar(time.Second, 60*time.Second, func() error {
			var fl struct{ Flows []flow }
			api("GET", "/flows", nil).json(&fl)
			ok := false
			for _, f := range fl.Flows {
				if f.Name != flowName {
					continue
				}
				start, _ := f.Definition["nodes"].(map[string]any)["start"].(map[string]any)
				ok = ok || start["message"] == saludo
			}
			if !ok {
				return fmt.Errorf("no está el flujo %q con su mensaje guardado", flowName)
			}
			var bl struct{ Bots []bot }
			api("GET", "/bots", nil).json(&bl)
			if len(bl.Bots) != 1 || bl.Bots[0].Connection.Status != "connected" {
				return fmt.Errorf("el bot no quedó conectado: %+v", bl.Bots)
			}
			var cl struct {
				Connections []struct {
					Name      string
					SecretSet bool
				}
			}
			api("GET", "/api-connections", nil).json(&cl)
			if len(cl.Connections) != 1 || cl.Connections[0].Name != "Stock" || !cl.Connections[0].SecretSet {
				return fmt.Errorf("la conexión a la API no quedó guardada: %+v", cl.Connections)
			}
			var ia struct {
				Connections []struct {
					ID        string
					Provider  string
					SecretSet bool
				}
				Tasks map[string]string
			}
			api("GET", "/ai-connections", nil).json(&ia)
			if len(ia.Connections) != 7 {
				return fmt.Errorf("las conexiones a la IA no quedaron guardadas: %+v", ia.Connections)
			}
			if ia.Tasks["assistant"] != ia.Connections[0].ID {
				return fmt.Errorf("la IA del asistente no quedó guardada: %+v", ia.Tasks)
			}
			for _, c := range ia.Connections {
				if !c.SecretSet {
					return fmt.Errorf("la conexión a %s perdió la clave", c.Provider)
				}
			}
			return nil
		})
	})
	criterio("El bot sigue respondiendo en Telegram después de reiniciar", func() error {
		antes := len(enviados())
		if err := escribir(777, "hola", saludo); err != nil {
			return err
		}
		time.Sleep(3 * time.Second)
		if n := len(enviados()) - antes; n != 1 {
			return fmt.Errorf("se esperaba 1 respuesta nueva y hubo %d", n)
		}
		return nil
	})
}

// conectarWhatsApp conecta un bot a un número simulado: Meta verifica el webhook durante la prueba de
// conexión, y después manda los mensajes firmados, con botones y sin teléfono.
func conectarWhatsApp() {
	criterio("Conectar un bot a WhatsApp: verificación del webhook, firma, botones y contacto sin teléfono", func() error {
		if err := esperar(time.Second, 60*time.Second, func() error {
			if err := expect(api("POST", "/login", map[string]any{"email": email, "password": password}), 200, "POST /api/login"); err != nil {
				return err
			}
			if err := expect(api("GET", "/bots", nil), 200, "GET /api/bots"); err != nil {
				return err
			}
			// bots se acaba de recrear: conversations también tiene que alcanzarlo (404, y no 503).
			return expect(do("GET", gateway+"/webhooks/no-existe", nil), 404, "GET /webhooks de un bot que no existe")
		}); err != nil {
			return err
		}
		r := api("POST", "/flows", map[string]any{"name": "WhatsApp"})
		if err := expect(r, 201, "crear flujo"); err != nil {
			return err
		}
		var f flow
		r.json(&f)
		def := map[string]any{"start": "hola", "nodes": map[string]any{
			"hola":     map[string]any{"message": "Hola, ¿qué necesitás?", "position": map[string]int{"x": 0, "y": 0}, "options": []map[string]any{{"label": "Horarios", "next": "horarios"}}},
			"horarios": map[string]any{"message": "De 9 a 18.", "position": map[string]int{"x": 300, "y": 0}, "options": []any{}},
		}}
		if err := expect(api("PUT", "/flows/"+f.ID, map[string]any{"name": f.Name, "definition": def}), 200, "guardar flujo"); err != nil {
			return err
		}
		r = api("POST", "/bots", map[string]any{"name": "WhatsApp", "service": "whatsapp", "flowId": f.ID})
		if err := expect(r, 201, "crear bot"); err != nil {
			return err
		}
		var b bot
		r.json(&b)
		conectar := func(secreto string) resp {
			api("PUT", "/bots/"+b.ID+"/connection", map[string]any{
				"values":  map[string]string{"phoneNumberId": "111", "wabaId": "222"},
				"secrets": map[string]string{"accessToken": "EAA-test", "appSecret": secreto},
			})
			return api("POST", "/bots/"+b.ID+"/connection/test", nil)
		}
		if r := conectar("secreto-equivocado"); r.Code != 400 || !strings.Contains(string(r.Body), "app secret") {
			return fmt.Errorf("con otro secreto debería fallar y explicarlo: %d %s", r.Code, r.Body)
		}
		r = conectar("test-app-secret")
		if err := expect(r, 200, "probar conexión"); err != nil {
			return err
		}
		if strings.Contains(string(r.Body), "EAA-test") || strings.Contains(string(r.Body), "test-app-secret") {
			return fmt.Errorf("la respuesta trae un secreto")
		}
		r.json(&b)
		if b.Connection.Mode == nil || *b.Connection.Mode != "webhook" || b.Connection.Address == nil {
			return fmt.Errorf("conexión inesperada: %s", r.Body)
		}
		mensaje := func(id, tipo, texto, secreto string, espera int) error {
			r := do("POST", whatsapp+"/test/messages", map[string]string{"id": id, "type": tipo, "text": texto, "secret": secreto})
			var out struct{ Status int }
			r.json(&out)
			if out.Status != espera {
				return fmt.Errorf("el webhook %s respondió %d y se esperaba %d", id, out.Status, espera)
			}
			return nil
		}
		if err := mensaje("w0", "text", "hola", "firma-falsa", 401); err != nil {
			return err
		}
		if err := mensaje("w1", "text", "hola", "", 200); err != nil {
			return err
		}
		// Meta repite un webhook si duda de la entrega: no se responde dos veces.
		if err := mensaje("w1", "text", "hola", "", 200); err != nil {
			return err
		}
		if err := mensaje("w2", "button", "Horarios", "", 200); err != nil {
			return err
		}
		var out struct{ Sent []map[string]any }
		do("GET", whatsapp+"/test/sent", nil).json(&out)
		if len(out.Sent) != 2 || out.Sent[0]["type"] != "interactive" || out.Sent[0]["recipient"] != "AR.123abc" {
			return fmt.Errorf("respuestas inesperadas: %v", out.Sent)
		}
		if t, _ := out.Sent[1]["text"].(map[string]any); t["body"] != "De 9 a 18." {
			return fmt.Errorf("el botón no siguió el flujo: %v", out.Sent[1])
		}
		if !strings.Contains(string(api("GET", "/conversations", nil).Body), "@ana.p") {
			return fmt.Errorf("la conversación no aparece con el nombre de usuario del contacto")
		}
		return nil
	})
}

// fases son los recorridos que se eligen con -fase. Otra versión de Botear agrega los suyos desde un
// archivo más de este paquete, con init.
var fases = map[string]func(){"crear": crear, "verificar": verificar, "whatsapp": conectarWhatsApp}

func main() {
	fase := flag.String("fase", "crear", "qué recorrer")
	flag.Parse()
	jar, _ := cookiejar.New(nil)
	client = &http.Client{Jar: jar, Timeout: 20 * time.Second}
	recorrer, ok := fases[*fase]
	if !ok {
		fmt.Println("fase desconocida:", *fase)
		os.Exit(2)
	}
	recorrer()
	if fallas > 0 {
		os.Exit(1)
	}
}
