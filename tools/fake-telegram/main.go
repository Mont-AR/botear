// fake-telegram imita la parte de la API de Telegram Bot que usa connector-telegram.
// Sirve para probar Botear de punta a punta sin un bot real. Nunca se usa en producción.
//
// Acepta un solo token (FAKE_TELEGRAM_TOKEN). Para simular a un contacto:
//
//	POST /test/messages {"chatId": 100, "name": "Ana", "username": "ana", "text": "hola"}
//	GET  /test/sent     → mensajes que mandó el bot
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type state struct {
	mu        sync.Mutex
	token     string
	updates   []map[string]any
	nextID    int64
	nextMsgID int64
	sent      []map[string]any
	webhook   string
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter, result any) {
	reply(w, 200, map[string]any{"ok": true, "result": result})
}

func (s *state) bot(w http.ResponseWriter, r *http.Request) {
	// /bot<token>/<método>
	rest := strings.TrimPrefix(r.URL.Path, "/bot")
	token, method, found := strings.Cut(rest, "/")
	if !found || token != s.token {
		reply(w, 401, map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
		return
	}
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch method {
	case "getMe":
		ok(w, map[string]any{"id": 4242, "is_bot": true, "first_name": "Botear Test", "username": "botear_test_bot"})
	case "setWebhook":
		s.webhook, _ = in["url"].(string)
		ok(w, true)
	case "deleteWebhook":
		s.webhook = ""
		ok(w, true)
	case "getUpdates":
		if s.webhook != "" {
			reply(w, 409, map[string]any{"ok": false, "error_code": 409, "description": "Conflict: can't use getUpdates method while webhook is active"})
			return
		}
		offset, _ := in["offset"].(float64)
		out := []map[string]any{}
		kept := s.updates[:0]
		for _, u := range s.updates {
			// Como Telegram: pedir desde un offset confirma los anteriores.
			if float64(u["update_id"].(int64)) >= offset {
				out = append(out, u)
				kept = append(kept, u)
			}
		}
		s.updates = kept
		ok(w, out)
	case "sendMessage":
		s.nextMsgID++
		chatID := in["chat_id"]
		s.sent = append(s.sent, in)
		ok(w, map[string]any{"message_id": s.nextMsgID, "date": time.Now().Unix(), "chat": map[string]any{"id": chatID}, "text": in["text"]})
	default:
		reply(w, 404, map[string]any{"ok": false, "error_code": 404, "description": "Not Found: method not found"})
	}
}

func (s *state) addMessage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChatID   int64  `json:"chatId"`
		Name     string `json:"name"`
		Username string `json:"username"`
		Text     string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ChatID == 0 {
		reply(w, 400, map[string]string{"error": "chatId and text are required"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	s.nextMsgID++
	chat := map[string]any{"id": in.ChatID, "type": "private", "first_name": in.Name, "username": in.Username}
	u := map[string]any{"update_id": s.nextID, "message": map[string]any{
		"message_id": s.nextMsgID, "date": time.Now().Unix(), "chat": chat, "from": chat, "text": in.Text,
	}}
	s.updates = append(s.updates, u)
	reply(w, 201, u)
}

func (s *state) listSent(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply(w, 200, map[string]any{"sent": s.sent, "webhook": s.webhook})
}

// Handler arma el servidor falso para un token.
func Handler(token string) http.Handler {
	s := &state{token: token, nextID: 1000}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /test/messages", s.addMessage)
	mux.HandleFunc("GET /test/sent", s.listSent)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/bot") {
			s.bot(w, r)
			return
		}
		http.NotFound(w, r)
	})
	return mux
}

func main() {
	token := envOr("FAKE_TELEGRAM_TOKEN", "123456:TEST-TOKEN")
	addr := ":" + envOr("PORT", "8090")
	log.Printf("fake-telegram escuchando en %s", addr)
	srv := &http.Server{Addr: addr, Handler: Handler(token), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func envOr(k, v string) string {
	if x := os.Getenv(k); x != "" {
		return x
	}
	return v
}
