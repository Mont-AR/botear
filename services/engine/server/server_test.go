package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const flowJSON = `{"schemaVersion":1,"start":"inicio","nodes":{
  "inicio":{"message":"Hola","options":[{"label":"Horarios","next":"horarios"}],"position":{"x":0,"y":0}},
  "horarios":{"message":"De 9 a 18","options":[],"position":{"x":0,"y":0}}}}`

func post(t *testing.T, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	New(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestHealthz(t *testing.T) {
	rec := httptest.NewRecorder()
	New(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestValidate(t *testing.T) {
	rec, out := post(t, "/v1/flows/validate", `{"flow":`+flowJSON+`}`)
	if rec.Code != http.StatusOK || len(out["issues"].([]any)) != 0 {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	_, out = post(t, "/v1/flows/validate", `{"flow":{"start":"x","nodes":{}}}`)
	if len(out["issues"].([]any)) != 1 {
		t.Fatalf("got %v", out)
	}
}

func TestStepRunsTheFlow(t *testing.T) {
	_, first := post(t, "/v1/flows/step", `{"flow":`+flowJSON+`,"state":{"nodeId":null},"input":"hola"}`)
	state, _ := json.Marshal(first["state"])
	rec, second := post(t, "/v1/flows/step", `{"flow":`+flowJSON+`,"state":`+string(state)+`,"input":"1"}`)
	if rec.Code != http.StatusOK || second["replies"].([]any)[0] != "De 9 a 18" {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestStepRejectsBadInput(t *testing.T) {
	cases := map[string]int{
		`{"flow":` + flowJSON + `,"apiMode":"live"}`:          http.StatusBadRequest,
		`{"flow":{"schemaVersion":9,"start":"a","nodes":{}}}`: http.StatusUnprocessableEntity,
		`no es json`: http.StatusBadRequest,
		`{"input":"` + strings.Repeat("x", MaxBodyBytes) + `"}`: http.StatusRequestEntityTooLarge,
	}
	for body, want := range cases {
		if rec, _ := post(t, "/v1/flows/step", body); rec.Code != want {
			t.Errorf("want %d, got %d for %.40s", want, rec.Code, body)
		}
	}
}
