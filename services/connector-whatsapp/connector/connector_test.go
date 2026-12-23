package connector

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/services/connector-whatsapp/whatsapp"
)

const (
	token  = "EAAtoken"
	secret = "app-secret"
	hook   = "https://botear.example/webhooks/b1"
)

func sign(key, body string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

// fakeMeta simula la Graph API y guarda los pedidos.
type fakeMeta struct {
	calls      []string
	bodies     map[string]map[string]any
	sent       []map[string]any
	subscribed string
	fail       map[string]string
}

func newFake(t *testing.T) (*fakeMeta, http.Handler) {
	f := &fakeMeta{bodies: map[string]map[string]any{}, fail: map[string]string{}, subscribed: `{"data":[]}`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		f.calls = append(f.calls, key)
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(401)
			_, _ = io.WriteString(w, `{"error":{"message":"Malformed access token `+strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")+`","code":190}}`)
			return
		}
		if r.URL.Query().Get("appsecret_proof") != sign(secret, token) {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":{"message":"Invalid appsecret_proof provided in the API argument","code":100}}`)
			return
		}
		if body, ok := f.fail[key]; ok {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, body)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.bodies[key] = body
		switch key {
		case "GET /111":
			_, _ = io.WriteString(w, `{"id":"111","display_phone_number":"+54 9 11 5555-0000","verified_name":"Botear"}`)
		case "GET /222/phone_numbers":
			if r.URL.Query().Get("after") == "" {
				_, _ = io.WriteString(w, `{"data":[{"id":"999"}],"paging":{"cursors":{"after":"p2"},"next":"https://x"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"111"}]}`)
		case "GET /333/phone_numbers":
			_, _ = io.WriteString(w, `{"data":[{"id":"999"}]}`)
		case "GET /app":
			_, _ = io.WriteString(w, `{"id":"777"}`)
		case "GET /222/subscribed_apps":
			_, _ = io.WriteString(w, f.subscribed)
		case "POST /222/subscribed_apps", "POST /111":
			_, _ = io.WriteString(w, `{"success":true}`)
		case "POST /111/messages":
			f.sent = append(f.sent, body)
			_, _ = fmt.Fprintf(w, `{"messages":[{"id":"wamid.%d"}]}`, len(f.sent))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return f, New(whatsapp.NewClient(srv.URL), "")
}

func cfg(changes ...string) map[string]string {
	c := map[string]string{"phoneNumberId": "111", "wabaId": "222", "accessToken": token, "appSecret": secret, "verifyToken": "verif"}
	for i := 0; i < len(changes); i += 2 {
		c[changes[i]] = changes[i+1]
	}
	return c
}

func call(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func failure(out map[string]any) (string, string, bool) {
	e, _ := out["error"].(map[string]any)
	code, _ := e["code"].(string)
	message, _ := e["message"].(string)
	retry, _ := e["retryable"].(bool)
	return code, message, retry
}

func TestManifestAndToken(t *testing.T) {
	h := New(whatsapp.NewClient(""), "conn")
	if code, _ := call(t, h, "GET", "/v1/manifest", nil, nil); code != 401 {
		t.Fatalf("sin token: %d", code)
	}
	if code, _ := call(t, h, "GET", "/healthz", nil, nil); code != 200 {
		t.Fatalf("healthz: %d", code)
	}
	code, out := call(t, h, "GET", "/v1/manifest", nil, map[string]string{"Authorization": "Bearer conn"})
	if code != 200 || out["id"] != "whatsapp" || out["contractVersion"] != float64(1) {
		t.Fatalf("%d %v", code, out)
	}
}

func TestConnect(t *testing.T) {
	f, h := newFake(t)
	code, out := call(t, h, "POST", "/v1/connect", map[string]any{"config": cfg(), "webhookUrl": hook}, nil)
	if code != 200 || out["address"] != "+54 9 11 5555-0000" || out["mode"] != "webhook" {
		t.Fatalf("%d %v", code, out)
	}
	override := f.bodies["POST /111"]["webhook_configuration"].(map[string]any)
	if override["override_callback_uri"] != hook || override["verify_token"] != "verif" {
		t.Fatalf("override: %v", override)
	}
	if !strings.Contains(strings.Join(f.calls, ","), "POST /222/subscribed_apps") {
		t.Fatalf("no suscribió la app: %v", f.calls)
	}
}

// Suscribir de nuevo borraría la URL alternativa de la cuenta.
func TestConnectDoesNotResubscribe(t *testing.T) {
	f, h := newFake(t)
	f.subscribed = `{"data":[{"whatsapp_business_api_data":{"id":"777"},"override_callback_uri":"https://otro.example"}]}`
	if code, out := call(t, h, "POST", "/v1/connect", map[string]any{"config": cfg(), "webhookUrl": hook}, nil); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if strings.Contains(strings.Join(f.calls, ","), "POST /222/subscribed_apps") {
		t.Fatalf("volvió a suscribir: %v", f.calls)
	}
}

func TestConnectErrors(t *testing.T) {
	cases := []struct {
		name, url, want string
		config          map[string]string
		status          int
	}{
		{"id con ruta", hook, "only digits", cfg("phoneNumberId", "111/../222"), 400},
		{"sin secreto", hook, "required", cfg("appSecret", ""), 400},
		{"http", "http://x.example", "https", cfg(), 400},
		{"otra cuenta", hook, "doesn't belong", cfg("wabaId", "333"), 400},
		{"sin url pública", "", "BOTEAR_PUBLIC_URL", cfg(), 400},
		{"token malo", hook, "rejected the access token", cfg("accessToken", "EAAmalo"), 502},
		{"secreto de otra app", hook, "app secret", cfg("appSecret", "otro"), 502},
	}
	for _, c := range cases {
		f, h := newFake(t)
		code, out := call(t, h, "POST", "/v1/connect", map[string]any{"config": c.config, "webhookUrl": c.url}, nil)
		if _, message, _ := failure(out); code != c.status || !strings.Contains(message, c.want) || strings.Contains(message, "EAAmalo") {
			t.Errorf("%s: %d %v", c.name, code, out)
		}
		for _, made := range f.calls {
			if strings.HasPrefix(made, "POST") {
				t.Errorf("%s: cambió algo en Meta: %v", c.name, f.calls)
			}
		}
	}
}

func inbound(t *testing.T, h http.Handler, body, signature string) (int, map[string]any) {
	return call(t, h, "POST", "/v1/inbound", map[string]any{"config": cfg(), "request": map[string]any{
		"method": "POST", "headers": map[string]string{"X-Hub-Signature-256": signature}, "body": base64.StdEncoding.EncodeToString([]byte(body)),
	}}, nil)
}

func notification(phoneID, contacts, messages string) string {
	return `{"object":"whatsapp_business_account","entry":[{"id":"222","changes":[{"field":"messages","value":{"messaging_product":"whatsapp","metadata":{"phone_number_id":"` +
		phoneID + `"},"contacts":[` + contacts + `],"messages":[` + messages + `]}}]}]}`
}

const ana = `{"wa_id":"5491155550001","user_id":"AR.123abc","profile":{"name":"Ana"}}`

func events(t *testing.T, body string) []map[string]any {
	t.Helper()
	_, h := newFake(t)
	code, out := inbound(t, h, body, "sha256="+sign(secret, body))
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	list := []map[string]any{}
	for _, e := range out["events"].([]any) {
		list = append(list, e.(map[string]any))
	}
	return list
}

func TestInboundMessages(t *testing.T) {
	from := `"from":"5491155550001","from_user_id":"AR.123abc","timestamp":"1765506600"`
	got := events(t, notification("111", ana, strings.Join([]string{
		`{"id":"w1",` + from + `,"type":"text","text":{"body":"Horarios"}}`,
		`{"id":"w2",` + from + `,"type":"interactive","interactive":{"type":"button_reply","button_reply":{"id":"1","title":"Precios"}}}`,
		`{"id":"w3",` + from + `,"type":"interactive","interactive":{"type":"list_reply","list_reply":{"id":"2","title":"Envíos"}}}`,
		`{"id":"w4",` + from + `,"type":"image","image":{"id":"x"}}`,
		`{"id":"w5",` + from + `,"type":"reaction","reaction":{"emoji":"👍"}}`,
		`{"id":"w6",` + from + `,"type":"system","system":{"type":"user_changed_number"}}`,
		`{"id":"w7",` + from + `,"group_id":"g1","type":"text","text":{"body":"en un grupo"}}`,
	}, ",")))
	want := [][3]string{{"w1", "message", "Horarios"}, {"w2", "message", "Precios"}, {"w3", "message", "Envíos"}, {"w4", "unsupported", ""}}
	if len(got) != len(want) {
		t.Fatalf("eventos: %v", got)
	}
	for i, w := range want {
		text, _ := got[i]["text"].(string)
		if got[i]["externalId"] != w[0] || got[i]["type"] != w[1] || text != w[2] {
			t.Errorf("evento %d: %v", i, got[i])
		}
	}
	contact := got[0]["contact"].(map[string]any)
	if contact["id"] != "AR.123abc" || contact["name"] != "Ana" || contact["handle"] != "+5491155550001" || got[0]["receivedAt"] != "2025-12-12T02:30:00Z" {
		t.Errorf("contacto: %v", got[0])
	}
}

// La misma persona es el mismo contacto con teléfono o sin él.
func TestInboundWithoutPhone(t *testing.T) {
	got := events(t, notification("111", `{"user_id":"AR.123abc","profile":{"name":"Ana","username":"ana.p"}}`,
		`{"id":"w1","from_user_id":"AR.123abc","timestamp":"1","type":"text","text":{"body":"Hola"}}`))
	contact := got[0]["contact"].(map[string]any)
	if contact["id"] != "AR.123abc" || contact["handle"] != "@ana.p" {
		t.Fatalf("contacto: %v", contact)
	}
	old := events(t, notification("111", `{"wa_id":"549","profile":{"name":"Ana"}}`, `{"id":"w1","from":"549","timestamp":"1","type":"text","text":{"body":"Hola"}}`))
	if contact := old[0]["contact"].(map[string]any); contact["id"] != "549" || contact["name"] != "Ana" {
		t.Fatalf("sin user_id: %v", contact)
	}
}

func TestInboundIgnoresTheRest(t *testing.T) {
	message := `{"id":"w1","from":"549","timestamp":"1","type":"text","text":{"body":"Hola"}}`
	for name, body := range map[string]string{
		"otro número": notification("999", ana, message),
		"estado":      `{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"metadata":{"phone_number_id":"111"},"statuses":[{"id":"w0","status":"read"}]}}]}]}`,
		"otro objeto": `{"object":"page","entry":[]}`,
	} {
		if got := events(t, body); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestInboundRejectsBadSignature(t *testing.T) {
	_, h := newFake(t)
	body := notification("111", ana, "")
	for _, signature := range []string{"", "sha256=", "sha256=zz", sign(secret, body), "sha256=" + sign("otro", body), "sha256=" + sign(secret, body+" ")} {
		code, out := inbound(t, h, body, signature)
		if kind, _, _ := failure(out); code != 401 || kind != "invalid_signature" {
			t.Errorf("firma %q: %d %v", signature, code, out)
		}
	}
}

func TestVerification(t *testing.T) {
	_, h := newFake(t)
	verify := func(mode, value string) (int, map[string]any) {
		return call(t, h, "POST", "/v1/inbound", map[string]any{"config": cfg(), "request": map[string]any{
			"method": "GET", "body": "", "query": map[string]string{"hub.mode": mode, "hub.verify_token": value, "hub.challenge": "1158201444"},
		}}, nil)
	}
	code, out := verify("subscribe", "verif")
	respond, _ := out["respond"].(map[string]any)
	if code != 200 || respond["body"] != "1158201444" || respond["contentType"] != "text/plain" {
		t.Fatalf("%d %v", code, out)
	}
	for _, bad := range [][2]string{{"subscribe", "otro"}, {"subscribe", ""}, {"", "verif"}} {
		if code, _ := verify(bad[0], bad[1]); code != 401 {
			t.Errorf("%v: %d", bad, code)
		}
	}
}

func send(t *testing.T, h http.Handler, to, text string, options ...string) (int, map[string]any) {
	return call(t, h, "POST", "/v1/send", map[string]any{"config": cfg(), "to": to, "message": map[string]any{"text": text, "options": options}}, nil)
}

func TestSendRecipient(t *testing.T) {
	f, h := newFake(t)
	code, out := send(t, h, "AR.123abc", "Hola")
	if code != 200 || out["externalId"] != "wamid.1" || f.sent[0]["recipient"] != "AR.123abc" || f.sent[0]["to"] != nil {
		t.Fatalf("user_id: %d %v %v", code, out, f.sent)
	}
	send(t, h, "5491155550001", "Hola")
	if f.sent[1]["to"] != "5491155550001" || f.sent[1]["recipient"] != nil || f.sent[1]["text"].(map[string]any)["body"] != "Hola" {
		t.Fatalf("teléfono: %v", f.sent[1])
	}
	for _, bad := range []string{"", "@ana", "../x"} {
		if code, _ := send(t, h, bad, "Hola"); code != 400 {
			t.Errorf("%q: %d", bad, code)
		}
	}
}

func TestSendOptions(t *testing.T) {
	many := strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",")
	long := strings.Repeat("x", 25)
	cases := []struct {
		name, text string
		options    []string
		kind       string
		count      int
	}{
		{"tres cortas", "Hola", []string{"Horarios", "Precios", "Contacto"}, "button", 1},
		{"cuatro", "Hola", many[:4], "list", 1},
		{"una de 24", "Hola", []string{long[:24]}, "list", 1},
		{"texto largo", strings.Repeat("á", 1025), []string{"Sí"}, "list", 1},
		{"once", "Hola", many, "text", 1},
		{"etiqueta larga", "Hola", []string{long}, "text", 1},
		{"repetidas", "Hola", []string{"Sí", "Sí"}, "text", 1},
		{"no entran juntas", strings.Repeat("a", 4090), []string{long}, "text", 2},
	}
	for _, c := range cases {
		f, h := newFake(t)
		if code, out := send(t, h, "AR.1", c.text, c.options...); code != 200 || len(f.sent) != c.count {
			t.Errorf("%s: %d %v, %d mensajes", c.name, code, out, len(f.sent))
			continue
		}
		kind, _ := f.sent[0]["type"].(string)
		if in, ok := f.sent[0]["interactive"].(map[string]any); ok {
			kind = in["type"].(string)
		}
		if kind != c.kind {
			t.Errorf("%s: %s, se esperaba %s", c.name, kind, c.kind)
		}
	}
	f, h := newFake(t)
	send(t, h, "AR.1", "Hola", long, "Otra")
	if body := f.sent[0]["text"].(map[string]any)["body"]; body != "Hola\n\n1. "+long+"\n2. Otra" {
		t.Fatalf("numeradas: %q", body)
	}
}

func TestSendErrors(t *testing.T) {
	for _, c := range []struct {
		body, want string
		retry      bool
	}{
		{`{"error":{"code":131047,"message":"(#131047) Re-engagement message"}}`, "24 hours", false},
		{`{"error":{"code":131056,"message":"pair rate limit"}}`, "pair rate limit", true},
		{`{"error":{"code":100,"message":"Invalid ` + token + `"}}`, "Invalid …", false},
	} {
		f, h := newFake(t)
		f.fail["POST /111/messages"] = c.body
		code, out := send(t, h, "AR.1", "Hola")
		if _, message, retry := failure(out); code != 502 || !strings.Contains(message, c.want) || retry != c.retry {
			t.Errorf("%s: %d %v", c.body, code, out)
		}
	}
}
