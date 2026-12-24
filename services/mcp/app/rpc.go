package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"

	"github.com/Mont-AR/botear/pkg/svc"
)

// ProtocolVersions son las versiones de MCP que entiende el servidor, la más nueva primero.
var ProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// ServerVersion es la versión de este servidor MCP.
const ServerVersion = "1.0.0"

// Códigos de error de JSON-RPC.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func reply(w http.ResponseWriter, status int, id json.RawMessage, result any, err *rpcError) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	svc.JSON(w, status, rpcResponse{JSONRPC: "2.0", ID: id, Result: result, Error: err})
}

// mcp atiende un mensaje JSON-RPC por pedido, sin sesión, y contesta con JSON (sin SSE).
func (a *App) mcp(w http.ResponseWriter, r *http.Request, id svc.Identity) {
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !slices.Contains(ProtocolVersions, v) {
		reply(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeInvalidRequest, Message: "Unsupported MCP protocol version."})
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxRequestBytes))
	if err != nil {
		reply(w, http.StatusRequestEntityTooLarge, nil, nil, &rpcError{Code: codeInvalidRequest, Message: "The message is larger than 1 MB."})
		return
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		reply(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeInvalidRequest, Message: "Batches are not supported. Send one message per request."})
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		reply(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeParse, Message: "The message is not valid JSON."})
		return
	}
	if req.JSONRPC != "2.0" {
		reply(w, http.StatusBadRequest, req.ID, nil, &rpcError{Code: codeInvalidRequest, Message: "The message must be JSON-RPC 2.0."})
		return
	}
	// Notificaciones y respuestas no llevan respuesta.
	if len(req.ID) == 0 || bytes.Equal(req.ID, []byte("null")) || req.Method == "" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := ProtocolVersions[0]
		if slices.Contains(ProtocolVersions, params.ProtocolVersion) {
			version = params.ProtocolVersion
		}
		reply(w, http.StatusOK, req.ID, map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "botear", "title": "Botear", "version": ServerVersion},
			"instructions":    instructions,
		}, nil)
	case "ping":
		reply(w, http.StatusOK, req.ID, map[string]any{}, nil)
	case "tools/list":
		reply(w, http.StatusOK, req.ID, map[string]any{"tools": tools}, nil)
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			reply(w, http.StatusOK, req.ID, nil, &rpcError{Code: codeInvalidParams, Message: "The tool call is not valid."})
			return
		}
		result, ok := a.callTool(r, id, params.Name, params.Arguments)
		if !ok {
			reply(w, http.StatusOK, req.ID, nil, &rpcError{Code: codeInvalidParams, Message: "Unknown tool: " + params.Name})
			return
		}
		reply(w, http.StatusOK, req.ID, result, nil)
	default:
		reply(w, http.StatusOK, req.ID, nil, &rpcError{Code: codeMethodNotFound, Message: "Method not found: " + req.Method})
	}
}
