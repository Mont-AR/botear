package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Mont-AR/botear/pkg/svc"
)

// route es una llamada que el código puede hacer. La ruta la arma el servidor, nunca el código.
type route struct {
	service, method, path string
	// withID dice que la ruta lleva un id en lugar de {id}.
	withID bool
}

var routes = map[string]route{
	"flows.list":               {"flows", http.MethodGet, "/v1/flows", false},
	"flows.get":                {"flows", http.MethodGet, "/v1/flows/{id}", true},
	"flows.create":             {"flows", http.MethodPost, "/v1/flows", false},
	"flows.save":               {"flows", http.MethodPut, "/v1/flows/{id}", true},
	"flows.delete":             {"flows", http.MethodDelete, "/v1/flows/{id}", true},
	"flows.duplicate":          {"flows", http.MethodPost, "/v1/flows/{id}/duplicate", true},
	"flows.validate":           {"flows", http.MethodPost, "/v1/flows/validate", false},
	"flows.simulate":           {"flows", http.MethodPost, "/v1/flows/simulate", false},
	"flows.import":             {"flows", http.MethodPost, "/v1/flows/import", false},
	"bots.list":                {"bots", http.MethodGet, "/v1/bots", false},
	"bots.get":                 {"bots", http.MethodGet, "/v1/bots/{id}", true},
	"bots.create":              {"bots", http.MethodPost, "/v1/bots", false},
	"bots.update":              {"bots", http.MethodPut, "/v1/bots/{id}", true},
	"bots.status":              {"bots", http.MethodPut, "/v1/bots/{id}/status", true},
	"bots.delete":              {"bots", http.MethodDelete, "/v1/bots/{id}", true},
	"services.list":            {"bots", http.MethodGet, "/v1/services", false},
	"apiConnections.list":      {"integrations", http.MethodGet, "/v1/api-connections", false},
	"apiConnections.endpoints": {"integrations", http.MethodPut, "/v1/api-connections/{id}/endpoints", true},
	"aiConnections.list":       {"ai", http.MethodGet, "/v1/ai-connections", false},
	"conversations.list":       {"conversations", http.MethodGet, "/v1/conversations", false},
}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// MaxMessageBytes es lo más largo que puede mandar el proceso del sandbox en un mensaje.
const MaxMessageBytes = 8 << 20

// killGrace es lo que se espera después del límite de tiempo, para que el sandbox se corte
// solo y devuelva lo que escribió, antes de matarlo.
const killGrace = 2 * time.Second

// Mensajes entre el servicio y el proceso del sandbox, uno por línea, en JSON.
type (
	job struct {
		Code   string `json:"code"`
		Limits Limits `json:"limits"`
	}
	call struct {
		Name string `json:"name"`
		ID   string `json:"id"`
		Body string `json:"body"`
	}
	done struct {
		Text   string `json:"text"`
		Failed bool   `json:"failed"`
	}
	fromSandbox struct {
		Call *call `json:"call,omitempty"`
		Done *done `json:"done,omitempty"`
	}
	toSandbox struct {
		Result json.RawMessage `json:"result"`
	}
)

// callResult es lo que recibe el preludio de cada llamada.
type callResult struct {
	OK      bool            `json:"ok"`
	Data    json.RawMessage `json:"data,omitempty"`
	Status  int             `json:"status,omitempty"`
	Code    string          `json:"code,omitempty"`
	Message string          `json:"message,omitempty"`
}

// encode codifica sin escapar <, > ni &, así el tamaño no crece al pasar por el sandbox.
func encode(v callResult) json.RawMessage {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// tooLarge es la respuesta cuando lo que devuelve Botear no entra en un mensaje al sandbox.
var tooLarge = encode(callResult{Status: 413, Code: svc.CodeInvalid, Message: "Botear's answer was too large to pass to the code. Ask for less data at a time."})

// sandboxCommand es el proceso que corre el código: este mismo programa con el argumento sandbox.
func sandboxCommand() []string {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	return []string{exe, SandboxArg}
}

// readLine lee un mensaje sin pasar de max bytes.
func readLine(r *bufio.Reader, max int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > max {
			return nil, errors.New("message too large")
		}
		if err == nil {
			return line, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

// run corre el código en un proceso aparte, sin red, archivos ni el token interno. Si se pasa
// del tiempo o de la memoria se mata el proceso, y no afecta a las otras corridas.
// Devuelve lo que escribió el código y si terminó con error.
func (a *App) run(parent context.Context, id svc.Identity, code string) (string, bool) {
	limits := a.Limits
	// La espera cubre el lugar de la organización y el general.
	wait := time.NewTimer(limits.QueueWait)
	defer wait.Stop()
	switch a.takeOrgRun(parent, id.OrgID, wait.C) {
	case orgFull:
		return fmt.Sprintf("Your organization already has %d runs going and %d waiting. Wait for one to finish and try again.", limits.PerOrg, limits.PerOrg), true
	case orgTimeout:
		if parent.Err() != nil {
			return "The request was cancelled.", true
		}
		return fmt.Sprintf("Your organization already has %d runs going. Wait for one to finish and try again.", limits.PerOrg), true
	}
	defer a.releaseOrgRun(id.OrgID)
	if parent.Err() != nil {
		return "The request was cancelled.", true
	}
	// Primero sin esperar: si hay lugar, no importa que el tiempo de espera ya se haya ido.
	select {
	case a.slots <- struct{}{}:
	default:
		select {
		case a.slots <- struct{}{}:
		case <-wait.C:
			return "Botear is busy running other code. Try again in a moment.", true
		case <-parent.Done():
			return "The request was cancelled.", true
		}
	}
	wait.Stop()
	defer func() { <-a.slots }()
	// Las llamadas a Botear usan el tiempo de la corrida; el proceso tiene un poco más para cortarse solo.
	runCtx, cancelRun := context.WithTimeout(parent, limits.Timeout)
	defer cancelRun()
	procCtx, cancelProc := context.WithTimeout(parent, limits.Timeout+killGrace)
	defer cancelProc()

	cmd := exec.CommandContext(procCtx, a.Sandbox[0], a.Sandbox[1:]...)
	// Ni el token interno ni otra variable: el código no tiene nada que sacar del entorno.
	cmd.Env = append([]string{"GOMEMLIMIT=" + strconv.FormatUint(limits.MaxHeapBytes, 10)}, a.SandboxEnv...)
	// Lo que escribe el proceso al caerse dice si fue por memoria.
	stderr := &headBuffer{max: 4 << 10}
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "Botear could not run the code. Try again in a moment.", true
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "Botear could not run the code. Try again in a moment.", true
	}
	if err := cmd.Start(); err != nil {
		return "Botear could not run the code. Try again in a moment.", true
	}
	// Al terminar, de cualquier forma, el proceso se cierra y se espera, así no queda colgado.
	waited := false
	stop := func() {
		_ = stdin.Close()
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			waited = true
		}
	}
	defer stop()

	enc := json.NewEncoder(stdin)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(job{Code: code, Limits: limits}); err != nil {
		return "Botear could not run the code. Try again in a moment.", true
	}
	reader := bufio.NewReaderSize(stdout, 64<<10)
	calls := 0
	for {
		line, err := readLine(reader, MaxMessageBytes)
		if err != nil {
			break
		}
		var msg fromSandbox
		if json.Unmarshal(line, &msg) != nil {
			break
		}
		if msg.Done != nil {
			// Ya terminó: se espera a que salga solo.
			_ = stdin.Close()
			_ = cmd.Wait()
			waited = true
			return msg.Done.Text, msg.Done.Failed
		}
		if msg.Call == nil {
			break
		}
		calls++
		if err := enc.Encode(toSandbox{Result: a.call(runCtx, id, *msg.Call, calls)}); err != nil {
			break
		}
	}
	// Si el proceso ya salió (lo cortó la memoria o el sistema), no lo mató este servicio.
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	killed := false
	select {
	case <-exited:
	case <-time.After(200 * time.Millisecond):
		killed = true
		_ = cmd.Process.Kill()
		<-exited
	}
	waited = true
	// Un SIGKILL que no mandó este servicio es del sistema, por falta de memoria.
	byKernel := false
	if ps := cmd.ProcessState; ps != nil && !killed {
		if status, ok := ps.Sys().(syscall.WaitStatus); ok {
			byKernel = status.Signaled() && status.Signal() == syscall.SIGKILL
		}
	}
	switch {
	case parent.Err() != nil:
		return "The request was cancelled.", true
	case procCtx.Err() != nil:
		return fmt.Sprintf("Error: the code ran for more than %d seconds and was stopped.", int(limits.Timeout.Seconds())), true
	case stderr.outOfMemory() || byKernel:
		return "Error: the code used too much memory and was stopped. Work with less data at a time.", true
	}
	return "Error: the code stopped unexpectedly. Try again, with less data at a time.", true
}

// outOfMemoryText es lo que escriben Go y el detector de carreras al quedarse sin memoria.
var outOfMemoryText = regexp.MustCompile(`out of memory|cannot allocate memory|failed to allocate|errno=12\b`)

// headBuffer guarda el principio de lo que escribe el proceso.
type headBuffer struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (h *headBuffer) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if room := h.max - len(h.b); room > 0 {
		h.b = append(h.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (h *headBuffer) outOfMemory() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return outOfMemoryText.Match(h.b)
}

// orgSlots son los lugares de una organización; users cuenta quién los usa o espera.
type orgSlots struct {
	slots chan struct{}
	users int
}

// Resultados de takeOrgRun.
const (
	orgTaken = iota
	orgFull
	orgTimeout
)

// takeOrgRun espera un lugar de la organización hasta que llegue wait o se cancele el pedido.
func (a *App) takeOrgRun(ctx context.Context, org string, wait <-chan time.Time) int {
	a.orgMu.Lock()
	o := a.orgRuns[org]
	if o == nil {
		o = &orgSlots{slots: make(chan struct{}, a.Limits.PerOrg)}
		a.orgRuns[org] = o
	}
	// Además de las que corren, pueden esperar otras tantas; más que eso se rechaza enseguida.
	if o.users >= 2*a.Limits.PerOrg {
		a.orgMu.Unlock()
		return orgFull
	}
	o.users++
	a.orgMu.Unlock()
	select {
	case o.slots <- struct{}{}:
		return orgTaken
	case <-wait:
	case <-ctx.Done():
	}
	a.leaveOrg(org, o)
	return orgTimeout
}

func (a *App) releaseOrgRun(org string) {
	a.orgMu.Lock()
	o := a.orgRuns[org]
	a.orgMu.Unlock()
	<-o.slots
	a.leaveOrg(org, o)
}

func (a *App) leaveOrg(org string, o *orgSlots) {
	a.orgMu.Lock()
	defer a.orgMu.Unlock()
	if o.users--; o.users == 0 {
		delete(a.orgRuns, org)
	}
}

// call hace una llamada del código, solo si está en la lista.
func (a *App) call(ctx context.Context, id svc.Identity, c call, n int) json.RawMessage {
	rt, ok := routes[c.Name]
	if !ok {
		return encode(callResult{Status: 400, Code: svc.CodeInvalid, Message: "Unknown call."})
	}
	if n > a.Limits.MaxCalls {
		return encode(callResult{Status: 429, Code: "limit", Message: fmt.Sprintf("This run made more than %d calls to Botear. Split the work into smaller runs.", a.Limits.MaxCalls)})
	}
	path := rt.path
	if rt.withID {
		if !validID.MatchString(c.ID) {
			return encode(callResult{Status: 404, Code: svc.CodeNotFound, Message: "Not found: the id is not valid."})
		}
		path = strings.Replace(path, "{id}", url.PathEscape(c.ID), 1)
	}
	var payload any
	if c.Body != "" {
		if !json.Valid([]byte(c.Body)) {
			return encode(callResult{Status: 400, Code: svc.CodeInvalid, Message: "The data to send is not valid JSON."})
		}
		payload = svc.RawJSON(c.Body)
	}
	var data json.RawMessage
	err := a.clients[rt.service].Do(ctx, rt.method, path, &id, payload, &data)
	var callErr *svc.CallError
	switch {
	case err == nil:
		if len(bytes.TrimSpace(data)) == 0 {
			data = json.RawMessage("null")
		}
		result := encode(callResult{OK: true, Data: data})
		if len(result) > MaxMessageBytes-1024 {
			return tooLarge
		}
		return result
	case ctx.Err() != nil:
		return encode(callResult{Status: 504, Code: "timeout", Message: "The run took too long."})
	case errors.As(err, &callErr):
		return encode(callResult{Status: callErr.Status, Code: callErr.Code, Message: callErr.Message})
	default:
		return encode(callResult{Status: 502, Code: svc.CodeUnavailable, Message: "A Botear service didn't answer. Try again in a moment."})
	}
}
