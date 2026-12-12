package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStockPideLaClave(t *testing.T) {
	srv := httptest.NewServer(Handler("k1"))
	defer srv.Close()
	res, err := http.Get(srv.URL + "/stock")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("sin clave: %d", res.StatusCode)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/stock", nil)
	req.Header.Set("Authorization", "Bearer k1")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "Mate de calabaza") {
		t.Fatalf("con clave: %d %s", res.StatusCode, body)
	}
	res, err = http.Get(srv.URL + "/test/calls")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Count(string(body), "/stock") != 2 || strings.Contains(string(body), "k1") {
		t.Fatalf("llamadas: %s", body)
	}
}

func post(t *testing.T, url string, headers map[string]string, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

func TestModelosSimulados(t *testing.T) {
	srv := httptest.NewServer(Handler("k1"))
	defer srv.Close()
	claude := `{"model":"claude-opus-5-5","max_tokens":100,"system":"s","messages":[{"role":"user","content":"Reply with: Connection OK."}]}`
	if status, _ := post(t, srv.URL+"/anthropic/v1/messages", map[string]string{"x-api-key": "otra", "anthropic-version": "2026-10-21"}, claude); status != 401 {
		t.Fatalf("Claude sin clave: %d", status)
	}
	status, body := post(t, srv.URL+"/anthropic/v1/messages", map[string]string{"x-api-key": "k1", "anthropic-version": "2026-10-21"}, claude)
	if status != 200 || !strings.Contains(body, `"text":"Connection OK."`) {
		t.Fatalf("Claude: %d %s", status, body)
	}
	openai := `{"model":"gpt","messages":[{"role":"system","content":"sistema"},{"role":"user","content":"hola"}]}`
	if status, _ := post(t, srv.URL+"/openai/v1/chat/completions", nil, openai); status != 401 {
		t.Fatalf("OpenAI sin clave: %d", status)
	}
	status, body = post(t, srv.URL+"/openai/v1/chat/completions", map[string]string{"Authorization": "Bearer k1"}, openai)
	if status != 200 || !strings.Contains(body, "Respuesta de prueba a: hola") {
		t.Fatalf("OpenAI: %d %s", status, body)
	}
	res, err := http.Get(srv.URL + "/test/calls")
	if err != nil {
		t.Fatal(err)
	}
	calls, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(calls), `"system":"sistema"`) || strings.Contains(string(calls), "k1") {
		t.Fatalf("llamadas: %s", calls)
	}
}

func TestRespuestasDelModelo(t *testing.T) {
	msg := func(text string) []chatMessage { return []chatMessage{{Role: "user", Content: text}} }
	paso := "Datos\n<business_information>\nAbrimos de 9 a 18.\nOtra línea\n</business_information>\nIf ... OPTION 1"
	cases := map[string]chatRequest{
		"OPTION 1": {System: paso, Messages: msg("Quiero hablar con un asesor")},
		"Según la información del negocio: Abrimos de 9 a 18.": {System: paso, Messages: msg("¿Horario?")},
		"Respuesta de prueba a: hola":                          {System: "s", Messages: msg("hola")},
	}
	for want, in := range cases {
		if got := answer(in); got != want {
			t.Errorf("%q: %q", want, got)
		}
	}
}
