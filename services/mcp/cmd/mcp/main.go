// Servicio mcp: el servidor MCP en modo código para usar Botear desde un harness.
package main

import (
	"os"
	"runtime/debug"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/Mont-AR/botear/services/mcp/app"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == app.SandboxArg {
		os.Exit(app.RunSandbox(os.Stdin, os.Stdout))
	}
	token := os.Getenv("BOTEAR_INTERNAL_TOKEN")
	a := &app.App{
		Upstreams: app.Upstreams{
			Flows:         svc.Env("FLOWS_URL", "http://flows:8084"),
			Bots:          svc.Env("BOTS_URL", "http://bots:8085"),
			Integrations:  svc.Env("INTEGRATIONS_URL", "http://integrations:8087"),
			AI:            svc.Env("AI_URL", "http://ai:8088"),
			Conversations: svc.Env("CONVERSATIONS_URL", "http://conversations:8086"),
		},
		InternalToken: token,
		Limits:        app.DefaultLimits(),
	}
	// Las corridas son procesos aparte; el servicio en sí usa poco.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(384 << 20)
	}
	handler := svc.RequireInternalToken(token, a.Routes())
	// Una corrida puede esperar su lugar y después usar todo su tiempo.
	svc.ServeWith("mcp", ":"+svc.Env("PORT", "8089"), handler, a.Limits.QueueWait+a.Limits.Timeout+10*time.Second)
}
