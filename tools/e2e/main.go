// e2e recorre los criterios de una instalación local de Botear contra el gateway y un Telegram simulado.
//
//	e2e -fase crear      instala, crea la cuenta, el flujo, el bot y lo conecta a Telegram
//	e2e -fase verificar  después de reiniciar los servicios: el flujo y el bot siguen guardados y el bot responde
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
)

var (
	gateway  = env("GATEWAY_URL", "http://gateway:8080")
	telegram = env("TELEGRAM_URL", "http://fake-telegram:8090")
	token    = env("TELEGRAM_TOKEN", "123456:TEST-TOKEN")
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
}

func verificar() {
	criterio("Guardar el flujo localmente: después de reiniciar, el flujo y el bot siguen ahí", func() error {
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
				start := f.Definition["nodes"].(map[string]any)["start"].(map[string]any)
				ok = ok || (f.Name == flowName && start["message"] == saludo)
			}
			if !ok {
				return fmt.Errorf("no está el flujo %q con su mensaje guardado", flowName)
			}
			var bl struct{ Bots []bot }
			api("GET", "/bots", nil).json(&bl)
			if len(bl.Bots) != 1 || bl.Bots[0].Connection.Status != "connected" {
				return fmt.Errorf("el bot no quedó conectado: %+v", bl.Bots)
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

func main() {
	fase := flag.String("fase", "crear", "crear o verificar")
	flag.Parse()
	jar, _ := cookiejar.New(nil)
	client = &http.Client{Jar: jar, Timeout: 20 * time.Second}
	switch *fase {
	case "crear":
		crear()
	case "verificar":
		verificar()
	default:
		fmt.Println("fase desconocida:", *fase)
		os.Exit(2)
	}
	if fallas > 0 {
		os.Exit(1)
	}
}
