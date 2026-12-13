// Gateway: puerta de entrada de Botear. Sirve el frontend y pasa /api y /webhooks a los servicios.
package main

import (
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/services/gateway/app"
)

func main() {
	token := os.Getenv("BOTEAR_INTERNAL_TOKEN")
	if token == "" {
		slog.Error("falta BOTEAR_INTERNAL_TOKEN")
		os.Exit(1)
	}
	a := &app.App{
		Upstreams: app.Upstreams{
			Users:         svc.Env("USERS_URL", "http://users:8083"),
			Flows:         svc.Env("FLOWS_URL", "http://flows:8084"),
			Bots:          svc.Env("BOTS_URL", "http://bots:8085"),
			Conversations: svc.Env("CONVERSATIONS_URL", "http://conversations:8086"),
			Integrations:  svc.Env("INTEGRATIONS_URL", "http://integrations:8087"),
			AI:            svc.Env("AI_URL", "http://ai:8088"),
			MCP:           svc.Env("MCP_URL", "http://mcp:8089"),
		},
		InternalToken: token,
		StaticDir:     svc.Env("STATIC_DIR", "/srv/web"),
		SecureCookie:  strings.HasPrefix(os.Getenv("BOTEAR_PUBLIC_URL"), "https://"),
	}
	// El chat de prueba y crear un flujo con la IA pueden esperar a un modelo.
	svc.ServeWith("gateway", ":"+svc.Env("PORT", "8080"), a.Routes(), 170*time.Second)
}
