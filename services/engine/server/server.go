// Package server expone el motor por HTTP. No guarda estado: la conversación la guarda quien llama.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Mont-AR/botear/services/engine/flow"
)

const (
	// MaxBodyBytes es el tamaño máximo de un pedido: un flujo de hasta 1 MB y lo que guardó la conversación.
	MaxBodyBytes = 8 << 20
	// StepTimeout es lo máximo que tarda un paso con todas sus llamadas. Es menos de lo que espera
	// conversations: al vencer, el flujo sigue por la salida de error y el contacto recibe una respuesta.
	StepTimeout = 75 * time.Second
)

type validateRequest struct {
	Flow flow.Definition `json:"flow"`
}

type stepRequest struct {
	Flow  flow.Definition `json:"flow"`
	State flow.State      `json:"state"`
	Input string          `json:"input"`
	// APIMode elige cómo se hacen las llamadas a APIs: sample, empty o error las simulan;
	// live las hace de verdad con el servicio integrations, para la organización OrgID.
	APIMode string `json:"apiMode"`
	// AIMode elige cómo responden los pasos de IA: sample o error los simulan; live usa el
	// modelo de la conexión, con el servicio ai.
	AIMode string `json:"aiMode"`
	OrgID  string `json:"orgId"`
}

// New arma el manejador HTTP del servicio. Sin remote, el modo live no está disponible.
func New(remote *Remote) http.Handler {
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
		case "live":
			if remote == nil || remote.IntegrationsURL == "" || req.OrgID == "" {
				writeError(w, http.StatusBadRequest, "invalid_api_mode", "apiMode live needs orgId and the integrations service.")
				return
			}
			caller = liveCaller{remote: remote, orgID: req.OrgID}
		default:
			writeError(w, http.StatusBadRequest, "invalid_api_mode", "apiMode must be sample, empty, error or live.")
			return
		}
		var assistant flow.Assistant
		switch req.AIMode {
		case "", "sample":
			assistant = flow.SampleAssistant{}
		case "error":
			assistant = flow.ErrorAssistant{}
		case "live":
			if remote == nil || remote.AIURL == "" || req.OrgID == "" {
				writeError(w, http.StatusBadRequest, "invalid_ai_mode", "aiMode live needs orgId and the ai service.")
				return
			}
			assistant = liveAssistant{remote: remote, orgID: req.OrgID}
		default:
			writeError(w, http.StatusBadRequest, "invalid_ai_mode", "aiMode must be sample, error or live.")
			return
		}
		if req.Flow.SchemaVersion != 0 && req.Flow.SchemaVersion != flow.SchemaVersion {
			writeError(w, http.StatusUnprocessableEntity, "unsupported_version", "This flow uses an unsupported format version.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), StepTimeout)
		defer cancel()
		writeJSON(w, http.StatusOK, flow.Step(ctx, req.Flow, req.State, req.Input, caller, assistant))
	})
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.UseNumber() // un id largo no entra en un float64
	if err := dec.Decode(into); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "The request is over 8 MB.")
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
