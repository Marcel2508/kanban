package openproject

// HTTP access to the OpenProject API v3 on top of the shared sourcehttp client.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"kanban/internal/importer/sourcehttp"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// apiClient wraps two sourcehttp clients: one for API calls (short timeout, no cross-host
// redirects) and one for attachment downloads (long timeout; redirects to object storage such
// as S3 are followed without credentials).
type apiClient struct {
	api *sourcehttp.Client
	dl  *sourcehttp.Client
}

func newAPIClient(cfg Config) (*apiClient, error) {
	base, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	hc, dl := cfg.HTTPClient, cfg.DownloadClient
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	if dl == nil {
		dl = &http.Client{Timeout: 10 * time.Minute}
	}
	opts := sourcehttp.Options{
		BaseURL:       base,
		Auth:          "Basic " + base64.StdEncoding.EncodeToString([]byte("apikey:"+cfg.Token)),
		Accept:        "application/hal+json, application/json",
		UserAgent:     "kanban-import/1.0",
		MaxAttempts:   5,
		RetryBase:     cfg.RetryBase,
		MaxRetryAfter: time.Minute,
		MaxRedirects:  10,
	}
	c := &apiClient{}
	opts.HTTPClient = hc
	if c.api, err = sourcehttp.New(opts); err != nil {
		return nil, err
	}
	opts.HTTPClient = dl
	opts.ForeignRedirects = sourcehttp.AllowAnyHost
	if c.dl, err = sourcehttp.New(opts); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *apiClient) apiURL(path string, q url.Values) *url.URL { return c.api.URL(path, q) }
func (c *apiClient) resolve(href string) (*url.URL, error)     { return c.api.Resolve(href) }
func (c *apiClient) sameHost(u *url.URL) bool                  { return c.api.SameHost(u) }

// httpError is an OpenProject error response with a hint for the common mistakes.
type httpError struct {
	Status int
	URL    string
	Msg    string
}

func (e *httpError) Error() string {
	switch e.Status {
	case 401:
		return "OpenProject rejected the API key (401): check OPENPROJECT_TOKEN / --token-file"
	case 403:
		return fmt.Sprintf("OpenProject denied access (403) to %s: the API key's user needs permission to view this project, its work packages and members", e.URL)
	case 404:
		return fmt.Sprintf("not found (404): %s", e.URL)
	}
	if e.Msg != "" {
		return fmt.Sprintf("OpenProject returned %d for %s: %s", e.Status, e.URL, e.Msg)
	}
	return fmt.Sprintf("OpenProject returned %d for %s", e.Status, e.URL)
}

// wrapErr turns sourcehttp status errors into OpenProject errors (with the API's message).
func wrapErr(err error) error {
	var se *sourcehttp.StatusError
	if !errors.As(err, &se) {
		return err
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(se.Body, &body)
	return &httpError{Status: se.Status, URL: se.URL, Msg: body.Message}
}

func (c *apiClient) getJSON(ctx context.Context, u *url.URL, out any) error {
	return wrapErr(c.api.GetJSON(ctx, u, out))
}

func (c *apiClient) get(ctx context.Context, path string, q url.Values, out any) error {
	return c.getJSON(ctx, c.apiURL(path, q), out)
}

// getHref follows a HAL link; links to other hosts are refused.
func (c *apiClient) getHref(ctx context.Context, href string, out any) error {
	u, err := c.resolve(href)
	if err != nil {
		return err
	}
	if !c.sameHost(u) {
		return fmt.Errorf("refusing to follow API link to another host: %s", sourcehttp.Redact(u))
	}
	return c.getJSON(ctx, u, out)
}

// collect walks a paginated collection (OpenProject's offset is the 1-based page number).
func (c *apiClient) collect(ctx context.Context, path string, q url.Values, fn func(json.RawMessage) error) error {
	if q == nil {
		q = url.Values{}
	}
	q.Set("pageSize", "100")
	page := 1
	seen := 0
	next := c.apiURL(path, nil)
	for guard := 0; guard < 100000; guard++ {
		qq := url.Values{}
		for k, v := range q {
			qq[k] = v
		}
		qq.Set("offset", strconv.Itoa(page))
		u := *next
		u.RawQuery = qq.Encode()
		var col halCollection
		if err := c.getJSON(ctx, &u, &col); err != nil {
			return err
		}
		for _, el := range col.Embedded.Elements {
			if err := fn(el); err != nil {
				return err
			}
		}
		seen += len(col.Embedded.Elements)
		if len(col.Embedded.Elements) == 0 {
			return nil
		}
		if col.Links.NextByOffset != nil && col.Links.NextByOffset.Href != "" {
			nu, err := c.resolve(col.Links.NextByOffset.Href)
			if err != nil || !c.sameHost(nu) {
				return fmt.Errorf("invalid pagination link")
			}
			// keep our own query (filters) but follow the server's page number
			if o := nu.Query().Get("offset"); o != "" {
				if n, err := strconv.Atoi(o); err == nil && n > page {
					page = n
					continue
				}
			}
			page++
			continue
		}
		if col.Total > 0 && seen < col.Total {
			page++
			continue
		}
		return nil
	}
	return errors.New("pagination did not terminate")
}

// attachmentFetcher downloads an attachment. The API key is only sent to the OpenProject host;
// direct-upload storage (S3, fog, …) on other hosts is fetched without credentials.
func (c *apiClient) attachmentFetcher(href string, id int64) func(ctx context.Context) (io.ReadCloser, error) {
	if href == "" {
		href = "/api/v3/attachments/" + strconv.FormatInt(id, 10) + "/content"
	}
	return func(ctx context.Context) (io.ReadCloser, error) {
		u, err := c.dl.Resolve(href)
		if err != nil {
			return nil, fmt.Errorf("attachment %d: %w", id, err)
		}
		rc, err := c.dl.Open(ctx, u, nil)
		if err != nil {
			return nil, wrapErr(err)
		}
		return rc, nil
	}
}
