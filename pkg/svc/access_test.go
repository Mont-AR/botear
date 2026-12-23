package svc

import (
	"net/http"
	"slices"
	"testing"
)

func TestPermisos(t *testing.T) {
	agent := Identity{UserID: "u", OrgID: "o", Role: "r_agent", Access: Access{
		Permissions:           []string{"flows.view"},
		ConversationDefault:   []string{"conversations.view", "conversations.create"},
		ConversationOverrides: map[string][]string{"b_vip": {}, "b_extra": {"conversations.view", "conversations.edit"}},
	}}
	cases := []struct {
		got, want bool
		name      string
	}{
		{agent.Can("flows.view"), true, "flows.view"},
		{agent.Can("flows.edit"), false, "flows.edit"},
		{agent.Can("conversations.edit"), true, "edit en algún bot"},
		{agent.Can("conversations.delete"), false, "delete en ningún bot"},
		{agent.CanOnBot("conversations.view", "b_otro"), true, "por defecto"},
		{agent.CanOnBot("conversations.view", "b_vip"), false, "bot propio sin permisos"},
		{agent.CanOnBot("conversations.edit", "b_extra"), true, "bot propio con edit"},
		{agent.CanOnBot("conversations.create", "b_extra"), false, "bot propio sin create"},
		{Identity{Role: "owner"}.CanOnBot("conversations.delete", "x"), true, "dueño"},
		{Identity{Role: ""}.Can("flows.view"), false, "sin rol"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: %v, quería %v", c.name, c.got, c.want)
		}
	}
	byDefault, ids := agent.BotsWith("conversations.view")
	if !byDefault || !slices.Equal(ids, []string{"b_vip"}) {
		t.Errorf("BotsWith view: %v %v", byDefault, ids)
	}
	byDefault, ids = agent.BotsWith("conversations.edit")
	if byDefault || !slices.Equal(ids, []string{"b_extra"}) {
		t.Errorf("BotsWith edit: %v %v", byDefault, ids)
	}
}

func TestNormalizar(t *testing.T) {
	a := Access{
		Permissions:           []string{"bots.edit", "conversations.view", "nada", "flows.delete"},
		ConversationDefault:   []string{"conversations.create", "flows.view"},
		ConversationOverrides: map[string][]string{"b": {"conversations.delete"}},
	}.Normalize()
	if !slices.Equal(a.Permissions, []string{"flows.view", "flows.delete", "bots.view", "bots.edit"}) {
		t.Errorf("permisos: %v", a.Permissions)
	}
	if !slices.Equal(a.ConversationDefault, []string{"conversations.view", "conversations.create"}) {
		t.Errorf("por defecto: %v", a.ConversationDefault)
	}
	if !slices.Equal(a.ConversationOverrides["b"], []string{"conversations.view", "conversations.delete"}) {
		t.Errorf("bot: %v", a.ConversationOverrides["b"])
	}
}

func TestIdentidadEnEncabezados(t *testing.T) {
	id := Identity{UserID: "u", OrgID: "o", Role: "r", Access: Access{Permissions: []string{"flows.view"}}}
	h := http.Header{}
	SetIdentity(h, id)
	r := &http.Request{Header: h}
	got, ok := IdentityFrom(r)
	if !ok || !got.Can("flows.view") || got.Can("flows.edit") {
		t.Fatalf("identidad: %+v", got)
	}
	// Permisos que no se pueden leer: ninguno.
	h.Set(HeaderAccess, "{roto")
	got, _ = IdentityFrom(&http.Request{Header: h})
	if got.Can("flows.view") {
		t.Fatal("con permisos rotos no debería poder nada")
	}
	// El dueño no manda permisos.
	h = http.Header{}
	h.Set(HeaderAccess, "x")
	SetIdentity(h, Identity{UserID: "u", OrgID: "o", Role: "owner"})
	if h.Get(HeaderAccess) != "" {
		t.Fatal("el dueño no lleva permisos")
	}
}

func TestQuienPuedeResponder(t *testing.T) {
	ventas := Identity{UserID: "u2", OrgID: "o1", Role: "r_ventas", Access: Access{
		ConversationDefault:   []string{"conversations.view", "conversations.create"},
		ConversationOverrides: map[string][]string{"b_vip": {"conversations.view"}},
	}}
	soloVip := Identity{UserID: "u3", OrgID: "o1", Role: "r_vip", Access: Access{
		ConversationOverrides: map[string][]string{"b_vip": {"conversations.create"}},
	}}
	otroDeVentas := Identity{UserID: "u4", OrgID: "o1", Role: "r_ventas", Access: ventas.Access}
	in := ReplyAccessOf([]Identity{{UserID: "u1", OrgID: "o1", Role: OwnerRole}, ventas, soloVip, otroDeVentas, {UserID: "u5", OrgID: "o1"}})
	if len(in.Roles) != 2 {
		t.Fatalf("cada rol va una vez: %+v", in.Roles)
	}
	casos := []struct {
		user, bot string
		want      bool
	}{
		{"u1", "b_vip", true},
		{"u2", "b1", true},
		{"u2", "b_vip", false},
		{"u4", "b1", true},
		{"u3", "b_vip", true},
		{"u3", "b1", false},
		{"u5", "b1", false},
		{"u9", "b1", false},
	}
	for _, c := range casos {
		if got := in.CanReply(c.user, c.bot); got != c.want {
			t.Errorf("%s en %s: %v", c.user, c.bot, got)
		}
	}
}
