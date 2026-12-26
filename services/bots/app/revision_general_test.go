package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Casos de la revisión adversaria de todo el proyecto.

func TestCambiarLasCredencialesMientrasSePruebanLasAnteriores(t *testing.T) {
	h := newHarness(t)
	b := h.createBot()
	empezo, seguir := make(chan struct{}, 1), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/manifest" {
			svc.JSON(w, 200, Manifest{ContractVersion: 1, ID: "telegram", Name: "T", Version: "0", Config: []Field{{Key: "botToken", Label: "t", Secret: true, Required: true}}})
			return
		}
		empezo <- struct{}{}
		<-seguir
		svc.JSON(w, 200, map[string]string{"address": "@viejo", "mode": "polling"})
	}))
	defer srv.Close()
	h.app.Connectors, _ = ParseConnectors("telegram="+srv.URL, "conn-token")
	save := func(token string) {
		if code, out := h.do("PUT", "/v1/bots/"+b.ID+"/connection", owner, map[string]any{"values": map[string]string{}, "secrets": map[string]string{"botToken": token}}, nil); code != 200 {
			t.Fatalf("guardar: %d %s", code, out)
		}
	}
	save("bueno")
	fin := make(chan struct{})
	go func() { h.do("POST", "/v1/bots/"+b.ID+"/connection/test", owner, nil, nil); close(fin) }()
	<-empezo
	save("sin-probar")
	close(seguir)
	<-fin
	if _, out := h.do("GET", "/v1/bots/"+b.ID, owner, nil, nil); strings.Contains(out, `"connected"`) {
		t.Errorf("figura conectado con credenciales sin probar: %s", out)
	}
}

func TestNombreConCaracterNulo(t *testing.T) {
	h := newHarness(t)
	if code, out := h.do("POST", "/v1/bots", owner, map[string]any{"name": "a\x00b", "service": "telegram", "flowId": "f1"}, nil); code >= 500 {
		t.Errorf("%d %s", code, out)
	}
}

func TestDosBotsConElMismoToken(t *testing.T) {
	h := newHarness(t)
	var codes []int
	for range 2 {
		b := h.createBot()
		h.do("PUT", "/v1/bots/"+b.ID+"/connection", owner, map[string]any{"values": map[string]string{}, "secrets": map[string]string{"botToken": "good"}}, nil)
		code, _ := h.do("POST", "/v1/bots/"+b.ID+"/connection/test", owner, nil, nil)
		codes = append(codes, code)
	}
	if codes[1] == 200 {
		t.Errorf("los dos quedan conectados a la misma cuenta y uno le saca los mensajes al otro: %v", codes)
	}
}

// La prueba del segundo bot cambió el webhook de la cuenta: el primero lo recupera.
func TestElBotQueYaEstabaRecuperaSuWebhook(t *testing.T) {
	h := newHarness(t)
	h.app.PublicURL = "https://botear.example"
	var ids []string
	for range 2 {
		b := h.createBot()
		ids = append(ids, b.ID)
		h.do("PUT", "/v1/bots/"+b.ID+"/connection", owner, map[string]any{"values": map[string]string{}, "secrets": map[string]string{"botToken": "good"}}, nil)
		h.do("POST", "/v1/bots/"+b.ID+"/connection/test", owner, nil, nil)
	}
	last := h.conn.connects[len(h.conn.connects)-1]["webhookUrl"]
	if want := "https://botear.example/webhooks/" + ids[0]; last != want {
		t.Errorf("el webhook quedó en %v, no en %s", last, want)
	}
	if _, out := h.do("GET", "/v1/bots/"+ids[0], owner, nil, nil); !strings.Contains(out, `"connected"`) {
		t.Errorf("el primero dejó de estar conectado: %s", out)
	}
	// Volver a probar el mismo bot no choca con él mismo.
	if code, out := h.do("POST", "/v1/bots/"+ids[0]+"/connection/test", owner, nil, nil); code != 200 {
		t.Errorf("probar de nuevo: %d %s", code, out)
	}
}

func TestUnFlujoConProblemasNoVaAUnBot(t *testing.T) {
	h := newHarness(t)
	b := h.createBot()
	issues := map[string]int{"f2": 1}
	h.app.FlowIssues = func(_ context.Context, _, flow string) (int, error) { return issues[flow], nil }
	if code, _ := h.do("POST", "/v1/bots", owner, map[string]any{"name": "a", "service": "telegram", "flowId": "f2"}, nil); code != 400 {
		t.Errorf("crear: %d", code)
	}
	if code, _ := h.do("PUT", "/v1/bots/"+b.ID, owner, map[string]any{"name": "a", "flowId": "f2"}, nil); code != 400 {
		t.Errorf("cambiar: %d", code)
	}
	// Uno que ya lo usaba se puede renombrar igual.
	issues["f1"] = 1
	if code, _ := h.do("PUT", "/v1/bots/"+b.ID, owner, map[string]any{"name": "otro", "flowId": "f1"}, nil); code != 200 {
		t.Errorf("renombrar: %d", code)
	}
}
