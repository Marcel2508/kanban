package app

import (
	"kanban/internal/domain"
	"net/http"
)

// mcpBackend adapts the App to mcp.Backend: MCP tool calls are dispatched in-process
// through the full router, authenticated with the caller's API token.
type mcpBackend struct{ a *App }

// AuthenticateToken implements mcp.Backend.
func (m mcpBackend) AuthenticateToken(token string) (*domain.User, error) {
	return m.a.auth.TokenUser(token)
}

// APIHandler implements mcp.Backend.
func (m mcpBackend) APIHandler() http.Handler { return m.a.internalHandler() }

// AppName implements mcp.Backend.
func (m mcpBackend) AppName() string { return m.a.settings.AppName() }

// RequestURL implements mcp.Backend.
func (m mcpBackend) RequestURL(r *http.Request) string { return m.a.settings.RequestURL(r) }

// PublicURLs implements mcp.Backend.
func (m mcpBackend) PublicURLs() []string { return m.a.settings.PublicURLs() }
