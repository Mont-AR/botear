package svc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckURL(t *testing.T) {
	cloud := Outbound{AllowLocal: false}
	local := Outbound{AllowLocal: true}
	cases := []struct {
		url          string
		cloud, local bool
	}{
		{"https://api.example.com/v1", true, true},
		{"http://api.example.com", false, true},
		{"http://host.docker.internal:1234/v1", false, true},
		{"http://192.168.1.10:8000", false, true},
		{"https://127.0.0.1", false, false},
		{"http://localhost:1234", false, false},
		{"http://169.254.169.254/latest", false, false},
		{"https://user:pass@api.example.com", false, false},
		{"https://api.example.com/?key=1", false, false},
		{"ftp://api.example.com", false, false},
	}
	for _, c := range cases {
		if got := cloud.CheckURL(c.url) == ""; got != c.cloud {
			t.Errorf("cloud %s: %v", c.url, got)
		}
		if got := local.CheckURL(c.url) == ""; got != c.local {
			t.Errorf("local %s: %v", c.url, got)
		}
	}
}

func TestOutboundBloqueaLoopbackAlConectar(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) }))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	_, _, err := Outbound{AllowLocal: true}.Do(context.Background(), req)
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("esperaba ErrBlockedAddress, got %v", err)
	}
}
