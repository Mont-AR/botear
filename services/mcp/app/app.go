// Package app es el servidor MCP de Botear en modo código: le da a un harness (Claude, ChatGPT,
// Gemini y otros) una API en JavaScript para crear, importar, exportar y manejar flujos y bots.
// Cada corrida es un proceso aparte, sin red, archivos ni el token interno; cada llamada la hace
// este servicio con la identidad del token de quien llama, así que los permisos los siguen
// validando los servicios.
package app

import (
	"net/http"
	"sync"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// Upstreams son las URL internas de los servicios que usa la API.
type Upstreams struct {
	Flows, Bots, Integrations, AI, Conversations string
}

// Limits acotan cada corrida de código.
type Limits struct {
	// Timeout es lo que puede durar una corrida, llamadas incluidas.
	Timeout time.Duration
	// MaxCalls es cuántas llamadas a Botear puede hacer una corrida.
	MaxCalls int
	// MaxCodeBytes es el largo máximo del código.
	MaxCodeBytes int
	// MaxOutputBytes es lo que se devuelve como máximo; el resto se corta.
	MaxOutputBytes int
	// MaxHeapBytes es la memoria que puede usar cada corrida. Cada una corre en su propio
	// proceso, así que una corrida grande no corta a las otras.
	MaxHeapBytes uint64
	// Concurrent es cuántas corridas puede haber a la vez.
	Concurrent int
	// PerOrg es cuántas de esas corridas puede tener una misma organización en esta
	// instancia, así una no ocupa todos los lugares.
	PerOrg int
	// QueueWait es lo que espera una corrida a que se libere un lugar.
	QueueWait time.Duration
}

// DefaultLimits son los límites de una instalación normal.
func DefaultLimits() Limits {
	return Limits{
		Timeout:        60 * time.Second,
		MaxCalls:       100,
		MaxCodeBytes:   100 << 10,
		MaxOutputBytes: 100 << 10,
		MaxHeapBytes:   192 << 20,
		Concurrent:     4,
		PerOrg:         2,
		QueueWait:      10 * time.Second,
	}
}

// MaxRequestBytes es el tamaño máximo de un mensaje JSON-RPC.
const MaxRequestBytes = 1 << 20

// App es el servicio mcp.
type App struct {
	Upstreams     Upstreams
	InternalToken string
	Limits        Limits
	// Sandbox es el comando que corre el código; por defecto, este mismo programa con el
	// argumento sandbox. SandboxEnv son las únicas variables de entorno que recibe.
	Sandbox    []string
	SandboxEnv []string

	clients map[string]*svc.Client
	slots   chan struct{}
	orgMu   sync.Mutex
	orgRuns map[string]*orgSlots
}

// Routes arma las rutas. /mcp solo recibe pedidos del gateway, con la identidad ya resuelta.
func (a *App) Routes() http.Handler {
	// Lo que no se fijó toma el valor de siempre.
	d := DefaultLimits()
	l := &a.Limits
	if l.Timeout <= 0 {
		l.Timeout = d.Timeout
	}
	if l.MaxCalls <= 0 {
		l.MaxCalls = d.MaxCalls
	}
	if l.MaxCodeBytes <= 0 {
		l.MaxCodeBytes = d.MaxCodeBytes
	}
	if l.MaxOutputBytes <= 0 {
		l.MaxOutputBytes = d.MaxOutputBytes
	}
	if l.MaxHeapBytes == 0 {
		l.MaxHeapBytes = d.MaxHeapBytes
	}
	if l.Concurrent <= 0 {
		l.Concurrent = d.Concurrent
	}
	if l.PerOrg <= 0 {
		l.PerOrg = d.PerOrg
	}
	if l.QueueWait <= 0 {
		l.QueueWait = d.QueueWait
	}
	if len(a.Sandbox) == 0 {
		a.Sandbox = sandboxCommand()
	}
	a.slots = make(chan struct{}, a.Limits.Concurrent)
	a.orgRuns = map[string]*orgSlots{}
	a.clients = map[string]*svc.Client{}
	for name, url := range map[string]string{"flows": a.Upstreams.Flows, "bots": a.Upstreams.Bots, "integrations": a.Upstreams.Integrations, "ai": a.Upstreams.AI, "conversations": a.Upstreams.Conversations} {
		// Sin tiempo propio: lo corta el contexto de la corrida.
		a.clients[name] = &svc.Client{BaseURL: url, Token: a.InternalToken, HTTP: &http.Client{}}
	}
	mux := http.NewServeMux()
	svc.Health(mux)
	mux.HandleFunc("POST /mcp", svc.Authed(a.mcp))
	// Sin sesiones ni notificaciones del servidor: no hay flujo SSE que abrir ni sesión que cerrar.
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Allow", http.MethodPost)
		svc.Error(w, http.StatusMethodNotAllowed, svc.CodeInvalid, "Use POST.")
	})
	return mux
}
