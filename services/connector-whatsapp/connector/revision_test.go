package connector

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/services/connector-whatsapp/whatsapp"
)

// Si la primera parte llegó y falla la segunda, la respuesta no puede ser igual a la de un envío
// que falló entero: quien la lee no sabe que el contacto ya recibió algo.
func TestEnvioPartido(t *testing.T) {
	enviar := func(fallaDesde int) (int, map[string]any, int) {
		n := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n++
			if n >= fallaDesde {
				w.WriteHeader(500)
				_, _ = w.Write([]byte(`{"error":{"code":131000,"message":"falla"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"messages":[{"id":"wamid.1"}]}`))
		}))
		defer srv.Close()
		code, out := send(t, New(whatsapp.NewClient(srv.URL), ""), "AR.1", strings.Repeat("a", 4090), "Una opción que no entra en una lista", "Otra")
		return code, out, n
	}
	c1, o1, _ := enviar(1)
	c2, o2, n := enviar(2)
	if n < 2 {
		t.Fatalf("el mensaje no se partió: %d envíos", n)
	}
	if c1 == c2 && reflect.DeepEqual(o1, o2) {
		t.Fatalf("envío a medias y envío fallido responden lo mismo: %d %v", c2, o2)
	}
}

// Sin token guardado nadie verifica la URL.
func TestTokenDeVerificacionVacio(t *testing.T) {
	_, h := newFake(t)
	code, _ := call(t, h, "POST", "/v1/inbound", map[string]any{"config": map[string]string{}, "request": map[string]any{
		"method": "GET", "body": "", "query": map[string]string{"hub.mode": "subscribe", "hub.verify_token": "", "hub.challenge": "1"}}}, nil)
	if code != 401 {
		t.Fatalf("token vacío: %d", code)
	}
}

// Un webhook de 3 MB, lo máximo que manda Meta, entra en el pedido al conector.
func TestInboundDeTresMegas(t *testing.T) {
	_, h := newFake(t)
	body := `{"object":"whatsapp_business_account","entry":[],"relleno":"` + strings.Repeat("a", 3<<20-100) + `"}`
	if code, out := inbound(t, h, body, "sha256="+sign(secret, body)); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
}
