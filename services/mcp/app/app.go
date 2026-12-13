// Package app es el servidor MCP de Botear en modo código: le da a un harness (Claude, ChatGPT,
// Gemini y otros) una API en JavaScript para crear, importar, exportar y manejar flujos y bots.
// El código corre en un sandbox sin red ni archivos; cada llamada pasa a los servicios con la
// identidad del token de quien llama, así que los permisos los siguen validando ellos.
package app

import (
	"net/http"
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
	// MaxHeapBytes corta las corridas si la memoria del servicio pasa este valor. Es de todo el
	// servicio, así que una corrida grande puede cortar a otra que corre a la vez.
	MaxHeapBytes uint64
	// Concurrent es cuántas corridas puede haber a la vez.
	Concurrent int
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
		MaxHeapBytes:   384 << 20,
		Concurrent:     4,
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

	clients map[string]*svc.Client
	slots   chan struct{}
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
	if l.QueueWait <= 0 {
		l.QueueWait = d.QueueWait
	}
	a.slots = make(chan struct{}, a.Limits.Concurrent)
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
