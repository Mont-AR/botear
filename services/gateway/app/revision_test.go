package app

import (
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

// El encabezado Connection del cliente no puede borrar la identidad que pone el gateway.
func TestConnectionNoBorraLaIdentidad(t *testing.T) {
	h := newHarness(t)
	h.req("GET", "/api/flows", "", map[string]string{"Cookie": session["Cookie"], "Connection": svc.HeaderRole + ", " + svc.HeaderOrg})
	if got := h.other[len(h.other)-1]; got.Role != "owner" || got.Org != "o1" {
		t.Fatalf("la identidad llegó incompleta: %+v", got)
	}
}
