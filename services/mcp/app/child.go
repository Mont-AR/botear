package app

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime/metrics"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mont-AR/botear/pkg/svc"
	"github.com/dop251/goja"
)

//go:embed prelude.js
var prelude string

// MaxCallBytes es el tamaño máximo de los datos de una llamada: lo que aceptan los servicios.
const MaxCallBytes = svc.MaxBodyBytes

// SandboxArg es el argumento con el que el programa corre como proceso del sandbox.
const SandboxArg = "sandbox"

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

// RunSandbox es el proceso del sandbox: lee un trabajo, corre el código y pide cada llamada a
// Botear al servicio que lo lanzó. No tiene red ni el token interno. Devuelve el código de salida.
func RunSandbox(in io.Reader, out io.Writer) int {
	reader := bufio.NewReaderSize(in, 64<<10)
	line, err := readLine(reader, MaxRequestBytes*2)
	if err != nil {
		return 2
	}
	var j job
	if json.Unmarshal(line, &j) != nil {
		return 2
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	limitMemory(j.Limits.MaxHeapBytes)
	// Si se pierde un mensaje, las respuestas siguientes no corresponderían a sus llamadas:
	// desde ahí, todas las llamadas fallan.
	broken := false
	text, failed := runCode(j, func(c call) (string, bool) {
		if broken {
			return "", false
		}
		// Un id o un nombre así no existe; se contesta acá para que el mensaje no crezca.
		if len(c.ID) > 64 {
			return string(encode(callResult{Status: 404, Code: "not_found", Message: "Not found: the id is not valid."})), true
		}
		if len(c.Name) > 64 {
			return string(encode(callResult{Status: 400, Code: "invalid", Message: "Unknown call."})), true
		}
		if len(c.Body) > MaxCallBytes {
			return string(encode(callResult{Status: 413, Code: "invalid", Message: "The data to send is too large."})), true
		}
		// Ya con el límite de los datos, el mensaje codificado entra siempre en MaxMessageBytes.
		if enc.Encode(fromSandbox{Call: &c}) != nil {
			broken = true
			return "", false
		}
		line, err := readLine(reader, MaxMessageBytes)
		if err != nil {
			broken = true
			return "", false
		}
		var reply toSandbox
		if json.Unmarshal(line, &reply) != nil || len(reply.Result) == 0 {
			broken = true
			return "", false
		}
		return string(reply.Result), true
	})
	if enc.Encode(fromSandbox{Done: &done{Text: text, Failed: failed}}) != nil {
		return 1
	}
	return 0
}

// runCode corre el código en goja.
func runCode(j job, botear func(call) (string, bool)) (string, bool) {
	limits := j.Limits
	vm := goja.New()
	vm.SetMaxCallStackSize(1024)
	out := &output{limit: limits.MaxOutputBytes}

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		deadline := time.NewTimer(limits.Timeout)
		defer deadline.Stop()
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-deadline.C:
				vm.Interrupt("timeout")
				return
			case <-tick.C:
				if limits.MaxHeapBytes > 0 && heapBytes() > limits.MaxHeapBytes*5/4 {
					vm.Interrupt("memory")
					return
				}
			}
		}
	}()

	_ = vm.Set("__log", func(s string) {
		out.write(s + "\n")
	})
	_ = vm.Set("__call", func(name, id, body string) string {
		result, ok := botear(call{Name: name, ID: id, Body: body})
		if !ok {
			panic(vm.NewGoError(errors.New("lost the connection with Botear")))
		}
		return result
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
	value, err := vm.RunScript("code.js", "(async function () {"+j.Code+"\n})()")
	if err != nil {
		return out.String() + describe(err, limits), true
	}
	promise, ok := value.Export().(*goja.Promise)
	if !ok {
		return out.String() + "Error: the code did not run.", true
	}
	switch promise.State() {
	case goja.PromiseStateRejected:
		return out.String() + "Error: " + errorText(promise.Result()), true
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
			return "Error: the code used too much memory and was stopped. Work with less data at a time."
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

func errorText(v goja.Value) string {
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
