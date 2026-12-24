package app

import (
	"encoding/json"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

func TestPermisosDeFlujos(t *testing.T) {
	h := newHarness(t)
	var created Flow
	h.do("POST", "/v1/flows", owner, map[string]string{"name": "Recepción"}, &created)
	def := json.RawMessage(DefaultDefinition)
	role := func(perms ...string) *svc.Identity {
		return &svc.Identity{UserID: "u3", OrgID: "o1", Role: "r_x", Access: svc.Access{Permissions: perms}}
	}

	// Sin ver flujos: la lista viene vacía (no falla), y abrir o probar no se puede.
	var list flowList
	if code := h.do("GET", "/v1/flows", role(), nil, &list); code != 200 || len(list.Flows) != 0 || len(list.Options) != 0 || len(list.Examples) != 2 {
		t.Fatalf("sin permisos: %d %+v", code, list)
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/v1/flows/" + created.ID},
		{"POST", "/v1/flows/validate"},
		{"POST", "/v1/flows/simulate"},
	} {
		if code := h.do(c.method, c.path, role("bots.view"), map[string]any{"definition": def, "state": map[string]any{"nodeId": nil}, "input": "x"}, nil); code != 403 {
			t.Errorf("%s %s sin ver: %d", c.method, c.path, code)
		}
	}
	// Quien ve bots recibe solo id y nombre, para saber qué flujo usa cada bot.
	h.do("GET", "/v1/flows", role("bots.view"), nil, &list)
	if len(list.Flows) != 0 || len(list.Options) != 1 || list.Options[0].Name != "Recepción" {
		t.Fatalf("con bots.view: %+v", list)
	}

	// Cada acción pide su permiso.
	viewer := role("flows.view")
	if code := h.do("POST", "/v1/flows", viewer, map[string]string{"name": "X"}, nil); code != 403 {
		t.Errorf("crear: %d", code)
	}
	if code := h.do("POST", "/v1/flows/"+created.ID+"/duplicate", viewer, nil, nil); code != 403 {
		t.Errorf("duplicar: %d", code)
	}
	if code := h.do("POST", "/v1/flows/import", viewer, map[string]any{"name": "X", "definition": def}, nil); code != 403 {
		t.Errorf("importar: %d", code)
	}
	if code := h.do("PUT", "/v1/flows/"+created.ID, role("flows.create"), map[string]any{"name": "Y", "definition": def}, nil); code != 403 {
		t.Errorf("guardar sin editar: %d", code)
	}
	if code := h.do("DELETE", "/v1/flows/"+created.ID, role("flows.edit"), nil, nil); code != 403 {
		t.Errorf("borrar sin permiso: %d", code)
	}
	if code := h.do("POST", "/v1/flows/assistant", role("flows.create", "flows.edit"), map[string]any{"connectionId": "x", "messages": user("hola")}, nil); code != 403 {
		t.Errorf("asistente sin ser dueño: %d", code)
	}

	editor := role("flows.create", "flows.edit", "flows.delete")
	var dup Flow
	if code := h.do("POST", "/v1/flows/"+created.ID+"/duplicate", editor, nil, &dup); code != 201 {
		t.Fatalf("duplicar con permiso: %d", code)
	}
	if code := h.do("PUT", "/v1/flows/"+dup.ID, editor, map[string]any{"name": "Copia", "definition": def}, nil); code != 200 {
		t.Errorf("guardar con permiso: %d", code)
	}
	if code := h.do("DELETE", "/v1/flows/"+dup.ID, editor, nil, nil); code != 204 {
		t.Errorf("borrar con permiso: %d", code)
	}
}
