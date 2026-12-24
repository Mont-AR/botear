package app

import (
	"strings"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

func TestTokensPersonales(t *testing.T) {
	h := newApp(t, "local")
	_, s := do(t, h, "POST", "/v1/setup", owner, nil)
	_, raw := do(t, h, "POST", "/internal/sessions/resolve", `{"token":"`+s["token"].(string)+`"}`, nil)
	id := &svc.Identity{UserID: raw["userId"].(string), OrgID: raw["orgId"].(string), Role: raw["role"].(string)}
	other := &svc.Identity{UserID: "u_otro", OrgID: id.OrgID, Role: "owner"}

	for _, body := range []string{`{"name":""}`, `{"name":"` + strings.Repeat("x", 61) + `"}`, `{"name":"a","expiresInDays":400}`, `{"name":"a","expiresInDays":-1}`} {
		if code, _ := do(t, h, "POST", "/v1/me/tokens", body, id); code != 400 {
			t.Fatalf("%s: %d", body, code)
		}
	}
	code, out := do(t, h, "POST", "/v1/me/tokens", `{"name":" Claude Code ","expiresInDays":30}`, id)
	value, _ := out["value"].(string)
	tok, _ := out["token"].(map[string]any)
	if code != 201 || !strings.HasPrefix(value, TokenPrefix) || len(value) < 40 || tok["name"] != "Claude Code" || tok["expiresAt"] == nil || !strings.HasPrefix(value, tok["prefix"].(string)) {
		t.Fatalf("crear: %d %v", code, out)
	}

	// El token da la identidad de la persona; una sesión o un token inventado no.
	code, got := do(t, h, "POST", "/internal/tokens/resolve", `{"token":"`+value+`"}`, nil)
	if code != 200 || got["userId"] != id.UserID || got["orgId"] != id.OrgID || got["role"] != "owner" {
		t.Fatalf("resolver: %d %v", code, got)
	}
	for _, bad := range []string{s["token"].(string), TokenPrefix + "inventado", ""} {
		if code, _ := do(t, h, "POST", "/internal/tokens/resolve", `{"token":"`+bad+`"}`, nil); code != 401 {
			t.Fatalf("token %q: %d", bad, code)
		}
	}

	// La lista no trae el valor y marca el último uso; cada persona ve solo los suyos.
	_, list := do(t, h, "GET", "/v1/me/tokens", "", id)
	items := list["tokens"].([]any)
	first := items[0].(map[string]any)
	if len(items) != 1 || first["lastUsedAt"] == nil || first["value"] != nil {
		t.Fatalf("lista: %v", list)
	}
	if _, mine := do(t, h, "GET", "/v1/me/tokens", "", other); len(mine["tokens"].([]any)) != 0 {
		t.Fatalf("otra persona ve: %v", mine)
	}
	if code, _ := do(t, h, "DELETE", "/v1/me/tokens/"+tok["id"].(string), "", other); code != 404 {
		t.Fatalf("borrar ajeno: %d", code)
	}

	// Borrado, deja de servir.
	if code, _ := do(t, h, "DELETE", "/v1/me/tokens/"+tok["id"].(string), "", id); code != 204 {
		t.Fatalf("borrar: %d", code)
	}
	if code, _ := do(t, h, "POST", "/internal/tokens/resolve", `{"token":"`+value+`"}`, nil); code != 401 {
		t.Fatalf("después de borrar: %d", code)
	}

	// Hay un límite por persona, también con pedidos a la vez.
	for i := 0; i < MaxTokensPerUser-1; i++ {
		if code, _ := do(t, h, "POST", "/v1/me/tokens", `{"name":"t"}`, id); code != 201 {
			t.Fatalf("token %d: %d", i, code)
		}
	}
	codes := make(chan int, 5)
	for range 5 {
		go func() {
			code, _ := do(t, h, "POST", "/v1/me/tokens", `{"name":"t"}`, id)
			codes <- code
		}()
	}
	created := 0
	for range 5 {
		switch code := <-codes; code {
		case 201:
			created++
		case 409:
		default:
			t.Errorf("a la vez: %d", code)
		}
	}
	if created != 1 {
		t.Fatalf("a la vez se crearon %d tokens", created)
	}
	if code, _ := do(t, h, "POST", "/v1/me/tokens", `{"name":"t"}`, id); code != 409 {
		t.Fatalf("límite: %d", code)
	}
}
