// Package sourcehttp is the read-only HTTP client shared by the import adapters (Jira, OpenProject).
//
// It enforces the credential and safety rules every adapter needs:
//
//   - the Authorization header is only ever sent to the configured base host (same scheme and host);
//   - redirects to other hosts are refused unless an explicit policy allows them, and are then
//     followed without credentials;
//   - only http and https URLs are requested, and cloud metadata addresses are never contacted;
//   - 429/502/503/504 and network errors are retried with exponential backoff, honouring
//     Retry-After up to a cap;
//   - JSON responses are size limited;
//   - error messages never contain credentials, query strings (JQL, page tokens) or signed URLs.
package sourcehttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Defaults for Options fields left at their zero value.
const (
	DefaultMaxAttempts   = 5
	DefaultRetryBase     = time.Second
	DefaultMaxBackoff    = 30 * time.Second
	DefaultMaxRetryAfter = 2 * time.Minute
	DefaultMaxRedirects  = 5
	DefaultMaxBodyBytes  = 64 << 20
	errorBodyBytes       = 8 << 10
)

// ErrRedirectRefused marks a refused cross-host redirect. It is permanent and never retried.
var ErrRedirectRefused = errors.New("redirect to a foreign host refused")

// ErrUnsafeURL is returned for URLs that are not http(s) or point at a cloud metadata address.
var ErrUnsafeURL = errors.New("refusing unsafe URL")

// ErrTooLarge is returned by GetJSON when a response exceeds MaxBodyBytes.
var ErrTooLarge = errors.New("response too large")

// RedirectPolicy decides whether a redirect to a host other than the base host may be followed.
// The Authorization header has already been removed when it is called.
type RedirectPolicy func(target *url.URL) bool

// AllowAnyHost follows redirects to any (safe) host without credentials, e.g. to object storage.
func AllowAnyHost(*url.URL) bool { return true }

// Options configure a Client. Only BaseURL is required.
type Options struct {
	BaseURL   *url.URL // credentials are sent to this scheme+host only; its path is the API prefix
	Auth      string   // Authorization header value — never logged or included in errors
	Accept    string   // Accept header (default "application/json")
	UserAgent string   // default "kanban-import"

	// HTTPClient supplies transport and timeout; it is copied and its CheckRedirect replaced.
	HTTPClient *http.Client
	// ForeignRedirects allows redirects to other hosts; nil refuses all of them.
	ForeignRedirects RedirectPolicy

	MaxRedirects  int           // default DefaultMaxRedirects
	MaxAttempts   int           // total attempts per request incl. the first (default DefaultMaxAttempts)
	RetryBase     time.Duration // first backoff, doubled per attempt (default DefaultRetryBase)
	MaxBackoff    time.Duration // cap for computed backoff (default DefaultMaxBackoff)
	MaxRetryAfter time.Duration // cap for server-provided Retry-After (default DefaultMaxRetryAfter)
	MaxBodyBytes  int64         // size limit for GetJSON (default DefaultMaxBodyBytes)

	// Sleep waits between retries; it must return early with ctx.Err() when ctx is done.
	Sleep func(ctx context.Context, d time.Duration) error
	// Now is used to interpret HTTP-date Retry-After values (default time.Now).
	Now func() time.Time
	// Logf receives retry notices (optional). Messages never contain secrets.
	Logf func(format string, args ...any)
}

// Client performs GET requests against one import source.
type Client struct {
	o  Options
	hc *http.Client
}

// New validates the options and returns a client.
func New(o Options) (*Client, error) {
	if o.BaseURL == nil || (o.BaseURL.Scheme != "http" && o.BaseURL.Scheme != "https") || o.BaseURL.Host == "" {
		return nil, errors.New("sourcehttp: base URL must be an absolute http(s) URL")
	}
	if o.BaseURL.User != nil {
		return nil, errors.New("sourcehttp: base URL must not contain credentials")
	}
	base := *o.BaseURL
	base.RawQuery, base.Fragment = "", ""
	o.BaseURL = &base
	if o.Accept == "" {
		o.Accept = "application/json"
	}
	if o.UserAgent == "" {
		o.UserAgent = "kanban-import"
	}
	if o.MaxRedirects <= 0 {
		o.MaxRedirects = DefaultMaxRedirects
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = DefaultMaxAttempts
	}
	if o.RetryBase <= 0 {
		o.RetryBase = DefaultRetryBase
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = DefaultMaxBackoff
	}
	if o.MaxRetryAfter <= 0 {
		o.MaxRetryAfter = DefaultMaxRetryAfter
	}
	if o.MaxBodyBytes <= 0 {
		o.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if o.Sleep == nil {
		o.Sleep = SleepContext
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	hc := &http.Client{}
	if o.HTTPClient != nil {
		*hc = *o.HTTPClient
	}
	c := &Client{o: o, hc: hc}
	hc.CheckRedirect = c.checkRedirect
	return c, nil
}

// Base returns a copy of the base URL.
func (c *Client) Base() *url.URL {
	u := *c.o.BaseURL
	return &u
}

// SameHost reports whether u has the base URL's scheme and host (the only place credentials go).
func (c *Client) SameHost(u *url.URL) bool {
	return strings.EqualFold(u.Scheme, c.o.BaseURL.Scheme) && strings.EqualFold(u.Host, c.o.BaseURL.Host)
}

// URL builds an API URL below the base path (keeps a prefix like /openproject or a Jira context path).
func (c *Client) URL(path string, q url.Values) *url.URL {
	u := *c.o.BaseURL
	u.Path = strings.TrimRight(c.o.BaseURL.Path, "/") + path
	u.RawPath = ""
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}
	return &u
}

// Resolve turns a link from an API response (absolute or relative) into a URL and checks that it is safe.
func (c *Client) Resolve(ref string) (*url.URL, error) {
	r, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return nil, fmt.Errorf("%w: unparsable link", ErrUnsafeURL)
	}
	u := c.o.BaseURL.ResolveReference(r)
	if err := checkSafe(u); err != nil {
		return nil, err
	}
	return u, nil
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= c.o.MaxRedirects {
		return errors.New("too many redirects")
	}
	if err := checkSafe(req.URL); err != nil {
		return err
	}
	if c.SameHost(req.URL) {
		return nil
	}
	req.Header.Del("Authorization")
	if c.o.ForeignRedirects != nil && c.o.ForeignRedirects(req.URL) {
		return nil
	}
	return fmt.Errorf("%w (%s)", ErrRedirectRefused, req.URL.Host)
}

// checkSafe allows only http(s) URLs with a host and never cloud metadata endpoints.
func checkSafe(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: scheme %q", ErrUnsafeURL, u.Scheme)
	}
	if u.Host == "" || u.User != nil {
		return fmt.Errorf("%w: missing host or embedded credentials", ErrUnsafeURL)
	}
	if IsMetadataHost(u.Hostname()) {
		return fmt.Errorf("%w: metadata address %s", ErrUnsafeURL, u.Hostname())
	}
	return nil
}

// IsMetadataHost reports cloud instance-metadata endpoints (link-local addresses such as
// 169.254.169.254 or fe80::/10, and well-known metadata host names). Source APIs never need them,
// so a hostile redirect or attachment link cannot be used to read instance credentials.
func IsMetadataHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "metadata.google.internal" || h == "metadata" {
		return true
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return ip != nil && (ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified())
}

// Do sends a GET request with retries. Credentials are attached only for the base host.
// The response is returned for any status once retries are exhausted; the caller closes the body.
func (c *Client) Do(ctx context.Context, u *url.URL) (*http.Response, error) {
	if err := checkSafe(u); err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		last := attempt+1 >= c.o.MaxAttempts
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, fmt.Errorf("invalid request URL %s", Redact(u))
		}
		req.Header.Set("Accept", c.o.Accept)
		req.Header.Set("User-Agent", c.o.UserAgent)
		if c.o.Auth != "" && c.SameHost(u) {
			req.Header.Set("Authorization", c.o.Auth)
		}
		resp, err := c.hc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			permanent := errors.Is(err, ErrRedirectRefused) || errors.Is(err, ErrUnsafeURL)
			if last || permanent {
				return nil, fmt.Errorf("GET %s failed: %w", Redact(u), sanitizeErr(err))
			}
			if err := c.wait(ctx, attempt, "", "network error"); err != nil {
				return nil, err
			}
			continue
		}
		if retryable(resp.StatusCode) && !last {
			retryAfter := resp.Header.Get("Retry-After")
			io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			if err := c.wait(ctx, attempt, retryAfter, strconv.Itoa(resp.StatusCode)); err != nil {
				return nil, err
			}
			continue
		}
		return resp, nil
	}
}

func (c *Client) wait(ctx context.Context, attempt int, retryAfter, why string) error {
	d := RetryDelay(attempt, retryAfter, c.o.RetryBase, c.o.MaxBackoff, c.o.MaxRetryAfter, c.o.Now())
	if c.o.Logf != nil {
		c.o.Logf("source answered %s, retrying in %s", why, d)
	}
	return c.o.Sleep(ctx, d)
}

func retryable(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// RetryDelay returns the wait before the next attempt: the server's Retry-After (seconds or
// HTTP date) capped at maxRetryAfter, otherwise base·2^attempt capped at maxBackoff.
func RetryDelay(attempt int, retryAfter string, base, maxBackoff, maxRetryAfter time.Duration, now time.Time) time.Duration {
	if s := strings.TrimSpace(retryAfter); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 {
			return min(time.Duration(n)*time.Second, maxRetryAfter)
		}
		if t, err := http.ParseTime(s); err == nil {
			return min(max(t.Sub(now), 0), maxRetryAfter)
		}
	}
	d := base
	for i := 0; i < attempt && d < maxBackoff; i++ {
		d *= 2
	}
	return min(d, maxBackoff)
}

// StatusError is an HTTP error response (status ≥ 400) from the source.
type StatusError struct {
	Status int
	URL    string // redacted (no query, no credentials)
	Body   []byte // first bytes of the response body, for source-specific error messages
}

func (e *StatusError) Error() string { return fmt.Sprintf("GET %s returned %d", e.URL, e.Status) }

// GetJSON fetches u and decodes a JSON response into out. Status ≥ 400 yields a *StatusError.
func (c *Client) GetJSON(ctx context.Context, u *url.URL, out any) error {
	resp, err := c.Do(ctx, u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return statusError(resp, u)
	}
	lr := &io.LimitedReader{R: resp.Body, N: c.o.MaxBodyBytes + 1}
	if err := json.NewDecoder(lr).Decode(out); err != nil {
		if lr.N <= 0 {
			return fmt.Errorf("%w: %s exceeds %d MB", ErrTooLarge, Redact(u), c.o.MaxBodyBytes>>20)
		}
		return fmt.Errorf("invalid JSON from %s: %w", Redact(u), err)
	}
	return nil
}

// Open fetches u for streaming (attachment downloads). Status ≥ 400 yields a *StatusError.
// cancel (may be nil) is called when the returned body is closed.
func (c *Client) Open(ctx context.Context, u *url.URL, cancel context.CancelFunc) (io.ReadCloser, error) {
	resp, err := c.Do(ctx, u)
	if err != nil {
		if cancel != nil {
			cancel()
		}
		return nil, err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		if cancel != nil {
			defer cancel()
		}
		return nil, statusError(resp, u)
	}
	return &cancelBody{ReadCloser: resp.Body, cancel: cancel}, nil
}

func statusError(resp *http.Response, u *url.URL) *StatusError {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyBytes))
	return &StatusError{Status: resp.StatusCode, URL: Redact(u), Body: body}
}

type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error {
	err := b.ReadCloser.Close()
	if b.cancel != nil {
		b.cancel()
	}
	return err
}

// Redact formats u without query string, fragment and credentials (page tokens, JQL, signed URLs).
func Redact(u *url.URL) string {
	if u == nil {
		return ""
	}
	c := *u
	c.RawQuery, c.Fragment, c.User = "", "", nil
	return c.String()
}

// sanitizeErr strips URLs (which may carry signed query strings) from transport errors.
func sanitizeErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if u, perr := url.Parse(ue.URL); perr == nil {
			return fmt.Errorf("%s %s: %w", ue.Op, Redact(u), ue.Err)
		}
		return ue.Err
	}
	return err
}

// SleepContext waits for d or until ctx is done.
func SleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
