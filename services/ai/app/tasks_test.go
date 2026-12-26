package app

import (
	"strings"
	"testing"
)

func TestTareasDeCadaConexion(t *testing.T) {
	h := newHarness(t)
	a := h.create(map[string]string{"name": "A", "provider": "openai", "model": "m", "secret": "k"})
	b := h.create(map[string]string{"name": "B", "provider": "openai", "model": "m", "secret": "k"})
	const path = "/v1/ai-connections/tasks"
	list := func() map[string]string {
		var out struct{ Tasks map[string]string }
		if code, body := h.do("GET", "/v1/ai-connections", owner, nil, &out); code != 200 {
			t.Fatalf("lista: %d %s", code, body)
		}
		return out.Tasks
	}
	if got := list(); len(got) != 4 || got["flows"] != "" {
		t.Fatalf("sin elegir: %v", got)
	}
	save := func(tasks map[string]string) (int, string) {
		return h.do("PUT", path, owner, map[string]any{"tasks": tasks}, nil)
	}
	if code, body := save(map[string]string{"assistant": a.ID, "flows": b.ID, "replies": ""}); code != 200 {
		t.Fatalf("guardar: %d %s", code, body)
	}
	if got := list(); got["assistant"] != a.ID || got["flows"] != b.ID || got["setup"] != "" || got["replies"] != "" {
		t.Fatalf("elegidas: %v", got)
	}

	// Un pedido con problemas no cambia nada.
	if code, _ := save(map[string]string{"otra": a.ID}); code != 400 {
		t.Errorf("tarea desconocida: %d", code)
	}
	if code, _ := save(map[string]string{"assistant": b.ID, "flows": "ai_nada"}); code != 404 {
		t.Errorf("conexión desconocida: %d", code)
	}
	if code, _ := h.do("PUT", path, other, map[string]any{"tasks": map[string]string{"flows": a.ID}}, nil); code != 404 {
		t.Errorf("otra organización: %d", code)
	}
	if code, _ := h.do("PUT", path, agent, map[string]any{"tasks": map[string]string{}}, nil); code != 403 {
		t.Errorf("sin ser dueño: %d", code)
	}
	if got := list(); got["assistant"] != a.ID || got["flows"] != b.ID {
		t.Fatalf("cambió con un error: %v", got)
	}
	if _, body := h.do("GET", "/v1/ai-connections", other, nil, nil); strings.Contains(body, a.ID) {
		t.Fatalf("otra organización ve las tareas: %s", body)
	}

	// Al borrar la conexión, la tarea queda sin elegir.
	if code, body := h.do("DELETE", "/v1/ai-connections/"+b.ID, owner, nil, nil); code != 204 {
		t.Fatalf("borrar: %d %s", code, body)
	}
	if got := list(); got["flows"] != "" || got["assistant"] != a.ID {
		t.Fatalf("después de borrar: %v", got)
	}
}
