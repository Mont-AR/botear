package app

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/pkg/svc/svctest"
	"github.com/Mont-AR/botear/services/users/migrations"
)

// Caso de la revisión adversaria de todo el proyecto: un 401 cierra la sesión en la interfaz.
func TestUnaFallaDeLaBaseNoCierraLaSesion(t *testing.T) {
	h := (&App{DB: svctest.DB(t, migrations.FS), Mode: "local"}).Routes()
	_, out := do(t, h, "POST", "/v1/setup", owner, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("GET", "/v1/me", nil).WithContext(ctx)
	svc.SetIdentity(req.Header, svc.Identity{UserID: out["user"].(map[string]any)["id"].(string), OrgID: "o", Role: "owner"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == 401 {
		t.Errorf("la base no respondió y dice 401: %s", rec.Body)
	}
}
