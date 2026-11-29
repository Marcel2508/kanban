package mcp

import "encoding/json"

// JSON-RPC 2.0 error codes used by the server.
const (
	codeParseError     = -32700 // invalid JSON
	codeInvalidRequest = -32600 // not a valid request object (or batch too large)
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602 // malformed params or unknown tool
)

// rpcRequest is a JSON-RPC 2.0 request or notification (notifications carry no id).
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// isNotification reports whether the request expects no response.
func (r rpcRequest) isNotification() bool {
	return len(r.ID) == 0 || string(r.ID) == "null"
}

// RPCError is a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func rpcError(code int, msg string) *RPCError { return &RPCError{Code: code, Message: msg} }

// rpcResponse is a JSON-RPC 2.0 response (exactly one of Result or Error is set).
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// errorResponse is a response without a request id (parse errors, oversized batches).
func errorResponse(code int, msg string) rpcResponse {
	return rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: rpcError(code, msg)}
}

// toolResult is the MCP tools/call result: tool failures are reported in-band with
// isError=true (so the model can read and react to them), not as JSON-RPC errors.
func toolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

// toolContent is a tool result made of several content blocks (e.g. text plus an image);
// tools return it instead of a JSON-able value when they need non-text content.
type toolContent []map[string]any
