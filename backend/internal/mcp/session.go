package mcp

import (
	"context"
	"encoding/json"
	"kanban/internal/domain"
	"slices"
	"strings"
)

// session is the state of one HTTP request to /mcp: the authenticated user, the token to
// forward to the REST API, and a per-request cache of project bundles.
type session struct {
	b       Backend
	user    *domain.User
	auth    string // Authorization header value forwarded to internal requests
	ctx     context.Context
	base    string // public address of the request: links in results
	bundles map[string]*projectBundle
}

// methodHandler handles one JSON-RPC method; it returns either a result or an error.
type methodHandler func(s *session, params json.RawMessage) (any, *RPCError)

// methods is the JSON-RPC method table. Notifications (no id) are acknowledged without a
// response; unknown notifications are ignored, unknown requests get "method not found".
var methods = map[string]methodHandler{
	"initialize": handleInitialize,
	"ping":       func(*session, json.RawMessage) (any, *RPCError) { return map[string]any{}, nil },
	"tools/list": func(*session, json.RawMessage) (any, *RPCError) {
		return map[string]any{"tools": registry.descriptors()}, nil
	},
	"tools/call": handleToolsCall,
}

// handle executes one request; nil means "no response" (notification).
func (s *session) handle(req rpcRequest) *rpcResponse {
	reply := func(result any, err *RPCError) *rpcResponse {
		if req.isNotification() {
			return nil
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result, Error: err}
	}
	if req.JSONRPC != "2.0" {
		return reply(nil, rpcError(codeInvalidRequest, "invalid request"))
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		return nil // e.g. notifications/initialized, notifications/cancelled
	}
	h, ok := methods[req.Method]
	if !ok {
		return reply(nil, rpcError(codeMethodNotFound, "method not found: "+req.Method))
	}
	return reply(h(s, req.Params))
}

// handleInitialize negotiates the protocol version: the client's version if supported,
// otherwise the newest one we support.
func handleInitialize(s *session, params json.RawMessage) (any, *RPCError) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	v := ProtocolVersions[0]
	if slices.Contains(ProtocolVersions, p.ProtocolVersion) {
		v = p.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": v,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": "kanban", "title": s.b.AppName(), "version": serverVersion},
		"instructions":    instructions,
	}, nil
}

// handleToolsCall runs a tool. Protocol problems (bad params, unknown tool) are JSON-RPC
// errors; failures of the tool itself are returned in-band with isError=true.
func handleToolsCall(s *session, params json.RawMessage) (any, *RPCError) {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, rpcError(codeInvalidParams, "invalid params")
	}
	t, ok := registry.lookup(p.Name)
	if !ok {
		return nil, rpcError(codeInvalidParams, "unknown tool: "+p.Name)
	}
	if p.Arguments == nil {
		p.Arguments = map[string]any{}
	}
	result, err := t.Run(s, args(p.Arguments))
	if err != nil {
		return toolResult("Error: "+err.Error(), true), nil
	}
	if blocks, ok := result.(toolContent); ok {
		return map[string]any{"content": []map[string]any(blocks), "isError": false}, nil
	}
	text, _ := json.MarshalIndent(result, "", "  ")
	return toolResult(string(text), false), nil
}
