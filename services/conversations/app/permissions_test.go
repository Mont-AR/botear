package app

import (
	"context"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

// conversacion agrega una conversación de un bot, asignada a alguien si assigned no es "".
func (h *harness) conversacion(id, bot, handled, assigned string) {
	h.t.Helper()
	var who *string
	if assigned != "" {
		who = &assigned
	}
	if _, err := h.app.DB.Exec(context.Background(), `INSERT INTO conversations (id, org_id, bot_id, contact_id, handled_by, assigned_to)
		VALUES ($1, 'o1', $2, $1, $3, $4)`, id, bot, handled, who); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) estado(id string) (handled string, assigned *string) {
	h.t.Helper()
	_ = h.app.DB.QueryRow(context.Background(), `SELECT handled_by, assigned_to FROM conversations WHERE id = $1`, id).Scan(&handled, &assigned)
	return
}

// agente ve y responde en todos los bots menos b_vip, donde no ve nada, y en b_solo_ver solo mira.
var agente = &svc.Identity{UserID: "u2", OrgID: "o1", Role: "r_agent", Access: svc.Access{
	ConversationDefault: []string{"conversations.view", "conversations.create", "conversations.edit"},
	ConversationOverrides: map[string][]string{
		"b_vip":      {},
		"b_solo_ver": {"conversations.view"},
	},
}}

func TestVerSoloLasConversacionesDeSusBots(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("c1", "b1", "bot", "")
	h.conversacion("c2", "b_vip", "bot", "")
	h.conversacion("c3", "b_solo_ver", "bot", "")
	var box inbox
	h.do("GET", "/v1/conversations", agente, nil, nil, &box)
	if len(box.Conversations) != 2 {
		t.Fatalf("ve %d conversaciones", len(box.Conversations))
	}
	for _, c := range box.Conversations {
		if c.BotID == "b_vip" {
			t.Fatal("ve un bot que no debería")
		}
	}
	// Quien solo tiene permisos en un bot ve solo ese.
	soloVip := &svc.Identity{UserID: "u3", OrgID: "o1", Role: "r_vip", Access: svc.Access{
		ConversationOverrides: map[string][]string{"b_vip": {"conversations.view"}},
	}}
	h.do("GET", "/v1/conversations", soloVip, nil, nil, &box)
	if len(box.Conversations) != 1 || box.Conversations[0].BotID != "b_vip" {
		t.Fatalf("solo vip ve %+v", box.Conversations)
	}
	sinRol := &svc.Identity{UserID: "u4", OrgID: "o1", Role: ""}
	h.do("GET", "/v1/conversations", sinRol, nil, nil, &box)
	if len(box.Conversations) != 0 {
		t.Fatalf("sin rol ve %d", len(box.Conversations))
	}
	h.do("GET", "/v1/conversations", owner, nil, nil, &box)
	if len(box.Conversations) != 3 {
		t.Fatalf("el dueño ve %d", len(box.Conversations))
	}
}

func TestAccionesSegunElBot(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("c1", "b1", "waiting", "")
	h.conversacion("c2", "b_vip", "waiting", "")
	h.conversacion("c3", "b_solo_ver", "waiting", "")
	// En un bot que no ve, es como si no existiera.
	if code := h.do("POST", "/v1/conversations/c2/take-over", agente, nil, nil, nil); code != 404 {
		t.Errorf("tomar en bot que no ve: %d", code)
	}
	// Ve pero no puede tomarla ni responder.
	if code := h.do("POST", "/v1/conversations/c3/take-over", agente, nil, nil, nil); code != 403 {
		t.Errorf("tomar solo viendo: %d", code)
	}
	if code := h.do("POST", "/v1/conversations/c3/messages", agente, nil, map[string]string{"body": "hola"}, nil); code != 403 {
		t.Errorf("responder solo viendo: %d", code)
	}
	if handled, _ := h.estado("c3"); handled != "waiting" {
		t.Errorf("cambió sin permiso: %s", handled)
	}
	// Puede tomarla y queda asignada a él porque puede responder.
	if code := h.do("POST", "/v1/conversations/c1/take-over", agente, nil, nil, nil); code != 200 {
		t.Fatalf("tomar: %d", code)
	}
	if handled, who := h.estado("c1"); handled != "agent" || who == nil || *who != "u2" {
		t.Errorf("después de tomarla: %s %v", handled, who)
	}
	// Quien puede tomar pero no responder no se la asigna.
	supervisor := &svc.Identity{UserID: "u5", OrgID: "o1", Role: "r_sup", Access: svc.Access{
		ConversationDefault: []string{"conversations.view", "conversations.edit"},
	}}
	h.conversacion("c4", "b1", "waiting", "")
	if code := h.do("POST", "/v1/conversations/c4/take-over", supervisor, nil, nil, nil); code != 200 {
		t.Fatalf("supervisor toma: %d", code)
	}
	// Nadie la tiene y quien la tomó no puede responder: queda esperando a alguien que pueda.
	if handled, who := h.estado("c4"); handled != "waiting" || who != nil {
		t.Errorf("supervisor sin poder responder: %s %v", handled, who)
	}
	// Si ya estaba asignada a alguien, queda con esa persona atendiendo.
	h.conversacion("c5", "b1", "bot", "u2")
	if code := h.do("POST", "/v1/conversations/c5/take-over", supervisor, nil, nil, nil); code != 200 {
		t.Fatalf("supervisor toma asignada: %d", code)
	}
	if handled, who := h.estado("c5"); handled != "agent" || who == nil || *who != "u2" {
		t.Errorf("supervisor con asignada: %s %v", handled, who)
	}
	// Borrar pide su permiso en ese bot.
	if code := h.do("DELETE", "/v1/conversations/c1", agente, nil, nil, nil); code != 403 {
		t.Errorf("borrar sin permiso: %d", code)
	}
	if code := h.do("DELETE", "/v1/conversations/c1", owner, nil, nil, nil); code != 204 {
		t.Errorf("el dueño borra: %d", code)
	}
}

func TestSoltarAsignaciones(t *testing.T) {
	h := newHarness(t, "polling")
	h.conversacion("c1", "b1", "agent", "u2")         // sigue pudiendo
	h.conversacion("c2", "b_solo_ver", "agent", "u2") // ya no puede responder ahí
	h.conversacion("c3", "b1", "agent", "u9")         // ya no es miembro
	h.conversacion("c4", "b1", "bot", "u9")           // la atiende el bot: queda con el bot
	h.conversacion("c5", "b1", "agent", "u1")         // el dueño puede todo
	members := svc.ReplyAccessOf([]svc.Identity{*agente, *owner})
	if code := h.do("POST", "/internal/orgs/o1/assignments/release", owner, nil, map[string]any{}, nil); code != 400 {
		t.Errorf("sin miembros: %d", code)
	}
	var out map[string]int
	if code := h.do("POST", "/internal/orgs/o1/assignments/release", owner, nil, members, &out); code != 200 || out["released"] != 3 {
		t.Fatalf("soltar: %d %v", code, out)
	}
	want := map[string]string{"c1": "agent", "c2": "waiting", "c3": "waiting", "c4": "bot", "c5": "agent"}
	for id, handled := range want {
		got, who := h.estado(id)
		if got != handled {
			t.Errorf("%s: %s, quería %s", id, got, handled)
		}
		released := id == "c2" || id == "c3" || id == "c4"
		if released != (who == nil) {
			t.Errorf("%s: asignada a %v", id, who)
		}
	}
	// Sin token interno no se puede llamar.
	if code := h.do("POST", "/internal/orgs/o1/assignments/release", nil, nil, members, nil); code != 401 {
		t.Errorf("sin token: %d", code)
	}
}

func TestAsignarConversacion(t *testing.T) {
	h := newHarness(t, "polling")
	h.deps.members = map[string]svc.Identity{
		"u2": *agente,
		"u8": {UserID: "u8", OrgID: "o2", Role: "owner"},
	}
	h.conversacion("c1", "b1", "bot", "")
	h.conversacion("c2", "b_solo_ver", "bot", "")
	path := "/v1/conversations/c1/assignee"
	var c Conversation
	if code := h.do("PUT", path, owner, nil, map[string]any{"assignee": "u2"}, &c); code != 200 || c.AssignedTo == nil || *c.AssignedTo != "u2" {
		t.Fatalf("asignar: %d %+v", code, c)
	}
	// Asignar no cambia quién atiende.
	if handled, _ := h.estado("c1"); handled != "bot" {
		t.Errorf("cambió quién atiende: %s", handled)
	}
	// Solo a quien puede responder en ese bot y es de la organización.
	casos := []struct {
		conv     string
		assignee any
	}{
		{"c2", "u2"},  // solo mira en ese bot
		{"c1", "u8"},  // de otra organización
		{"c1", "u99"}, // no existe
		{"c1", ""},
		{"c1", 7},
	}
	for _, c := range casos {
		if code := h.do("PUT", "/v1/conversations/"+c.conv+"/assignee", owner, nil, map[string]any{"assignee": c.assignee}, nil); code != 400 {
			t.Errorf("asignar %s a %v: %d", c.conv, c.assignee, code)
		}
	}
	// Pide editar en ese bot; sin ver el bot, no existe.
	if code := h.do("PUT", "/v1/conversations/c2/assignee", agente, nil, map[string]any{"assignee": nil}, nil); code != 403 {
		t.Errorf("sin editar: %d", code)
	}
	h.conversacion("c3", "b_vip", "bot", "")
	if code := h.do("PUT", "/v1/conversations/c3/assignee", agente, nil, map[string]any{"assignee": nil}, nil); code != 404 {
		t.Errorf("bot que no ve: %d", code)
	}
	// Sin la clave no se toca nada.
	if code := h.do("PUT", path, owner, nil, map[string]any{"assigneeId": nil}, nil); code != 400 {
		t.Errorf("sin assignee: %d", code)
	}
	// null la deja sin asignar.
	if code := h.do("PUT", path, agente, nil, map[string]any{"assignee": nil}, &c); code != 200 || c.AssignedTo != nil {
		t.Errorf("sacar asignación: %d %+v", code, c)
	}
	// Si esperaba, la atiende quien la tiene; si la atendía una persona y queda sin nadie, vuelve a esperar.
	h.conversacion("c4", "b1", "waiting", "")
	h.do("PUT", "/v1/conversations/c4/assignee", owner, nil, map[string]any{"assignee": "u2"}, nil)
	if handled, _ := h.estado("c4"); handled != "agent" {
		t.Errorf("asignar una que esperaba: %s", handled)
	}
	h.do("PUT", "/v1/conversations/c4/assignee", owner, nil, map[string]any{"assignee": nil}, nil)
	if handled, who := h.estado("c4"); handled != "waiting" || who != nil {
		t.Errorf("sacar a quien la atendía: %s %v", handled, who)
	}
	// Si le cambian el rol justo mientras se asigna, la asignación se deshace.
	h.conversacion("c5", "b1", "waiting", "")
	h.deps.afterMember = func() { h.deps.members["u2"] = svc.Identity{UserID: "u2", OrgID: "o1", Role: "r_nada"} }
	if code := h.do("PUT", "/v1/conversations/c5/assignee", owner, nil, map[string]any{"assignee": "u2"}, nil); code != 409 {
		t.Errorf("rol cambiado en el medio: %d", code)
	}
	if handled, who := h.estado("c5"); handled != "waiting" || who != nil {
		t.Errorf("después del cambio de rol: %s %v", handled, who)
	}
	h.deps.afterMember = nil
	// Si users falla, no parece que la sesión venció.
	h.deps.memberErr = &svc.CallError{Status: 401, Code: svc.CodeUnauthorized}
	if code := h.do("PUT", path, owner, nil, map[string]any{"assignee": "u2"}, nil); code != 502 {
		t.Errorf("users falla: %d", code)
	}
}
