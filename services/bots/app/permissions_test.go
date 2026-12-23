package app

import (
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

func TestPermisosDeBots(t *testing.T) {
	h := newHarness(t)
	b := h.createBot()
	vip := h.createBot()
	role := func(perms []string, def []string, overrides map[string][]string) *svc.Identity {
		return &svc.Identity{UserID: "u3", OrgID: "o1", Role: "r_x", Access: svc.Access{Permissions: perms, ConversationDefault: def, ConversationOverrides: overrides}}
	}
	var list struct{ Bots []Bot }

	// Solo conversaciones, y no en el bot vip: ve el otro bot sin los datos de conexión.
	agent := role(nil, []string{"conversations.view"}, map[string][]string{vip.ID: {}})
	h.do("GET", "/v1/bots", agent, nil, &list)
	if len(list.Bots) != 1 || list.Bots[0].ID != b.ID || len(list.Bots[0].Connection.Values) != 0 || list.Bots[0].Connection.WebhookToken != "" {
		t.Fatalf("solo conversaciones: %+v", list.Bots)
	}
	if code, _ := h.do("GET", "/v1/bots/"+vip.ID, agent, nil, nil); code != 404 {
		t.Errorf("abrir un bot que no ve: %d", code)
	}
	nobody := role(nil, nil, nil)
	h.do("GET", "/v1/bots", nobody, nil, &list)
	if len(list.Bots) != 0 {
		t.Fatalf("sin rol ve %d bots", len(list.Bots))
	}

	// Quien edita bots ve el token del webhook; quien solo los ve, no.
	editor := role([]string{"bots.edit"}, nil, nil)
	var got Bot
	h.do("GET", "/v1/bots/"+b.ID, editor, nil, &got)
	if got.Connection.WebhookToken == "" {
		t.Error("el editor no ve el token del webhook")
	}
	h.do("GET", "/v1/bots/"+b.ID, role([]string{"bots.view"}, nil, nil), nil, &got)
	if got.Connection.WebhookToken != "" {
		t.Error("quien solo ve bots ve el token del webhook")
	}

	viewer := role([]string{"bots.view"}, nil, nil)
	checks := []struct {
		method, path string
		id           *svc.Identity
		body         any
	}{
		{"POST", "/v1/bots", viewer, map[string]string{"name": "X", "flowId": "f1", "service": "telegram"}},
		{"PUT", "/v1/bots/" + b.ID, viewer, map[string]string{"name": "X", "flowId": "f1"}},
		{"PUT", "/v1/bots/" + b.ID + "/connection", viewer, map[string]any{"values": map[string]string{}, "secrets": map[string]string{}}},
		{"POST", "/v1/bots/" + b.ID + "/connection/test", viewer, nil},
		{"DELETE", "/v1/bots/" + b.ID, editor, nil},
		{"PUT", "/v1/bots/" + b.ID + "/status", role([]string{"bots.create", "bots.edit", "bots.delete"}, nil, nil), map[string]string{"status": "paused"}},
	}
	for _, c := range checks {
		if code, _ := h.do(c.method, c.path, c.id, c.body, nil); code != 403 {
			t.Errorf("%s %s: %d", c.method, c.path, code)
		}
	}
	if code, _ := h.do("PUT", "/v1/bots/"+b.ID, editor, map[string]string{"name": "Cambiado", "flowId": "f1"}, nil); code != 200 {
		t.Errorf("editar con permiso: %d", code)
	}
	if code, _ := h.do("DELETE", "/v1/bots/"+vip.ID, role([]string{"bots.delete"}, nil, nil), nil, nil); code != 204 {
		t.Errorf("borrar con permiso: %d", code)
	}
}
