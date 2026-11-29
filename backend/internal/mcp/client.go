package mcp

// In-process REST client: every tool call is executed as an internal request against the
// application's REST router with the caller's API token, so permissions, validation,
// activity log, live updates and notifications behave exactly as in the UI.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
)

// api performs an internal REST request (path relative to /api) and decodes the JSON
// response into out (if non-nil). API errors become Go errors "message (code)".
func (c *session) api(method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	return c.apiRaw(method, path, "application/json", rdr, out)
}

// apiRaw is api with a ready-made body of the given content type (e.g. multipart uploads).
func (c *session) apiRaw(method, path, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(c.ctx, method, "/api"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.auth)
	req.Header.Set("Content-Type", contentType)
	req.RemoteAddr = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	c.b.APIHandler().ServeHTTP(rec, req)
	if rec.Code >= 400 {
		var e struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		if e.Message == "" {
			e.Message = http.StatusText(rec.Code)
		}
		return fmt.Errorf("%s (%s)", e.Message, e.Error)
	}
	if out != nil {
		return json.Unmarshal(rec.Body.Bytes(), out)
	}
	return nil
}

// bundle loads (and caches for this request) the project bundle for a project key.
func (c *session) bundle(key string) (*projectBundle, error) {
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" {
		return nil, errors.New("project_key is required")
	}
	if c.bundles == nil {
		c.bundles = map[string]*projectBundle{}
	}
	if b, ok := c.bundles[key]; ok {
		return b, nil
	}
	var b projectBundle
	if err := c.api("GET", "/projects/"+url.PathEscape(key), nil, &b); err != nil {
		return nil, err
	}
	c.bundles[key] = &b
	return &b, nil
}
