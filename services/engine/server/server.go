// Package server expone el motor por HTTP. No guarda estado: la conversación la guarda quien llama.
package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Mont-AR/botear/services/engine/flow"
)

// MaxBodyBytes es el tamaño máximo de un pedido.
const MaxBodyBytes = 1 << 20

type validateRequest struct {
	Flow flow.Definition `json:"flow"`
}

type stepRequest struct {
	Flow  flow.Definition `json:"flow"`
	State flow.State      `json:"state"`
	Input string          `json:"input"`
	// APIMode elige cómo se simulan las llamadas a APIs: sample, empty o error.
	APIMode string `json:"apiMode"`
}

// New arma el manejador HTTP del servicio.
func New() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "schemaVersion": flow.SchemaVersion})
	})
	mux.HandleFunc("POST /v1/flows/validate", func(w http.ResponseWriter, r *http.Request) {
		var req validateRequest
		if !decode(w, r, &req) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"issues": flow.Validate(req.Flow)})
	})
	mux.HandleFunc("POST /v1/flows/step", func(w http.ResponseWriter, r *http.Request) {
		var req stepRequest
		if !decode(w, r, &req) {
			return
		}
		var caller flow.Caller
		switch req.APIMode {
		case "", "sample":
			caller = flow.SampleCaller{}
		case "empty":
			caller = flow.EmptyCaller{}
		case "error":
			caller = flow.ErrorCaller{}
		default:
			writeError(w, http.StatusBadRequest, "invalid_api_mode", "apiMode must be sample, empty or error.")
			return
		}
		if req.Flow.SchemaVersion != 0 && req.Flow.SchemaVersion != flow.SchemaVersion {
			writeError(w, http.StatusUnprocessableEntity, "unsupported_version", "This flow uses an unsupported format version.")
			return
		}
		writeJSON(w, http.StatusOK, flow.Step(r.Context(), req.Flow, req.State, req.Input, caller))
	})
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "The request is over 1 MB.")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_json", "The request body is not valid JSON.")
		}
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
