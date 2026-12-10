package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

func TestHealthzOK(t *testing.T) {
	var buf bytes.Buffer
	h := New(slog.New(slog.NewJSONHandler(&buf, nil)), fakeDB{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set(CorrelationHeader, "abc123")
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("código %d", rec.Code)
	}
	if got := rec.Header().Get(CorrelationHeader); got != "abc123" {
		t.Fatalf("id de correlación %q", got)
	}
	if !strings.Contains(buf.String(), `"correlation_id":"abc123"`) {
		t.Fatalf("el registro no lleva el id: %s", buf.String())
	}
}

func TestHealthzGeneraIDYFallaSinBase(t *testing.T) {
	h := New(slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), fakeDB{err: errors.New("caída")})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("código %d", rec.Code)
	}
	if rec.Header().Get(CorrelationHeader) == "" {
		t.Fatal("falta id de correlación generado")
	}
}
