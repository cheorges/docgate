// Package mcp serves tools over the Model Context Protocol's Streamable HTTP transport: JSON-RPC
// messages sent by POST to one address, answered with plain JSON, without sessions or streams.
// It speaks protocol version 2025-11-25 and accepts 2025-06-18; clients that try a newer
// version first get "method not found" and fall back.
package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
)

// LatestVersion is the protocol version the server answers with unless the client asks for
// another one it supports.
const LatestVersion = "2025-11-25"

var supportedVersions = []string{LatestVersion, "2025-06-18"}

const maxRequestBytes = 1 << 20

// JSON-RPC error codes.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

// ErrSignInRequired is returned by a tool that needs a signed-in caller. The handler answers
// with HTTP 401 and the challenge from Handler.Challenge, so the client offers its sign-in.
var ErrSignInRequired = errors.New("sign-in required")

// Tool is one tool the server offers.
type Tool struct {
	Name        string
	Description string
	// InputSchema is the JSON Schema of the arguments.
	InputSchema map[string]any
	// Call runs the tool. A returned error other than ErrSignInRequired is reported to the
	// model as a failed tool call, with the error's text.
	Call func(r *http.Request, args json.RawMessage) (string, error)
}

// Handler answers MCP requests at one address.
type Handler struct {
	Name    string
	Version string
	// Origin is the only Origin header a request may carry, e.g. "https://docs.example.org".
	// Browsers send one; MCP clients do not. Others are refused against DNS rebinding.
	Origin string
	// Instructions returns the text that tells the model what this server is.
	Instructions func(r *http.Request) string
	// Tools returns the tools the request's caller may use.
	Tools func(r *http.Request) []Tool
	// Challenge writes the WWW-Authenticate header of a 401 for the request; nil means sign-in
	// is not offered, and ErrSignInRequired becomes a failed tool call.
	Challenge func(w http.ResponseWriter, r *http.Request)
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolResult struct {
	Content []textContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" && origin != h.Origin {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "this MCP server answers POST only", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return
	}
	var req request
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{codeParseError, "parse error"}})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		writeJSON(w, response{JSONRPC: "2.0", ID: idOrNull(req.ID), Error: &rpcError{codeInvalidRequest, "invalid request"}})
		return
	}
	if len(req.ID) == 0 {
		// A notification needs no answer.
		w.WriteHeader(http.StatusAccepted)
		return
	}

	result, rerr := h.dispatch(w, r, req)
	if errors.Is(rerr, errChallengeWritten) {
		return
	}
	resp := response{JSONRPC: "2.0", ID: req.ID}
	if rerr != nil {
		var e *rpcError
		if !errors.As(rerr, &e) {
			e = &rpcError{codeInvalidParams, rerr.Error()}
		}
		resp.Error = e
	} else {
		resp.Result = result
	}
	writeJSON(w, resp)
}

func (e *rpcError) Error() string { return e.Message }

var errChallengeWritten = errors.New("challenge written")

func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request, req request) (any, error) {
	switch req.Method {
	case "initialize":
		return h.initialize(r, req.Params)
	case "ping":
		return struct{}{}, nil
	case "tools/list":
		return h.listTools(r), nil
	case "tools/call":
		return h.callTool(w, r, req.Params)
	default:
		return nil, &rpcError{codeMethodNotFound, "method not found: " + req.Method}
	}
}

func (h *Handler) initialize(r *http.Request, params json.RawMessage) (any, error) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &rpcError{codeInvalidParams, "invalid initialize parameters"}
		}
	}
	version := LatestVersion
	if slices.Contains(supportedVersions, p.ProtocolVersion) {
		version = p.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": h.Name, "version": h.Version},
		"instructions":    h.Instructions(r),
	}, nil
}

func (h *Handler) listTools(r *http.Request) any {
	type toolInfo struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		InputSchema map[string]any `json:"inputSchema"`
	}
	tools := []toolInfo{}
	for _, t := range h.Tools(r) {
		tools = append(tools, toolInfo{t.Name, t.Description, t.InputSchema})
	}
	return map[string]any{"tools": tools}
}

func (h *Handler) callTool(w http.ResponseWriter, r *http.Request, params json.RawMessage) (any, error) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{codeInvalidParams, "invalid tools/call parameters"}
	}
	tools := h.Tools(r)
	i := slices.IndexFunc(tools, func(t Tool) bool { return t.Name == p.Name })
	if i < 0 {
		return nil, &rpcError{codeInvalidParams, fmt.Sprintf("unknown tool %q", p.Name)}
	}
	args := p.Arguments
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	text, err := tools[i].Call(r, args)
	if errors.Is(err, ErrSignInRequired) && h.Challenge != nil {
		h.Challenge(w, r)
		http.Error(w, "sign-in required", http.StatusUnauthorized)
		return nil, errChallengeWritten
	}
	if err != nil {
		return toolResult{Content: []textContent{{"text", err.Error()}}, IsError: true}, nil
	}
	return toolResult{Content: []textContent{{"text", text}}}, nil
}

func idOrNull(id json.RawMessage) json.RawMessage {
	if len(id) == 0 {
		return json.RawMessage("null")
	}
	return id
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v) // the status is sent; a failed write has no one left to tell
}
