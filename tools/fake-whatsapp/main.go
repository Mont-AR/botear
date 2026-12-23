// fake-whatsapp imita la parte de la Graph API de Meta que usa connector-whatsapp, para probar
// Botear de punta a punta. Nunca se usa en producción.
//
// Tiene un número (111) de una cuenta (222). Como Meta, verifica el webhook antes de aceptarlo.
//
//	POST /test/messages {"id": "w1", "type": "text" | "button", "text": "hola", "secret": ""}
//	     manda el webhook firmado (con otro secreto, si se pasa) y devuelve el estado que contestó Botear
//	GET  /test/sent     → mensajes que mandó el bot
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	accessToken = "EAA-test"
	appSecret   = "test-app-secret"
)

type state struct {
	mu   sync.Mutex
	base string
	hook string
	sent []map[string]any
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status, code int, message string) {
	reply(w, status, map[string]any{"error": map[string]any{"code": code, "message": message}})
}

func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer "+accessToken:
			fail(w, 401, 190, "Invalid OAuth access token.")
		case r.URL.Query().Get("appsecret_proof") != sign(appSecret, []byte(accessToken)):
			fail(w, 400, 100, "Invalid appsecret_proof provided in the API argument")
		default:
			next(w, r)
		}
	}
}

func fixed(v any) http.HandlerFunc {
	return authorized(func(w http.ResponseWriter, _ *http.Request) { reply(w, 200, v) })
}

// target cambia el origen de la URL pública por el de la prueba.
func (s *state) target(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return "", fmt.Errorf("la URL tiene que ser https: %q", raw)
	}
	return s.base + u.Path, nil
}

func (s *state) setWebhook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Config struct {
			URL   string `json:"override_callback_uri"`
			Token string `json:"verify_token"`
		} `json:"webhook_configuration"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	hook, err := s.target(in.Config.URL)
	if err != nil {
		fail(w, 400, 100, err.Error())
		return
	}
	res, err := http.Get(hook + "?" + url.Values{"hub.mode": {"subscribe"}, "hub.verify_token": {in.Config.Token}, "hub.challenge": {"1158201444"}}.Encode())
	if err != nil {
		fail(w, 400, 2200, "Callback verification failed")
		return
	}
	defer res.Body.Close()
	if body, _ := io.ReadAll(res.Body); res.StatusCode != 200 || string(body) != "1158201444" {
		fail(w, 400, 2200, fmt.Sprintf("Callback verification failed (%d)", res.StatusCode))
		return
	}
	s.mu.Lock()
	s.hook = hook
	s.mu.Unlock()
	reply(w, 200, map[string]bool{"success": true})
}

func (s *state) send(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	s.mu.Lock()
	s.sent = append(s.sent, in)
	n := len(s.sent)
	s.mu.Unlock()
	reply(w, 200, map[string]any{"messages": []map[string]string{{"id": fmt.Sprintf("wamid.%d", n)}}})
}

// receive simula a una persona con nombre de usuario, sin teléfono a la vista.
func (s *state) receive(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Type, Text, Secret string }
	_ = json.NewDecoder(r.Body).Decode(&in)
	message := map[string]any{"id": in.ID, "from_user_id": "AR.123abc", "timestamp": fmt.Sprint(time.Now().Unix()), "type": "text", "text": map[string]string{"body": in.Text}}
	if in.Type == "button" {
		delete(message, "text")
		message["type"] = "interactive"
		message["interactive"] = map[string]any{"type": "button_reply", "button_reply": map[string]string{"id": "1", "title": in.Text}}
	}
	body, _ := json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": []any{map[string]any{"id": "222", "changes": []any{map[string]any{
		"field": "messages", "value": map[string]any{
			"messaging_product": "whatsapp", "metadata": map[string]string{"phone_number_id": "111"},
			"contacts": []any{map[string]any{"user_id": "AR.123abc", "profile": map[string]string{"name": "Ana", "username": "ana.p"}}},
			"messages": []any{message},
		}}}}}})
	if in.Secret == "" {
		in.Secret = appSecret
	}
	s.mu.Lock()
	hook := s.hook
	s.mu.Unlock()
	req, err := http.NewRequest(http.MethodPost, hook, bytes.NewReader(body))
	if err != nil || hook == "" {
		reply(w, 409, map[string]any{"status": 0, "error": "todavía no hay un webhook"})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", "sha256="+sign(in.Secret, body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		reply(w, 502, map[string]any{"status": 0, "error": err.Error()})
		return
	}
	defer res.Body.Close()
	reply(w, 200, map[string]int{"status": res.StatusCode})
}

// Handler arma el servidor falso. Los webhooks van a base.
func Handler(base string) http.Handler {
	s := &state{base: strings.TrimRight(base, "/"), sent: []map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /111", fixed(map[string]string{"id": "111", "display_phone_number": "+1 555-078-3881", "verified_name": "Botear Test"}))
	mux.HandleFunc("GET /222/phone_numbers", fixed(map[string]any{"data": []map[string]string{{"id": "111"}}}))
	mux.HandleFunc("GET /app", fixed(map[string]string{"id": "777"}))
	mux.HandleFunc("GET /222/subscribed_apps", fixed(map[string]any{"data": []any{}}))
	mux.HandleFunc("POST /222/subscribed_apps", fixed(map[string]bool{"success": true}))
	mux.HandleFunc("POST /111", authorized(s.setWebhook))
	mux.HandleFunc("POST /111/messages", authorized(s.send))
	mux.HandleFunc("POST /test/messages", s.receive)
	mux.HandleFunc("GET /test/sent", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		reply(w, 200, map[string]any{"sent": s.sent})
	})
	return mux
}

func main() {
	base, port := os.Getenv("WEBHOOK_BASE"), os.Getenv("PORT")
	if port == "" {
		port = "8092"
	}
	log.Printf("fake-whatsapp escuchando en :%s", port)
	srv := &http.Server{Addr: ":" + port, Handler: Handler(base), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
