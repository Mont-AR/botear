package example

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Mont-AR/botear/pkg/config"
)

func TestHealthzExponeModo(t *testing.T) {
	for _, mode := range []config.Mode{config.ModeLocal, config.ModeCloud} {
		rec := httptest.NewRecorder()
		NewHandler(config.Config{Mode: mode}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: código %d", mode, rec.Code)
		}
		var body map[string]string
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["status"] != "ok" || body["mode"] != string(mode) {
			t.Errorf("%s: cuerpo %v", mode, body)
		}
	}
}
