package jira

// HTTP access to the Jira REST API on top of the shared sourcehttp client.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"kanban/internal/importer/sourcehttp"
	"net/url"
	"strings"
)

// allowMediaRedirect lets attachment downloads on Jira Cloud follow redirects to Atlassian's
// media hosts. sourcehttp removes the Authorization header before calling it.
func allowMediaRedirect(u *url.URL) bool {
	return u.Scheme == "https" && trustedMediaHost(u.Hostname())
}

func trustedMediaHost(host string) bool {
	host = strings.ToLower(host)
	return strings.HasSuffix(host, ".atlassian.com") || strings.HasSuffix(host, ".atlassian.net")
}

// httpError is a Jira error response with a hint for the common configuration mistakes.
type httpError struct {
	Status int
	URL    string
	Msg    string
}

func (e *httpError) Error() string {
	hint := ""
	switch e.Status {
	case 401:
		hint = " — authentication failed: check --url, --email and the token (Cloud: API token + e-mail, Server/DC: personal access token without --email)"
	case 403:
		hint = " — permission denied: the account needs 'Browse projects' on this project"
	case 404:
		hint = " — not found: check --url and the project key"
	}
	msg := ""
	if e.Msg != "" {
		msg = ": " + e.Msg
	}
	return fmt.Sprintf("jira: %s returned %d%s%s", e.URL, e.Status, msg, hint)
}

// wrapErr turns sourcehttp errors into Jira-specific ones.
func wrapErr(err error) error {
	var se *sourcehttp.StatusError
	if errors.As(err, &se) {
		return &httpError{Status: se.Status, URL: se.URL, Msg: errorMessages(se.Body)}
	}
	return fmt.Errorf("jira: %w", err)
}

// getJSON fetches an API path (relative to the base URL) and decodes the JSON response.
func (s *Source) getJSON(ctx context.Context, path string, q url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	if err := s.http.GetJSON(ctx, s.http.URL(path, q), out); err != nil {
		return wrapErr(err)
	}
	return nil
}

// errorMessages extracts Jira's error texts from an error response body.
func errorMessages(body []byte) string {
	var e struct {
		ErrorMessages []string          `json:"errorMessages"`
		Errors        map[string]string `json:"errors"`
		Message       string            `json:"message"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	parts := append([]string{}, e.ErrorMessages...)
	for k, v := range e.Errors {
		parts = append(parts, k+": "+v)
	}
	if e.Message != "" {
		parts = append(parts, e.Message)
	}
	msg := strings.Join(parts, "; ")
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return msg
}

// attachmentFetcher downloads an attachment. Attachment URLs must point to the Jira host itself,
// where credentials are sent; redirects are only followed to Atlassian media hosts, without them.
func (s *Source) attachmentFetcher(content string) func(ctx context.Context) (io.ReadCloser, error) {
	return func(ctx context.Context) (io.ReadCloser, error) {
		u, err := s.http.Resolve(content)
		if err != nil {
			return nil, fmt.Errorf("jira: invalid attachment URL: %w", err)
		}
		if !s.http.SameHost(u) {
			return nil, fmt.Errorf("jira: attachment URL on foreign host %s refused", u.Host)
		}
		ctx, cancel := context.WithTimeout(ctx, downloadTimout)
		rc, err := s.http.Open(ctx, u, cancel)
		if err != nil {
			return nil, wrapErr(err)
		}
		return rc, nil
	}
}
