package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Telegram respeta `limit`: 100 mensajes largos con el texto escapado pasan de 1 MB.
func TestMuchosMensajesLargosPendientes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Limit int }
		_ = json.NewDecoder(r.Body).Decode(&in)
		updates := make([]string, min(in.Limit, 100))
		for i := range updates {
			updates[i] = fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"chat":{"id":5,"type":"private"},"text":"%s"}}`, i, i, strings.Repeat(`\u043f`, 4096))
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":[`+strings.Join(updates, ",")+`]}`)
	}))
	defer srv.Close()
	if got, err := NewClient(srv.URL).GetUpdates(context.Background(), "t", 0); err != nil || len(got) == 0 {
		t.Errorf("no se pudo leer ninguno: %v", err)
	}
}
