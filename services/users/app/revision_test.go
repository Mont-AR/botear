package app

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
)

// revisionDueno crea la cuenta y devuelve la identidad de quien la creó.
func revisionDueno(t *testing.T, h http.Handler) *svc.Identity {
	t.Helper()
	_, s := do(t, h, "POST", "/v1/setup", owner, nil)
	_, raw := do(t, h, "POST", "/internal/sessions/resolve", `{"token":"`+s["token"].(string)+`"}`, nil)
	return &svc.Identity{UserID: raw["userId"].(string), OrgID: raw["orgId"].(string), Role: raw["role"].(string)}
}

func TestNombreDeLaOrganizacion(t *testing.T) {
	h := newApp(t, "local")
	id := revisionDueno(t, h)
	for caso, name := range map[string]string{"larguísimo": strings.Repeat("a", 50000), "con NUL": `a\u0000b`} {
		if code, _ := do(t, h, "PUT", "/v1/organization", `{"name":"`+name+`","timeZone":"UTC"}`, id); code != 400 {
			t.Errorf("nombre %s: %d", caso, code)
		}
	}
}

func TestContrasenaLarga(t *testing.T) {
	code, out := do(t, newApp(t, "local"), "POST", "/v1/setup", strings.Replace(owner, "una-clave-larga", strings.Repeat("a", 300), 1), nil)
	if e, _ := out["error"].(map[string]any); code != 400 || strings.Contains(e["message"].(string), "at least") {
		t.Fatalf("contraseña de 300 caracteres: %d %v", code, out)
	}
}
