package app

import "net/http"

// mcpBackend adapts the App to mcp.Backend.
type mcpBackend struct{ a *App }

func (m mcpBackend) AuthenticateToken(token string) (*User, error) { return m.a.tokenUser(token) }
func (m mcpBackend) APIHandler() http.Handler                      { return m.a.internalHandler() }
func (m mcpBackend) AppName() string                               { return m.a.appName() }
func (m mcpBackend) AppURL() string                                { return m.a.appURL() }
