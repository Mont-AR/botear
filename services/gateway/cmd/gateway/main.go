// Gateway: puerta de entrada de Botear. Sirve el frontend y pasa /api y /webhooks a los servicios.
package main

import (
	"log/slog"
	"os"
	"strconv"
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
		TrustProxy:    trustProxy(),
		Mode:          svc.Env("BOTEAR_MODE", "local"),
		PublicURL:     strings.TrimRight(os.Getenv("BOTEAR_PUBLIC_URL"), "/"),
	}
	if a.Mode == "cloud" && a.PublicURL == "" {
		slog.Warn("gateway: modo nube sin BOTEAR_PUBLIC_URL; las apps no se pueden conectar al MCP con OAuth")
	}
	// El chat de prueba y crear un flujo con la IA pueden esperar a un modelo.
	svc.ServeWith("gateway", ":"+svc.Env("PORT", "8080"), a.Routes(), 170*time.Second)
}

// trustProxy lee BOTEAR_TRUST_PROXY: cuántos proxies de confianza hay adelante del gateway.
func trustProxy() int {
	v := strings.TrimSpace(os.Getenv("BOTEAR_TRUST_PROXY"))
	if v == "" {
		slog.Info("gateway: sin proxy adelante (BOTEAR_TRUST_PROXY=0); el límite por IP usa la dirección de la conexión")
		return 0
	}
	// Antes valía "1" o nada; "true" se toma como un proxy.
	switch strings.ToLower(v) {
	case "true", "yes", "on":
		slog.Warn("BOTEAR_TRUST_PROXY ahora es la cantidad de proxies; se toma como 1", "valor", v)
		return 1
	case "false", "no", "off":
		v = "0"
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 10 {
		slog.Error("BOTEAR_TRUST_PROXY tiene que ser un número de proxies entre 0 y 10", "valor", v)
		os.Exit(1)
	}
	if n == 0 {
		slog.Info("gateway: sin proxy adelante (BOTEAR_TRUST_PROXY=0); el límite por IP usa la dirección de la conexión")
	}
	return n
}
