// Package httpx contains the small HTTP helpers shared by the API handlers and the MCP
// server: the API error type with its machine-readable code, JSON responses and request
// decoding.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"kanban/internal/domain"
	"log"
	"net/http"
	"strconv"
)

// Error is an API error. Code is machine-readable (the frontend translates "err.<code>"),
// Msg is a developer-facing English message.
type Error struct {
	Status int
	Code   string
	Msg    string
}

// Error implements error.
func (e *Error) Error() string { return e.Code + ": " + e.Msg }

// NewError returns an API error with the given HTTP status, code and message.
func NewError(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Msg: msg}
}

// Common errors.
var (
	ErrNotFound  = NewError(http.StatusNotFound, "not_found", "not found")
	ErrForbidden = NewError(http.StatusForbidden, "forbidden", "forbidden")
)

// BadRequest returns a 400 "validation" error.
func BadRequest(msg string) *Error { return NewError(http.StatusBadRequest, "validation", msg) }

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// WriteError renders an *Error as {"error": code, "message": msg}; any other error is
// logged and answered with a generic 500 so internals never leak to clients.
func WriteError(w http.ResponseWriter, err error) {
	var ae *Error
	if errors.As(err, &ae) {
		WriteJSON(w, ae.Status, map[string]string{"error": ae.Code, "message": ae.Msg})
		return
	}
	log.Printf("internal error: %v", err)
	WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal", "message": "internal server error"})
}

// MaxJSONBody bounds JSON request bodies.
const MaxJSONBody = 2 << 20

// Decode reads a JSON request body (at most MaxJSONBody bytes) into v.
func Decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, MaxJSONBody))
	if err := dec.Decode(v); err != nil {
		return BadRequest("invalid json body")
	}
	return nil
}

// DecodeOptional is Decode for a body that may be left out: an empty body leaves v as it is.
func DecodeOptional(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, MaxJSONBody))
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return BadRequest("invalid json body")
	}
	return nil
}

// PathInt parses an integer path parameter; invalid values are reported as 404.
func PathInt(r *http.Request, name string) (int64, error) {
	v, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, ErrNotFound
	}
	return v, nil
}

// Handler is an authenticated API handler: it receives the current user and returns an
// error that the router renders with WriteError.
type Handler func(w http.ResponseWriter, r *http.Request, u *domain.User) error

// PublicHandler is an API handler that needs no login.
type PublicHandler func(w http.ResponseWriter, r *http.Request) error

// NullableInt decodes a JSON integer or null from a raw field (nil for null).
func NullableInt(v json.RawMessage) (*int64, error) {
	if string(v) == "null" {
		return nil, nil
	}
	var n int64
	if err := json.Unmarshal(v, &n); err != nil {
		return nil, BadRequest("expected integer or null")
	}
	return &n, nil
}
