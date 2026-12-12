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
