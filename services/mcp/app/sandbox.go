package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"runtime/metrics"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/dlclark/regexp2"
	"github.com/dop251/goja"
)

// MaxRegexpTime corta una expresión regular que no termina (las que goja no puede pasar a
// regexp de Go, como las de referencias hacia atrás). Sin esto, no la frena ni el límite de tiempo.
const MaxRegexpTime = 2 * time.Second

func init() {
	regexp2.DefaultMatchTimeout = MaxRegexpTime
}

//go:embed prelude.js
var prelude string

// route es una llamada que el código puede hacer. La ruta la arma el servidor, nunca el código.
type route struct {
	service, method, path string
	// withID dice que la ruta lleva un id en lugar de {id}.
	withID bool
}

var routes = map[string]route{
	"flows.list":          {"flows", http.MethodGet, "/v1/flows", false},
	"flows.get":           {"flows", http.MethodGet, "/v1/flows/{id}", true},
	"flows.create":        {"flows", http.MethodPost, "/v1/flows", false},
	"flows.save":          {"flows", http.MethodPut, "/v1/flows/{id}", true},
	"flows.delete":        {"flows", http.MethodDelete, "/v1/flows/{id}", true},
	"flows.duplicate":     {"flows", http.MethodPost, "/v1/flows/{id}/duplicate", true},
	"flows.validate":      {"flows", http.MethodPost, "/v1/flows/validate", false},
	"flows.simulate":      {"flows", http.MethodPost, "/v1/flows/simulate", false},
	"flows.import":        {"flows", http.MethodPost, "/v1/flows/import", false},
	"bots.list":           {"bots", http.MethodGet, "/v1/bots", false},
	"bots.get":            {"bots", http.MethodGet, "/v1/bots/{id}", true},
	"bots.create":         {"bots", http.MethodPost, "/v1/bots", false},
	"bots.update":         {"bots", http.MethodPut, "/v1/bots/{id}", true},
	"bots.status":         {"bots", http.MethodPut, "/v1/bots/{id}/status", true},
	"bots.delete":         {"bots", http.MethodDelete, "/v1/bots/{id}", true},
	"services.list":       {"bots", http.MethodGet, "/v1/services", false},
	"apiConnections.list": {"integrations", http.MethodGet, "/v1/api-connections", false},
	"aiConnections.list":  {"ai", http.MethodGet, "/v1/ai-connections", false},
	"conversations.list":  {"conversations", http.MethodGet, "/v1/conversations", false},
}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// callResult es lo que recibe el preludio de cada llamada.
type callResult struct {
	OK      bool            `json:"ok"`
	Data    json.RawMessage `json:"data,omitempty"`
	Status  int             `json:"status,omitempty"`
	Code    string          `json:"code,omitempty"`
	Message string          `json:"message,omitempty"`
}

func encode(v callResult) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// output junta lo que escribe el código, sin pasar del máximo.
type output struct {
	b     strings.Builder
	limit int
	cut   bool
}

func (o *output) write(s string) {
	if o.cut {
		return
	}
	if o.b.Len()+len(s) > o.limit {
		n := max(o.limit-o.b.Len(), 0)
		// No se corta en medio de un carácter.
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		o.b.WriteString(s[:n])
		o.cut = true
		return
	}
	o.b.WriteString(s)
}

func (o *output) String() string {
	if o.cut {
		return o.b.String() + fmt.Sprintf("\n… (output cut at %d KB: return less data)", o.limit>>10)
	}
	return o.b.String()
}

func heapBytes() uint64 {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return sample[0].Value.Uint64()
}

// run corre el código en un sandbox nuevo. Devuelve lo que escribió y si terminó con error.
func (a *App) run(parent context.Context, id svc.Identity, code string) (string, bool) {
	limits := a.Limits
	wait := time.NewTimer(limits.QueueWait)
	select {
	case a.slots <- struct{}{}:
		wait.Stop()
		defer func() { <-a.slots }()
	case <-wait.C:
		return "Botear is busy running other code. Try again in a moment.", true
	case <-parent.Done():
		wait.Stop()
		return "The request was cancelled.", true
	}
	ctx, cancel := context.WithTimeout(parent, limits.Timeout)
	defer cancel()

	vm := goja.New()
	vm.SetMaxCallStackSize(1024)
	out := &output{limit: limits.MaxOutputBytes}
	calls := 0

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				vm.Interrupt("timeout")
				return
			case <-tick.C:
				if limits.MaxHeapBytes > 0 && heapBytes() > limits.MaxHeapBytes {
					vm.Interrupt("memory")
					return
				}
			}
		}
	}()

	_ = vm.Set("__log", func(s string) {
		out.write(s + "\n")
	})
	_ = vm.Set("__call", func(name, rid, body string) string {
		rt, ok := routes[name]
		if !ok {
			return encode(callResult{Status: 400, Code: svc.CodeInvalid, Message: "Unknown call."})
		}
		calls++
		if calls > limits.MaxCalls {
			return encode(callResult{Status: 429, Code: "limit", Message: fmt.Sprintf("This run made more than %d calls to Botear. Split the work into smaller runs.", limits.MaxCalls)})
		}
		path := rt.path
		if rt.withID {
			if !validID.MatchString(rid) {
				return encode(callResult{Status: 404, Code: svc.CodeNotFound, Message: "Not found: the id is not valid."})
			}
			path = strings.Replace(path, "{id}", url.PathEscape(rid), 1)
		}
		var payload any
		if body != "" {
			payload = json.RawMessage(body)
		}
		var data json.RawMessage
		err := a.clients[rt.service].Do(ctx, rt.method, path, &id, payload, &data)
		var call *svc.CallError
		switch {
		case err == nil:
			if len(data) == 0 {
				data = json.RawMessage("null")
			}
			return encode(callResult{OK: true, Data: data})
		case ctx.Err() != nil:
			return encode(callResult{Status: 504, Code: "timeout", Message: "The run took too long."})
		case errors.As(err, &call):
			return encode(callResult{Status: call.Status, Code: call.Code, Message: call.Message})
		default:
			return encode(callResult{Status: 502, Code: svc.CodeUnavailable, Message: "A Botear service didn't answer. Try again in a moment."})
		}
	})
	if _, err := vm.RunString(prelude); err != nil {
		return "Botear's API could not start.", true
	}
	// Se guarda antes de correr el código, que podría borrarlo o cambiarlo.
	stringify, ok := goja.AssertFunction(vm.Get("__json"))
	if !ok || vm.GlobalObject().Delete("__json") != nil {
		return "Botear's API could not start.", true
	}

	// Va en la misma línea que el código, así los números de línea de los errores coinciden.
	value, err := vm.RunScript("code.js", "(async function () {"+code+"\n})()")
	if err != nil {
		return out.String() + describe(err, limits), true
	}
	promise, ok := value.Export().(*goja.Promise)
	if !ok {
		return out.String() + "Error: the code did not run.", true
	}
	switch promise.State() {
	case goja.PromiseStateRejected:
		return out.String() + "Error: " + errorText(vm, promise.Result()), true
	case goja.PromiseStatePending:
		return out.String() + "Error: the code didn't finish. Use await on every promise.", true
	}
	result := promise.Result()
	if goja.IsUndefined(result) {
		if out.b.Len() == 0 {
			return "Done. Nothing was returned: use `return` to see a value.", false
		}
		return out.String(), false
	}
	text, err := stringify(goja.Undefined(), result)
	if err != nil {
		return out.String() + describe(err, limits), true
	}
	if out.b.Len() > 0 {
		out.write("\nResult:\n")
	}
	out.write(text.String())
	return out.String(), false
}

func describe(err error, limits Limits) string {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		if interrupted.Value() == "memory" {
			return "Error: Botear ran low on memory and stopped the code. Work with less data at a time."
		}
		return fmt.Sprintf("Error: the code ran for more than %d seconds and was stopped.", int(limits.Timeout.Seconds()))
	}
	var exception *goja.Exception
	if errors.As(err, &exception) {
		// goja repite el nombre en los errores de sintaxis.
		return strings.Replace(exception.Error(), "SyntaxError: SyntaxError: ", "SyntaxError: ", 1)
	}
	return "Error: " + err.Error()
}

func errorText(vm *goja.Runtime, v goja.Value) string {
	if obj, ok := v.(*goja.Object); ok {
		if msg := obj.Get("message"); msg != nil && !goja.IsUndefined(msg) {
			name := "Error"
			if n := obj.Get("name"); n != nil && !goja.IsUndefined(n) {
				name = n.String()
			}
			text := name + ": " + msg.String()
			if status := obj.Get("status"); status != nil && !goja.IsUndefined(status) {
				text += fmt.Sprintf(" (status %s)", status.String())
			}
			// La primera línea del código del usuario donde pasó, si la hay.
			if stack := obj.Get("stack"); stack != nil && !goja.IsUndefined(stack) {
				for _, line := range strings.Split(stack.String(), "\n") {
					if at := strings.TrimSpace(line); strings.HasPrefix(at, "at code.js:") {
						text += "\n" + at
						break
					}
				}
			}
			return text
		}
	}
	return v.String()
}
