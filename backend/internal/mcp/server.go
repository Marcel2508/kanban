package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Backend is what the MCP server needs from the application.
type Backend interface {
	// AuthenticateToken resolves a personal API token; nil means invalid/expired/inactive.
	AuthenticateToken(token string) (*domain.User, error)
	// APIHandler is the full REST router; tool calls are dispatched to it in-process.
	APIHandler() http.Handler
	AppName() string
	// RequestURL is the public address r came in on (links in tool results point there).
	RequestURL(r *http.Request) string
	// PublicURLs are all public addresses of the board (allowed browser origins).
	PublicURLs() []string
}

// Server is the MCP endpoint (http.Handler for POST /mcp).
type Server struct{ b Backend }

// New returns an MCP server backed by b.
func New(b Backend) *Server { return &Server{b: b} }

// ServeHTTP handles POST /mcp: a single JSON-RPC request, a notification (202) or a batch.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		// No server-initiated SSE stream is offered (allowed by the Streamable HTTP transport).
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// DNS-rebinding protection: browsers send Origin; it must be one of our addresses.
	if o := r.Header.Get("Origin"); o != "" && !slices.ContainsFunc(s.b.PublicURLs(), func(u string) bool { return sameOrigin(o, u) }) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	token := bearerToken(r)
	u, err := s.authenticate(token)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if u == nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="kanban", error="invalid_token"`)
		httpx.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized", "message": "send Authorization: Bearer <API token> (create one in your profile)"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		http.Error(w, "read error", http.StatusBadRequest)
		return
	}
	sess := &session{b: s.b, user: u, auth: "Bearer " + token, ctx: r.Context(), base: s.b.RequestURL(r)}
	status, out := handleBody(sess, bytes.TrimSpace(body))
	if out == nil {
		w.WriteHeader(status)
		return
	}
	httpx.WriteJSON(w, status, out)
}

// authenticate resolves the bearer token; a missing token yields (nil, nil).
func (s *Server) authenticate(token string) (*domain.User, error) {
	if token == "" {
		return nil, nil
	}
	return s.b.AuthenticateToken(token)
}

// handleBody dispatches a request body (single request or batch) and returns the HTTP
// status and the JSON payload; a nil payload means "202 Accepted, no body" (notifications).
func handleBody(sess *session, body []byte) (int, any) {
	if len(body) > 0 && body[0] == '[' {
		var reqs []rpcRequest
		if err := json.Unmarshal(body, &reqs); err != nil {
			return http.StatusOK, errorResponse(codeParseError, "parse error")
		}
		if len(reqs) > maxBatch {
			return http.StatusOK, errorResponse(codeInvalidRequest, fmt.Sprintf("batch too large (max %d)", maxBatch))
		}
		var out []rpcResponse
		for _, req := range reqs {
			if resp := sess.handle(req); resp != nil {
				out = append(out, *resp)
			}
		}
		if len(out) == 0 {
			return http.StatusAccepted, nil
		}
		return http.StatusOK, out
	}
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return http.StatusOK, errorResponse(codeParseError, "parse error")
	}
	resp := sess.handle(req)
	if resp == nil {
		return http.StatusAccepted, nil
	}
	return http.StatusOK, resp
}

// sameOrigin reports whether origin has the same scheme and host as a public address.
func sameOrigin(origin, publicURL string) bool {
	o, err1 := url.Parse(origin)
	a, err2 := url.Parse(publicURL)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(o.Scheme, a.Scheme) && strings.EqualFold(o.Host, a.Host)
}

// bearerToken extracts the token from an "Authorization: Bearer …" header.
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}
