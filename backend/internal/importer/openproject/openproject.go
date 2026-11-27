// Package openproject imports one OpenProject project (API v3) into an importer.Bundle.
// It never touches the database.
package openproject

// OpenProject importer: `kanban import openproject --url … --project …`
//
// Reads one project through the OpenProject API v3 (HAL+JSON) and maps it into an importer.Bundle.
// It only fetches and maps; writing happens in the shared import writer.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"kanban/internal/importer"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func init() {
	importer.Register(importer.SourceFactory{
		Name:  "openproject",
		Usage: "import one OpenProject project via API v3 (work packages, comments, attachments, relations, versions/sprints)",
		Flags: openProjectFlags,
	})
}

type Config struct {
	BaseURL       string
	Token         string
	Project       string // identifier or numeric id
	VersionsAs    string // auto | versions | sprints
	IncludeClosed bool
	Since         time.Time // zero = everything

	HTTPClient     *http.Client     // API requests (tests inject)
	DownloadClient *http.Client     // attachment downloads
	Now            func() time.Time // sprint state (tests inject)
	Concurrency    int
	RetryBase      time.Duration
}

func openProjectFlags(fs *flag.FlagSet) func() (importer.Source, error) {
	base := fs.String("url", "", "OpenProject base URL, e.g. https://openproject.example.com")
	token := fs.String("token", "", "API key (prefer --token-file or env OPENPROJECT_TOKEN: flags are visible in the process list)")
	tokenFile := fs.String("token-file", "", "file containing the API key")
	project := fs.String("project", "", "project identifier or numeric id (required)")
	versionsAs := fs.String("versions-as", "auto", "map OpenProject versions to: auto | versions | sprints")
	includeClosed := fs.Bool("include-closed", true, "also import work packages in closed statuses")
	since := fs.String("since", "", "only work packages updated on or after this date (YYYY-MM-DD)")
	return func() (importer.Source, error) {
		cfg := Config{
			BaseURL:       strings.TrimRight(strings.TrimSpace(*base), "/"),
			Project:       strings.TrimSpace(*project),
			VersionsAs:    strings.ToLower(strings.TrimSpace(*versionsAs)),
			IncludeClosed: *includeClosed,
		}
		switch {
		case *token != "":
			cfg.Token = *token
		case *tokenFile != "":
			b, err := os.ReadFile(*tokenFile)
			if err != nil {
				return nil, fmt.Errorf("--token-file: %w", err)
			}
			cfg.Token = strings.TrimSpace(string(b))
		default:
			cfg.Token = strings.TrimSpace(os.Getenv("OPENPROJECT_TOKEN"))
		}
		if *since != "" {
			t, err := time.Parse("2006-01-02", strings.TrimSpace(*since))
			if err != nil {
				return nil, errors.New("--since must be YYYY-MM-DD")
			}
			cfg.Since = t
		}
		if err := cfg.validate(); err != nil {
			return nil, err
		}
		return &Source{cfg: cfg}, nil
	}
}

func (c *Config) validate() error {
	u, err := url.Parse(c.BaseURL)
	if c.BaseURL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("--url must be the http(s) base URL of your OpenProject instance")
	}
	if c.Token == "" {
		return errors.New("API key missing: set OPENPROJECT_TOKEN, --token-file or --token (OpenProject → My account → Access tokens → API)")
	}
	if c.Project == "" {
		return errors.New("--project is required (project identifier from the URL, e.g. 'website-relaunch')")
	}
	switch c.VersionsAs {
	case "", "auto":
		c.VersionsAs = "auto"
	case "versions", "sprints":
	default:
		return errors.New("--versions-as must be auto, versions or sprints")
	}
	return nil
}

// Source fetches one OpenProject project. Create it with NewSource or via the CLI flags.
type Source struct{ cfg Config }

// NewSource returns a source for an already validated configuration.
func NewSource(cfg Config) *Source { return &Source{cfg: cfg} }

// ---------- HTTP client ----------

type opClient struct {
	base     *url.URL // scheme + host (+ optional path prefix)
	auth     string
	hc       *http.Client
	dl       *http.Client
	retry    time.Duration
	maxBytes int64
}

func newOPClient(cfg Config) (*opClient, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	c := &opClient{
		base:     u,
		auth:     "Basic " + base64.StdEncoding.EncodeToString([]byte("apikey:"+cfg.Token)),
		hc:       cfg.HTTPClient,
		dl:       cfg.DownloadClient,
		retry:    cfg.RetryBase,
		maxBytes: 64 << 20,
	}
	if c.hc == nil {
		c.hc = &http.Client{Timeout: 60 * time.Second}
	}
	if c.dl == nil {
		c.dl = &http.Client{Timeout: 10 * time.Minute}
	}
	if c.retry == 0 {
		c.retry = time.Second
	}
	// Never forward the API key across hosts on redirects.
	for _, hc := range []*http.Client{c.hc, c.dl} {
		hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			if !c.sameHost(req.URL) {
				req.Header.Del("Authorization")
			}
			return nil
		}
	}
	return c, nil
}

func (c *opClient) sameHost(u *url.URL) bool {
	return strings.EqualFold(u.Scheme, c.base.Scheme) && strings.EqualFold(u.Host, c.base.Host)
}

// apiURL builds an URL for an API path relative to the base (keeps a path prefix like /openproject).
func (c *opClient) apiURL(path string, q url.Values) *url.URL {
	u := *c.base
	u.Path = strings.TrimRight(c.base.Path, "/") + path
	u.RawQuery = ""
	if q != nil {
		u.RawQuery = q.Encode()
	}
	return &u
}

// resolve turns a HAL href ("/api/v3/…", possibly already containing the prefix, or absolute) into an URL.
func (c *opClient) resolve(href string) (*url.URL, error) {
	ref, err := url.Parse(href)
	if err != nil {
		return nil, err
	}
	return c.base.ResolveReference(ref), nil
}

type opHTTPError struct {
	Status int
	URL    string
	Msg    string
}

func (e *opHTTPError) Error() string {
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

// do performs a request with retries on 429/502/503/504. auth is only sent to the base host.
func (c *opClient) do(ctx context.Context, hc *http.Client, u *url.URL, withAuth bool) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/hal+json, application/json")
		if withAuth && c.sameHost(u) {
			req.Header.Set("Authorization", c.auth)
		}
		resp, err := hc.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !sleepCtx(ctx, c.backoff(attempt, "")) {
				return nil, ctx.Err()
			}
			continue
		}
		switch resp.StatusCode {
		case 429, 502, 503, 504:
			wait := c.backoff(attempt, resp.Header.Get("Retry-After"))
			resp.Body.Close()
			lastErr = &opHTTPError{Status: resp.StatusCode, URL: redactURL(u)}
			if !sleepCtx(ctx, wait) {
				return nil, ctx.Err()
			}
			continue
		}
		return resp, nil
	}
	return nil, lastErr
}

func (c *opClient) backoff(attempt int, retryAfter string) time.Duration {
	if retryAfter != "" {
		if s, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil {
			return min(time.Duration(s)*time.Second, 60*time.Second)
		}
		if t, err := http.ParseTime(retryAfter); err == nil {
			return min(max(time.Until(t), 0), 60*time.Second)
		}
	}
	return min(c.retry*time.Duration(1<<attempt), 30*time.Second)
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// redactURL drops query strings (signed download URLs) from error messages.
func redactURL(u *url.URL) string {
	c := *u
	c.RawQuery = ""
	c.User = nil
	return c.String()
}

func (c *opClient) getJSON(ctx context.Context, u *url.URL, out any) error {
	resp, err := c.do(ctx, c.hc, u, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBytes+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > c.maxBytes {
		return fmt.Errorf("response from %s too large", redactURL(u))
	}
	if resp.StatusCode >= 400 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &e)
		return &opHTTPError{Status: resp.StatusCode, URL: redactURL(u), Msg: e.Message}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("unexpected response from %s: %w", redactURL(u), err)
	}
	return nil
}

func (c *opClient) get(ctx context.Context, path string, q url.Values, out any) error {
	return c.getJSON(ctx, c.apiURL(path, q), out)
}

func (c *opClient) getHref(ctx context.Context, href string, out any) error {
	u, err := c.resolve(href)
	if err != nil {
		return err
	}
	if !c.sameHost(u) {
		return fmt.Errorf("refusing to follow API link to another host: %s", redactURL(u))
	}
	return c.getJSON(ctx, u, out)
}

// ---------- HAL types ----------

type halLink struct {
	Href  string `json:"href"`
	Title string `json:"title"`
}

type halText struct {
	Raw string `json:"raw"`
}

type opCollection struct {
	Total    int `json:"total"`
	Count    int `json:"count"`
	PageSize int `json:"pageSize"`
	Offset   int `json:"offset"`
	Embedded struct {
		Elements []json.RawMessage `json:"elements"`
	} `json:"_embedded"`
	Links struct {
		NextByOffset *halLink `json:"nextByOffset"`
	} `json:"_links"`
}

// collect walks a paginated collection (OpenProject's offset is the 1-based page number).
func (c *opClient) collect(ctx context.Context, path string, q url.Values, fn func(json.RawMessage) error) error {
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
		var col opCollection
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

type opProject struct {
	ID          int64   `json:"id"`
	Identifier  string  `json:"identifier"`
	Name        string  `json:"name"`
	Description halText `json:"description"`
}

type opWorkPackage struct {
	ID            int64    `json:"id"`
	Subject       string   `json:"subject"`
	Description   halText  `json:"description"`
	StoryPoints   *float64 `json:"storyPoints"`
	EstimatedTime *string  `json:"estimatedTime"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
	Links         struct {
		Status      halLink `json:"status"`
		Type        halLink `json:"type"`
		Priority    halLink `json:"priority"`
		Assignee    halLink `json:"assignee"`
		Responsible halLink `json:"responsible"`
		Author      halLink `json:"author"`
		Parent      halLink `json:"parent"`
		Version     halLink `json:"version"`
	} `json:"_links"`
}

type opStatus struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Position int    `json:"position"`
	IsClosed bool   `json:"isClosed"`
}

type opPriority struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Position int    `json:"position"`
}

type opUser struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Login  string `json:"login"`
	Email  string `json:"email"`
	Status string `json:"status"`
}

type opVersion struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description halText `json:"description"`
	StartDate   string  `json:"startDate"`
	EndDate     string  `json:"endDate"`
	Status      string  `json:"status"` // open | locked | closed
}

type opActivity struct {
	ID        int64   `json:"id"`
	Type      string  `json:"_type"`
	Comment   halText `json:"comment"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
	Links     struct {
		User halLink `json:"user"`
	} `json:"_links"`
}

type opAttachment struct {
	ID          int64  `json:"id"`
	FileName    string `json:"fileName"`
	FileSize    int64  `json:"fileSize"`
	ContentType string `json:"contentType"`
	CreatedAt   string `json:"createdAt"`
	Links       struct {
		Author           halLink `json:"author"`
		DownloadLocation halLink `json:"downloadLocation"`
	} `json:"_links"`
}

type opRelation struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Links struct {
		From halLink `json:"from"`
		To   halLink `json:"to"`
	} `json:"_links"`
}

// hrefID extracts the trailing numeric id and the resource kind from "/api/v3/users/5".
func hrefID(href string) (kind string, id int64, ok bool) {
	if href == "" {
		return "", 0, false
	}
	u, err := url.Parse(href)
	if err != nil {
		return "", 0, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return "", 0, false
	}
	n, err := strconv.ParseInt(parts[len(parts)-1], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return parts[len(parts)-2], n, true
}

func idStr(n int64) string { return strconv.FormatInt(n, 10) }

// ---------- Fetch ----------

func (s *Source) Fetch(ctx context.Context, logf func(format string, args ...any)) (*importer.Bundle, error) {
	cfg := s.cfg
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 4
	}
	c, err := newOPClient(cfg)
	if err != nil {
		return nil, err
	}

	var proj opProject
	if err := c.get(ctx, "/api/v3/projects/"+url.PathEscape(cfg.Project), nil, &proj); err != nil {
		var he *opHTTPError
		if errors.As(err, &he) && he.Status == 404 {
			return nil, fmt.Errorf("project %q not found (404): use the identifier from the project URL, and make sure the API key's user is a member", cfg.Project)
		}
		return nil, err
	}
	key := opSuggestKey(proj.Identifier)
	logf("OpenProject project %q (%s) → suggested key %s", proj.Name, proj.Identifier, key)

	b := &importer.Bundle{
		Source:    "openproject",
		SourceURL: cfg.BaseURL,
		Project: importer.Project{
			ExternalID:  idStr(proj.ID),
			Key:         key,
			Name:        proj.Name,
			Description: cleanOPMarkdown(proj.Description.Raw, nil, key),
		},
	}
	warn := func(format string, args ...any) { b.Warnings = append(b.Warnings, fmt.Sprintf(format, args...)) }

	// statuses & priorities (global lists)
	statuses := map[int64]opStatus{}
	if err := c.collect(ctx, "/api/v3/statuses", nil, func(raw json.RawMessage) error {
		var st opStatus
		if err := json.Unmarshal(raw, &st); err != nil {
			return err
		}
		statuses[st.ID] = st
		return nil
	}); err != nil {
		return nil, fmt.Errorf("statuses: %w", err)
	}
	var prios []opPriority
	if err := c.collect(ctx, "/api/v3/priorities", nil, func(raw json.RawMessage) error {
		var p opPriority
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		prios = append(prios, p)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("priorities: %w", err)
	}
	prioMap := opPriorityMap(prios)

	// work packages
	filter := `[{"status":{"operator":"*","values":[]}}]`
	if !cfg.IncludeClosed {
		filter = `[{"status":{"operator":"o","values":[]}}]`
	}
	q := url.Values{"filters": {filter}, "sortBy": {`[["id","asc"]]`}}
	var wps []opWorkPackage
	skippedSince := 0
	if err := c.collect(ctx, "/api/v3/projects/"+idStr(proj.ID)+"/work_packages", q, func(raw json.RawMessage) error {
		var wp opWorkPackage
		if err := json.Unmarshal(raw, &wp); err != nil {
			return err
		}
		if !cfg.Since.IsZero() {
			if t, err := time.Parse(time.RFC3339, wp.UpdatedAt); err == nil && t.Before(cfg.Since) {
				skippedSince++
				return nil
			}
		}
		wps = append(wps, wp)
		if len(wps)%100 == 0 {
			logf("work packages: %d fetched", len(wps))
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("work packages: %w", err)
	}
	logf("work packages: %d to import", len(wps))
	if skippedSince > 0 {
		warn("%d work packages not updated since %s were skipped", skippedSince, cfg.Since.Format("2006-01-02"))
	}
	imported := map[int64]*opWorkPackage{}
	for i := range wps {
		imported[wps[i].ID] = &wps[i]
	}

	// versions (project + shared versions referenced by work packages)
	versions := map[int64]opVersion{}
	var versionOrder []int64
	if err := c.collect(ctx, "/api/v3/projects/"+idStr(proj.ID)+"/versions", nil, func(raw json.RawMessage) error {
		var v opVersion
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		if _, dup := versions[v.ID]; !dup {
			versions[v.ID] = v
			versionOrder = append(versionOrder, v.ID)
		}
		return nil
	}); err != nil {
		var he *opHTTPError
		if !(errors.As(err, &he) && (he.Status == 403 || he.Status == 404)) {
			return nil, fmt.Errorf("versions: %w", err)
		}
		warn("versions could not be read (%v); work packages are imported without version", err)
	}
	for _, wp := range wps {
		if _, vid, ok := hrefID(wp.Links.Version.Href); ok {
			if _, known := versions[vid]; !known {
				var v opVersion
				if err := c.getHref(ctx, wp.Links.Version.Href, &v); err != nil {
					v = opVersion{ID: vid, Name: wp.Links.Version.Title, Status: "open"}
				}
				versions[vid] = v
				versionOrder = append(versionOrder, vid)
			}
		}
	}

	// estimation unit
	anyPoints, anyHours := false, false
	for _, wp := range wps {
		if wp.StoryPoints != nil {
			anyPoints = true
		}
		if wp.EstimatedTime != nil && *wp.EstimatedTime != "" {
			anyHours = true
		}
	}
	switch {
	case anyPoints:
		b.Project.Estimation = "points"
	case anyHours:
		b.Project.Estimation = "hours"
	default:
		b.Project.Estimation = "points"
	}

	// versions → versions and/or sprints
	asSprint := map[int64]bool{}
	dated := func(v opVersion) bool { return v.StartDate != "" && v.EndDate != "" }
	switch cfg.VersionsAs {
	case "sprints":
		for _, id := range versionOrder {
			asSprint[id] = true
		}
	case "auto":
		if anyPoints {
			n := 0
			for _, id := range versionOrder {
				if dated(versions[id]) {
					asSprint[id] = true
					n++
				}
			}
			if n > 0 {
				warn("%d versions with start and end date were imported as sprints (work packages use story points); use --versions-as versions to keep them as versions", n)
			}
		}
	}
	today := cfg.Now().Format("2006-01-02")
	sprintStates := opSprintStates(versions, versionOrder, asSprint, today)
	for _, id := range versionOrder {
		v := versions[id]
		if asSprint[id] {
			sp := importer.Sprint{
				ExternalID: idStr(v.ID),
				Name:       v.Name,
				Goal:       strings.TrimSpace(cleanOPMarkdown(v.Description.Raw, nil, key)),
				State:      sprintStates[id],
				StartDate:  v.StartDate,
				EndDate:    v.EndDate,
			}
			if sp.State == "closed" && v.EndDate != "" {
				sp.ClosedAt = v.EndDate + "T23:59:59Z"
			}
			b.Sprints = append(b.Sprints, sp)
			continue
		}
		b.Versions = append(b.Versions, importer.Version{
			ExternalID:  idStr(v.ID),
			Name:        v.Name,
			Description: cleanOPMarkdown(v.Description.Raw, nil, key),
			ReleaseDate: v.EndDate,
			Released:    v.Status == "closed",
		})
	}
	if len(b.Sprints) > 0 {
		b.Project.UseSprints = true
	}

	// per-work-package details (comments, attachments, relations) with bounded concurrency
	type wpExtra struct {
		activities  []opActivity
		attachments []opAttachment
		relations   []opRelation
	}
	extras := make([]wpExtra, len(wps))
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		done     int
	)
	sem := make(chan struct{}, cfg.Concurrency)
	for i := range wps {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			mu.Lock()
			failed := firstErr != nil
			mu.Unlock()
			if failed || ctx.Err() != nil {
				return
			}
			id := idStr(wps[i].ID)
			var ex wpExtra
			err := c.collect(ctx, "/api/v3/work_packages/"+id+"/activities", nil, func(raw json.RawMessage) error {
				var a opActivity
				if err := json.Unmarshal(raw, &a); err != nil {
					return err
				}
				if strings.TrimSpace(a.Comment.Raw) != "" {
					ex.activities = append(ex.activities, a)
				}
				return nil
			})
			if err == nil {
				err = c.collect(ctx, "/api/v3/work_packages/"+id+"/attachments", nil, func(raw json.RawMessage) error {
					var at opAttachment
					if err := json.Unmarshal(raw, &at); err != nil {
						return err
					}
					ex.attachments = append(ex.attachments, at)
					return nil
				})
			}
			if err == nil {
				err = c.collect(ctx, "/api/v3/work_packages/"+id+"/relations", nil, func(raw json.RawMessage) error {
					var r opRelation
					if err := json.Unmarshal(raw, &r); err != nil {
						return err
					}
					ex.relations = append(ex.relations, r)
					return nil
				})
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("work package #%s: %w", id, err)
				}
				return
			}
			extras[i] = ex
			done++
			if done%100 == 0 {
				logf("details: %d/%d work packages", done, len(wps))
			}
		}(i)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// users: collect every referenced principal, fetch each user once
	users := map[int64]*importer.User{}
	var userOrder []int64
	unmappable := map[string]int{} // kind → count
	noEmail := 0
	principal := func(l halLink) string {
		kind, id, ok := hrefID(l.Href)
		if !ok {
			return ""
		}
		if kind != "users" {
			unmappable[kind]++
			return ""
		}
		if _, known := users[id]; !known {
			users[id] = &importer.User{ExternalID: idStr(id), Name: l.Title, Active: true}
			userOrder = append(userOrder, id)
		}
		return idStr(id)
	}
	// register references first (cheap), fetch details afterwards
	for i := range wps {
		wp := &wps[i]
		principal(wp.Links.Author)
		principal(opAssignee(wp))
		for _, a := range extras[i].activities {
			principal(a.Links.User)
		}
		for _, at := range extras[i].attachments {
			principal(at.Links.Author)
		}
	}
	unmappable = map[string]int{} // count again during mapping (per reference)
	logins := map[int64]string{}
	{
		var wg sync.WaitGroup
		var mu sync.Mutex
		sem := make(chan struct{}, cfg.Concurrency)
		for _, id := range userOrder {
			wg.Add(1)
			go func(id int64) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				var u opUser
				err := c.get(ctx, "/api/v3/users/"+idStr(id), nil, &u)
				mu.Lock()
				defer mu.Unlock()
				iu := users[id]
				if err != nil {
					// deleted/anonymous users or no permission: keep the name from the link title
					iu.Active = false
					return
				}
				if u.Name != "" {
					iu.Name = u.Name
				}
				iu.Username = u.Login
				iu.Email = strings.TrimSpace(u.Email)
				iu.Active = u.Status == "" || u.Status == "active"
				logins[id] = u.Login
				if iu.Email == "" {
					noEmail++
				}
			}(id)
		}
		wg.Wait()
	}
	for _, id := range userOrder {
		b.Users = append(b.Users, *users[id])
	}
	if noEmail > 0 {
		warn("%d users have no e-mail in the API response (an admin API key is needed to read e-mails); they are matched by username or left unassigned", noEmail)
	}

	// statuses actually used, in board order
	usedStatus := map[int64]bool{}
	for _, wp := range wps {
		if _, id, ok := hrefID(wp.Links.Status.Href); ok {
			usedStatus[id] = true
		}
	}
	var stList []opStatus
	for id := range usedStatus {
		st, ok := statuses[id]
		if !ok {
			st = opStatus{ID: id, Position: math.MaxInt32}
			for _, wp := range wps {
				if _, sid, _ := hrefID(wp.Links.Status.Href); sid == id {
					st.Name = wp.Links.Status.Title
					break
				}
			}
		}
		stList = append(stList, st)
	}
	sort.Slice(stList, func(i, j int) bool {
		if stList[i].Position != stList[j].Position {
			return stList[i].Position < stList[j].Position
		}
		return stList[i].ID < stList[j].ID
	})
	for i, st := range stList {
		b.Statuses = append(b.Statuses, importer.Status{ExternalID: idStr(st.ID), Name: st.Name, IsDone: st.IsClosed, Position: i})
	}

	// hierarchy: OpenProject allows deep trees, Kanban one level of subtasks
	parentOf := map[int64]int64{}
	for _, wp := range wps {
		if _, pid, ok := hrefID(wp.Links.Parent.Href); ok {
			parentOf[wp.ID] = pid
		}
	}
	flatParent, flatLinks, deep, missingParent := opFlattenHierarchy(parentOf, imported)
	if deep > 0 {
		warn("%d work packages are nested deeper than one level; they were linked as 'relates to' their parent instead of becoming subtasks", deep)
	}
	if missingParent > 0 {
		warn("%d work packages have a parent that is not part of this import; they were imported without parent", missingParent)
	}

	// issues
	var mentionLogins = func(id int64) (string, bool) {
		l, ok := logins[id]
		return l, ok && l != ""
	}
	for i := range wps {
		wp := &wps[i]
		is := importer.Issue{
			ExternalID:  idStr(wp.ID),
			Key:         fmt.Sprintf("%s-%d", key, wp.ID),
			Number:      wp.ID,
			Title:       strings.TrimSpace(wp.Subject),
			Description: cleanOPMarkdown(wp.Description.Raw, mentionLogins, key),
			Type:        wp.Links.Type.Title,
			Priority:    "medium",
			ReporterID:  principal(wp.Links.Author),
			AssigneeID:  principal(opAssignee(wp)),
			Rank:        i,
			CreatedAt:   wp.CreatedAt,
			UpdatedAt:   wp.UpdatedAt,
		}
		if _, sid, ok := hrefID(wp.Links.Status.Href); ok {
			is.StatusID = idStr(sid)
		}
		if _, pid, ok := hrefID(wp.Links.Priority.Href); ok {
			if p, ok := prioMap[pid]; ok {
				is.Priority = p
			}
		}
		if p, ok := flatParent[wp.ID]; ok {
			is.ParentID = idStr(p)
		}
		if _, vid, ok := hrefID(wp.Links.Version.Href); ok {
			if asSprint[vid] {
				is.SprintID = idStr(vid)
			} else {
				is.VersionID = idStr(vid)
			}
		}
		switch b.Project.Estimation {
		case "points":
			if wp.StoryPoints != nil {
				v := *wp.StoryPoints
				is.Estimate = &v
			}
		case "hours":
			if wp.EstimatedTime != nil && *wp.EstimatedTime != "" {
				if h, err := parseISODurationHours(*wp.EstimatedTime); err == nil {
					h = math.Round(h*100) / 100
					is.Estimate = &h
				}
			}
		}
		for _, a := range extras[i].activities {
			author := principal(a.Links.User)
			is.Comments = append(is.Comments, importer.Comment{
				ExternalID: idStr(a.ID),
				AuthorID:   author,
				AuthorName: a.Links.User.Title,
				Body:       cleanOPMarkdown(a.Comment.Raw, mentionLogins, key),
				CreatedAt:  a.CreatedAt,
				UpdatedAt:  a.UpdatedAt,
			})
		}
		for _, at := range extras[i].attachments {
			at := at
			is.Attachments = append(is.Attachments, importer.Attachment{
				ExternalID: idStr(at.ID),
				Filename:   at.FileName,
				Mime:       at.ContentType,
				Size:       at.FileSize,
				AuthorID:   principal(at.Links.Author),
				CreatedAt:  at.CreatedAt,
				Fetch:      c.attachmentFetcher(at.Links.DownloadLocation.Href, at.ID),
			})
		}
		b.Issues = append(b.Issues, is)
	}
	for kind, n := range unmappable {
		label := kind
		switch kind {
		case "groups":
			label = "groups"
		case "placeholder_users":
			label = "placeholder users"
		}
		warn("%d references to %s (assignee/author) cannot be mapped to a person and were left empty", n, label)
	}

	// relations
	var rels []opRelation
	for _, ex := range extras {
		rels = append(rels, ex.relations...)
	}
	links, outside := opMapRelations(rels, imported)
	links = append(links, flatLinks...)
	b.Links = dedupeImportLinks(links)
	if outside > 0 {
		warn("%d relations point to work packages outside this import and were skipped", outside)
	}
	return b, nil
}

func opAssignee(wp *opWorkPackage) halLink {
	if wp.Links.Assignee.Href != "" {
		return wp.Links.Assignee
	}
	return wp.Links.Responsible
}

// attachmentFetcher downloads an attachment. The API key is only sent to the OpenProject host;
// direct-upload storage (S3, fog, …) on other hosts is fetched without credentials.
func (c *opClient) attachmentFetcher(href string, id int64) func(ctx context.Context) (io.ReadCloser, error) {
	if href == "" {
		href = fmt.Sprintf("/api/v3/attachments/%d/content", id)
	}
	return func(ctx context.Context) (io.ReadCloser, error) {
		u, err := c.resolve(href)
		if err != nil {
			return nil, err
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return nil, fmt.Errorf("attachment %d: unsupported download URL", id)
		}
		resp, err := c.do(ctx, c.dl, u, c.sameHost(u))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 400 {
			resp.Body.Close()
			return nil, &opHTTPError{Status: resp.StatusCode, URL: redactURL(u)}
		}
		return resp.Body, nil
	}
}

// ---------- mapping helpers ----------

// opSuggestKey turns an OpenProject identifier into a Kanban project key (2-10 uppercase letters/digits).
func opSuggestKey(identifier string) string {
	parts := strings.FieldsFunc(strings.ToUpper(identifier), func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	})
	concat := strings.Join(parts, "")
	key := concat
	if len(parts) > 1 && len(concat) > 10 {
		var ini strings.Builder
		for _, p := range parts {
			ini.WriteByte(p[0])
		}
		if ini.Len() >= 2 {
			key = ini.String()
		}
	}
	if len(key) > 10 {
		key = key[:10]
	}
	if key == "" {
		key = "OP"
	}
	if key[0] < 'A' || key[0] > 'Z' {
		key = "P" + key
		if len(key) > 10 {
			key = key[:10]
		}
	}
	if len(key) < 2 {
		key += "P"
	}
	return key
}

// opPriorityMap maps OpenProject priorities by well-known names, otherwise by relative position.
func opPriorityMap(prios []opPriority) map[int64]string {
	out := map[int64]string{}
	sorted := append([]opPriority(nil), prios...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Position < sorted[j].Position })
	scale := []string{"lowest", "low", "medium", "high", "highest"}
	for i, p := range sorted {
		n := strings.ToLower(p.Name)
		switch {
		case strings.Contains(n, "immediate"), strings.Contains(n, "urgent"), strings.Contains(n, "critical"),
			strings.Contains(n, "sofort"), strings.Contains(n, "dringend"), strings.Contains(n, "kritisch"), strings.Contains(n, "blocker"):
			out[p.ID] = "highest"
		case strings.Contains(n, "highest"):
			out[p.ID] = "highest"
		case strings.Contains(n, "lowest"):
			out[p.ID] = "lowest"
		case strings.Contains(n, "high"), strings.Contains(n, "hoch"):
			out[p.ID] = "high"
		case strings.Contains(n, "normal"), strings.Contains(n, "medium"), strings.Contains(n, "mittel"):
			out[p.ID] = "medium"
		case strings.Contains(n, "low"), strings.Contains(n, "niedrig"):
			out[p.ID] = "low"
		default:
			if len(sorted) == 1 {
				out[p.ID] = "medium"
				continue
			}
			idx := int(math.Round(float64(i) / float64(len(sorted)-1) * 4))
			out[p.ID] = scale[idx]
		}
	}
	return out
}

// opSprintStates assigns planned/active/closed to versions imported as sprints. At most one is active.
func opSprintStates(versions map[int64]opVersion, order []int64, asSprint map[int64]bool, today string) map[int64]string {
	states := map[int64]string{}
	var activeCandidates []int64
	for _, id := range order {
		if !asSprint[id] {
			continue
		}
		v := versions[id]
		switch {
		case v.Status == "closed":
			states[id] = "closed"
		case v.EndDate != "" && v.EndDate < today:
			states[id] = "closed"
		case v.StartDate != "" && v.StartDate <= today && (v.EndDate == "" || v.EndDate >= today):
			activeCandidates = append(activeCandidates, id)
		default:
			states[id] = "planned"
		}
	}
	if len(activeCandidates) > 0 {
		// the most recently started sprint is the active one; overlapping older ones stay planned
		sort.Slice(activeCandidates, func(i, j int) bool {
			return versions[activeCandidates[i]].StartDate > versions[activeCandidates[j]].StartDate
		})
		states[activeCandidates[0]] = "active"
		for _, id := range activeCandidates[1:] {
			states[id] = "planned"
		}
	}
	return states
}

// opFlattenHierarchy keeps one level of parent/child. Children of children become "relates" links.
func opFlattenHierarchy(parentOf map[int64]int64, imported map[int64]*opWorkPackage) (parent map[int64]int64, links []importer.Link, deep, missing int) {
	parent = map[int64]int64{}
	ids := make([]int64, 0, len(parentOf))
	for id := range parentOf {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if _, ok := imported[id]; !ok {
			continue
		}
		p := parentOf[id]
		if _, ok := imported[p]; !ok {
			missing++
			continue
		}
		if gp, hasGrand := parentOf[p]; hasGrand {
			if _, gpImported := imported[gp]; gpImported {
				deep++
				links = append(links, importer.Link{Type: "relates", SourceID: idStr(id), TargetID: idStr(p)})
				continue
			}
		}
		parent[id] = p
	}
	return parent, links, deep, missing
}

// opMapRelations converts OpenProject relations to Kanban link types. Returns links and the number skipped
// because one end is not imported.
func opMapRelations(rels []opRelation, imported map[int64]*opWorkPackage) ([]importer.Link, int) {
	var out []importer.Link
	outside := 0
	seen := map[int64]bool{}
	for _, r := range rels {
		if r.ID != 0 {
			if seen[r.ID] {
				continue
			}
			seen[r.ID] = true
		}
		_, from, ok1 := hrefID(r.Links.From.Href)
		_, to, ok2 := hrefID(r.Links.To.Href)
		if !ok1 || !ok2 || from == to {
			continue
		}
		if imported[from] == nil || imported[to] == nil {
			outside++
			continue
		}
		f, t := idStr(from), idStr(to)
		switch strings.ToLower(r.Type) {
		case "blocks":
			out = append(out, importer.Link{Type: "blocks", SourceID: f, TargetID: t})
		case "blocked":
			out = append(out, importer.Link{Type: "blocks", SourceID: t, TargetID: f})
		case "duplicates":
			out = append(out, importer.Link{Type: "duplicates", SourceID: f, TargetID: t})
		case "duplicated":
			out = append(out, importer.Link{Type: "duplicates", SourceID: t, TargetID: f})
		default: // relates, follows, precedes, includes, partof, requires, required, …
			out = append(out, importer.Link{Type: "relates", SourceID: f, TargetID: t})
		}
	}
	return out, outside
}

// dedupeImportLinks removes duplicates; "relates" is undirected.
func dedupeImportLinks(links []importer.Link) []importer.Link {
	seen := map[string]bool{}
	var out []importer.Link
	for _, l := range links {
		a, b := l.SourceID, l.TargetID
		if l.Type == "relates" && b < a {
			a, b = b, a
		}
		k := l.Type + "|" + a + "|" + b
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, l)
	}
	return out
}

var isoDurationRe = regexp.MustCompile(`^P(?:(\d+(?:\.\d+)?)W)?(?:(\d+(?:\.\d+)?)D)?(?:T(?:(\d+(?:\.\d+)?)H)?(?:(\d+(?:\.\d+)?)M)?(?:(\d+(?:\.\d+)?)S)?)?$`)

// parseISODurationHours parses ISO-8601 durations like "PT5H30M" or "P1DT2H" into hours (1 day = 24 h).
func parseISODurationHours(s string) (float64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	m := isoDurationRe.FindStringSubmatch(s)
	if m == nil || s == "P" || s == "PT" {
		return 0, fmt.Errorf("invalid duration %q", s)
	}
	f := func(v string) float64 {
		if v == "" {
			return 0
		}
		x, _ := strconv.ParseFloat(v, 64)
		return x
	}
	return f(m[1])*7*24 + f(m[2])*24 + f(m[3]) + f(m[4])/60 + f(m[5])/3600, nil
}

var (
	opMentionRe  = regexp.MustCompile(`(?is)<mention\b([^>]*)>(.*?)</mention>`)
	opAttrRe     = regexp.MustCompile(`(?i)\b(data-[a-z-]+|src|alt)\s*=\s*"([^"]*)"`)
	opImgRe      = regexp.MustCompile(`(?is)<img\b([^>]*)/?>`)
	opBrRe       = regexp.MustCompile(`(?i)<br\s*/?>`)
	opBlockTagRe = regexp.MustCompile(`(?i)</?(p|div|figure|figcaption)\b[^>]*>`)
	opInlineRe   = regexp.MustCompile(`(?i)</?(span|u|ins|font|macro)\b[^>]*>`)
	opManyNLRe   = regexp.MustCompile(`\n{3,}`)
)

func opAttrs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range opAttrRe.FindAllStringSubmatch(s, -1) {
		out[strings.ToLower(m[1])] = html.UnescapeString(m[2])
	}
	return out
}

// cleanOPMarkdown converts OpenProject's Markdown (CKEditor output with some HTML) into plain Markdown:
// user mentions → @login (or the visible name), work package mentions → KEY-123, images → Markdown images,
// line breaks and wrapper tags removed. Code blocks are left untouched.
func cleanOPMarkdown(s string, loginOf func(int64) (string, bool), key string) string {
	if s == "" {
		return ""
	}
	var out strings.Builder
	lines := strings.SplitAfter(s, "\n")
	inFence := false
	var chunk strings.Builder
	flush := func() {
		out.WriteString(opCleanChunk(chunk.String(), loginOf, key))
		chunk.Reset()
	}
	for _, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			if !inFence {
				flush()
			}
			inFence = !inFence
			out.WriteString(ln)
			continue
		}
		if inFence {
			out.WriteString(ln)
			continue
		}
		chunk.WriteString(ln)
	}
	flush()
	return strings.TrimSpace(opManyNLRe.ReplaceAllString(out.String(), "\n\n"))
}

func opCleanChunk(s string, loginOf func(int64) (string, bool), key string) string {
	s = opMentionRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := opMentionRe.FindStringSubmatch(m)
		attrs := opAttrs(sub[1])
		text := strings.TrimSpace(html.UnescapeString(stripTags(sub[2])))
		if t := attrs["data-text"]; t != "" {
			text = t
		}
		switch attrs["data-type"] {
		case "user":
			if id, err := strconv.ParseInt(attrs["data-id"], 10, 64); err == nil && loginOf != nil {
				if login, ok := loginOf(id); ok {
					return "@" + login
				}
			}
			if !strings.HasPrefix(text, "@") {
				text = "@" + text
			}
			return text
		case "work_package":
			if id := attrs["data-id"]; id != "" {
				return key + "-" + id
			}
			return strings.TrimPrefix(text, "#")
		}
		return text
	})
	s = opImgRe.ReplaceAllStringFunc(s, func(m string) string {
		attrs := opAttrs(m)
		src := attrs["src"]
		if src == "" {
			return ""
		}
		alt := attrs["alt"]
		if alt == "" {
			alt = "image"
		}
		return fmt.Sprintf("![%s](%s)", alt, src)
	})
	s = opBrRe.ReplaceAllString(s, "\n")
	s = opBlockTagRe.ReplaceAllString(s, "\n")
	s = opInlineRe.ReplaceAllString(s, "")
	return s
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string { return tagRe.ReplaceAllString(s, "") }
