package svc

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Casos de la revisión adversaria de todo el proyecto.

func TestLasLlamadasSalientesNoDejanConexionesAbiertas(t *testing.T) {
	var abiertas atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{}") }))
	srv.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		switch st {
		case http.StateNew:
			abiertas.Add(1)
		case http.StateClosed:
			abiertas.Add(-1)
		}
	}
	srv.Start()
	defer srv.CloseClientConnections()
	for range 100 {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		if _, _, err := (Outbound{AllowLocal: true, AllowLoopback: true}).Do(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if n := abiertas.Load(); n > 20 {
		t.Errorf("quedaron %d conexiones abiertas después de 100 llamadas seguidas", n)
	}
}

func TestMetadatosDeOtrasNubes(t *testing.T) {
	for _, c := range []struct {
		url   string
		local bool
	}{
		{"https://192.0.0.192/", false}, {"https://[64:ff9b::a9fe:a9fe]/", false}, {"https://168.63.129.16/", false},
		{"http://100.100.100.200/", true}, {"http://[fd00:ec2::254]/", true},
	} {
		if (Outbound{AllowLocal: c.local}).CheckURL(c.url) == "" {
			t.Errorf("se acepta %s (local: %v)", c.url, c.local)
		}
	}
}

func TestApagarEsperaALosPedidosEnCurso(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	var terminado atomic.Bool
	entro, salio := make(chan struct{}), make(chan bool, 1)
	go func() {
		Serve("prueba", addr, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			close(entro)
			time.Sleep(time.Second)
			terminado.Store(true)
		}))
		salio <- terminado.Load()
	}()
	go func() {
		for range 50 {
			if res, err := http.Get("http://" + addr); err == nil {
				res.Body.Close()
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	<-entro
	_ = syscall.Kill(syscall.Getpid(), syscall.SIGTERM)
	if !<-salio {
		t.Error("el servicio terminó con un pedido a medio atender")
	}
}

func TestDecodeSinCaracterNulo(t *testing.T) {
	for in, want := range map[string]string{`"a\u0000b"`: "ab", `"\\u0000"`: `\u0000`, `"\\\u0000x"`: `\x`, `"\n"`: "\n"} {
		var got string
		r := httptest.NewRequest("POST", "/", strings.NewReader(in))
		if !Decode(httptest.NewRecorder(), r, &got) || got != want {
			t.Errorf("%s: %q, quería %q", in, got, want)
		}
	}
}
