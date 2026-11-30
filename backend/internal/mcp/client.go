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
	"kanban/internal/domain"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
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

// apiFile reads the first max bytes of an attachment in-process (a Range request, so large
// files are not loaded) and reports its total size and file name.
func (c *session) apiFile(id int64, max int64) (data []byte, total int64, filename string, err error) {
	req, err := http.NewRequestWithContext(c.ctx, "GET", fmt.Sprintf("/api/attachments/%d", id), nil)
	if err != nil {
		return nil, 0, "", err
	}
	req.Header.Set("Authorization", c.auth)
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", max-1))
	req.RemoteAddr = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	c.b.APIHandler().ServeHTTP(rec, req)
	if _, params, perr := mime.ParseMediaType(rec.Header().Get("Content-Disposition")); perr == nil {
		filename = params["filename"]
	}
	switch rec.Code {
	case http.StatusOK:
		return rec.Body.Bytes(), int64(rec.Body.Len()), filename, nil
	case http.StatusPartialContent:
		// Content-Range: bytes 0-99/12345
		cr := rec.Header().Get("Content-Range")
		if i := strings.LastIndexByte(cr, '/'); i >= 0 {
			total, _ = strconv.ParseInt(cr[i+1:], 10, 64)
		}
		return rec.Body.Bytes(), total, filename, nil
	case http.StatusRequestedRangeNotSatisfiable: // empty file
		return nil, 0, filename, nil
	}
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if e.Message == "" {
		e.Message = http.StatusText(rec.Code)
	}
	return nil, 0, "", fmt.Errorf("%s (%s)", e.Message, e.Error)
}

// issueID resolves an issue key to its id (the REST API checks access and, where the id is
// used, that it belongs to the right project).
func (c *session) issueID(key string) (int64, error) {
	var is domain.IssueSummary
	if err := c.api("GET", "/issues/"+url.PathEscape(strings.TrimSpace(key)), nil, &is); err != nil {
		return 0, err
	}
	return is.ID, nil
}

// epicID resolves the key of an epic of project b to its id (epics kept in a closed sprint
// included), with a readable error when the project has no epic type or the issue is no epic of it.
func (c *session) epicID(b *projectBundle, key string) (int64, error) {
	et := b.epicType()
	if et == nil {
		return 0, fmt.Errorf("project %s has no epic type (a project owner can set one: update_issue_type with is_epic true)", b.Project.Key)
	}
	var is domain.IssueSummary
	if err := c.api("GET", "/issues/"+url.PathEscape(strings.TrimSpace(key)), nil, &is); err != nil {
		return 0, err
	}
	if !strings.EqualFold(projectOfIssue(is.Key), b.Project.Key) {
		return 0, fmt.Errorf("%s is not in project %s; an issue's epic must be in the same project", is.Key, b.Project.Key)
	}
	if !b.isEpicType(is.TypeID) {
		return 0, fmt.Errorf("%s is not an epic (epics are the issues of type %q; get_project lists them)", is.Key, et.Name)
	}
	return is.ID, nil
}

// labelIDs resolves label names of project b; unknown names are created on the fly. Only names
// count here (no ids): an unknown label "42" is created rather than taken for label id 42.
func (c *session) labelIDs(b *projectBundle, names []string) ([]int64, error) {
	ids := []int64{}
	for _, n := range names {
		l := b.labelByName(n)
		if l == nil {
			var created domain.Label
			if err := c.api("POST", projectPath(b.Project.Key, "/labels"), map[string]any{"name": n}, &created); err != nil {
				return nil, err
			}
			l = &created
			b.Labels = append(b.Labels, l)
		}
		ids = append(ids, l.ID)
	}
	return ids, nil
}
