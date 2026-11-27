// Package jira imports one Jira project (Cloud REST v3 / Server & Data Center REST v2)
// into an importer.Bundle. It never touches the database.
package jira

// Jira import adapter: Jira Cloud (REST v3 / v2) and Jira Server / Data Center (REST v2).
//
//   kanban import jira --url https://firma.atlassian.net --email ich@firma.de --project ABC   (token via JIRA_TOKEN)
//   kanban import jira --url https://jira.firma.de --project ABC                               (PAT via JIRA_TOKEN)
//
// The adapter only reads from Jira and maps everything into an *importer.Bundle (see import_model.go).

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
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
	"time"
)

func init() {
	importer.Register(importer.SourceFactory{
		Name:  "jira",
		Usage: "Jira Cloud or Server/Data Center via the REST API (one project per run)",
		Flags: jiraFlags,
	})
}

type Config struct {
	BaseURL string // https://firma.atlassian.net or https://jira.firma.de[/context]
	Email   string // Cloud: account e-mail (Basic auth with API token); empty → token is a PAT (Bearer)
	Token   string
	Project string // project key, e.g. ABC
	JQL     string // optional extra filter, ANDed with the project
	Since   string // optional YYYY-MM-DD: only issues updated since
	API     string // auto | 2 | 3
}

func jiraFlags(fs *flag.FlagSet) func() (importer.Source, error) {
	var c Config
	var tokenFile string
	fs.StringVar(&c.BaseURL, "url", "", "Jira URL, e.g. https://example.atlassian.net or https://jira.example.com")
	fs.StringVar(&c.Email, "email", "", "Jira Cloud: account e-mail for the API token (omit for Server/Data Center with a PAT)")
	fs.StringVar(&c.Token, "token", "", "API token (Cloud) or personal access token (Server/DC) — prefer JIRA_TOKEN or --token-file")
	fs.StringVar(&tokenFile, "token-file", "", "read the token from this file")
	fs.StringVar(&c.Project, "project", "", "Jira project key, e.g. ABC (required)")
	fs.StringVar(&c.JQL, "jql", "", "optional extra JQL filter (ANDed with the project)")
	fs.StringVar(&c.Since, "since", "", "optional: only issues updated since YYYY-MM-DD")
	fs.StringVar(&c.API, "api", "auto", "REST API version: auto | 2 | 3 (3 is Jira Cloud only)")
	return func() (importer.Source, error) {
		if c.Token == "" && tokenFile != "" {
			b, err := os.ReadFile(tokenFile)
			if err != nil {
				return nil, fmt.Errorf("--token-file: %w", err)
			}
			c.Token = strings.TrimSpace(string(b))
		}
		if c.Token == "" {
			c.Token = strings.TrimSpace(os.Getenv("JIRA_TOKEN"))
		}
		return NewSource(c)
	}
}

// errJiraRedirect marks a refused redirect; it is permanent and never retried.
var errJiraRedirect = errors.New("refusing redirect to a foreign host")

var (
	jiraProjectKeyRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,254}$`)
	jiraDateRe       = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

const (
	jiraPageSize     = 100
	jiraMaxJSONBytes = 64 << 20 // per response
	jiraReqTimeout   = 90 * time.Second
	jiraMaxRetries   = 5
)

type Source struct {
	cfg    Config
	base   *url.URL
	auth   string // Authorization header value — never logged
	client *http.Client
	sleep  func(ctx context.Context, d time.Duration) error

	// resolved during Fetch
	api   string // "2" | "3"
	cloud bool
	logf  func(format string, args ...any)
	f     jiraFieldIDs

	warnings []string
}

func NewSource(c Config) (*Source, error) {
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	c.Project = strings.ToUpper(strings.TrimSpace(c.Project))
	c.API = strings.TrimSpace(c.API)
	if c.API == "" {
		c.API = "auto"
	}
	switch {
	case c.BaseURL == "":
		return nil, errors.New("jira: --url is required")
	case c.Project == "":
		return nil, errors.New("jira: --project is required (Jira project key, e.g. ABC)")
	case !jiraProjectKeyRe.MatchString(c.Project):
		return nil, fmt.Errorf("jira: invalid project key %q", c.Project)
	case c.Token == "":
		return nil, errors.New("jira: no token: set JIRA_TOKEN, --token-file or --token")
	case c.Since != "" && !jiraDateRe.MatchString(c.Since):
		return nil, errors.New("jira: --since must be YYYY-MM-DD")
	case c.API != "auto" && c.API != "2" && c.API != "3":
		return nil, errors.New("jira: --api must be auto, 2 or 3")
	}
	u, err := url.Parse(strings.TrimRight(c.BaseURL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("jira: invalid --url %q (expected https://host[/path])", c.BaseURL)
	}
	u.RawQuery, u.Fragment = "", ""

	s := &Source{cfg: c, base: u, sleep: jiraSleep}
	if c.Email != "" {
		s.auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(c.Email+":"+c.Token))
	} else {
		s.auth = "Bearer " + c.Token
	}
	s.client = &http.Client{CheckRedirect: s.checkRedirect}
	return s, nil
}

func jiraSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// checkRedirect keeps credentials on the Jira host only. Redirects to Atlassian media hosts
// (attachment downloads on Cloud) are followed without the Authorization header; anything else is refused.
func (s *Source) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	if strings.EqualFold(req.URL.Host, s.base.Host) {
		return nil
	}
	req.Header.Del("Authorization")
	if req.URL.Scheme == "https" && jiraTrustedMediaHost(req.URL.Hostname()) {
		return nil
	}
	return fmt.Errorf("%w %s", errJiraRedirect, req.URL.Host)
}

func jiraTrustedMediaHost(host string) bool {
	host = strings.ToLower(host)
	for _, suffix := range []string{".atlassian.com", ".atlassian.net"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func (s *Source) warnf(format string, args ...any) {
	s.warnings = append(s.warnings, fmt.Sprintf(format, args...))
}

// ---------- HTTP ----------

func (s *Source) apiURL(path string, q url.Values) string {
	u := *s.base
	u.Path = strings.TrimRight(s.base.Path, "/") + path
	if q != nil {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// do performs a request with auth and retries on 429/503 (honoring Retry-After) and network errors.
func (s *Source) do(ctx context.Context, rawURL string) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", s.auth)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "kanban-import/1.0")
		resp, err := s.client.Do(req)
		if err != nil {
			if ctx.Err() != nil || attempt >= jiraMaxRetries || errors.Is(err, errJiraRedirect) {
				return nil, fmt.Errorf("request to %s failed: %w", jiraRedact(rawURL), err)
			}
			if err := s.sleep(ctx, jiraBackoff(attempt)); err != nil {
				return nil, err
			}
			continue
		}
		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt < jiraMaxRetries {
			wait := jiraRetryAfter(resp.Header.Get("Retry-After"), attempt)
			io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			if s.logf != nil {
				s.logf("Jira answered %d, retrying in %s", resp.StatusCode, wait)
			}
			if err := s.sleep(ctx, wait); err != nil {
				return nil, err
			}
			continue
		}
		return resp, nil
	}
}

func jiraBackoff(attempt int) time.Duration {
	return time.Duration(math.Min(30, math.Pow(2, float64(attempt)))) * time.Second
}

func jiraRetryAfter(h string, attempt int) time.Duration {
	if n, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && n >= 0 {
		return time.Duration(min(n, 120)) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil {
		if d := time.Until(t); d > 0 && d < 2*time.Minute {
			return d
		}
	}
	return jiraBackoff(attempt)
}

// jiraRedact drops the query string (JQL, page tokens) from URLs in error messages.
func jiraRedact(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		u.RawQuery, u.User = "", nil
		return u.String()
	}
	return "Jira"
}

type jiraHTTPError struct {
	Status int
	URL    string
	Msg    string
}

func (e *jiraHTTPError) Error() string {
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

func (s *Source) getJSON(ctx context.Context, path string, q url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, jiraReqTimeout)
	defer cancel()
	raw := s.apiURL(path, q)
	resp, err := s.do(ctx, raw)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		return &jiraHTTPError{Status: resp.StatusCode, URL: jiraRedact(raw), Msg: jiraErrorMessages(body)}
	}
	lr := &io.LimitedReader{R: resp.Body, N: jiraMaxJSONBytes + 1}
	if err := json.NewDecoder(lr).Decode(out); err != nil {
		if lr.N <= 0 {
			return fmt.Errorf("jira: response of %s exceeds %d MB", jiraRedact(raw), jiraMaxJSONBytes>>20)
		}
		return fmt.Errorf("jira: invalid JSON from %s: %w", jiraRedact(raw), err)
	}
	return nil
}

func jiraErrorMessages(body []byte) string {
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

// ---------- Jira JSON shapes (only what we use) ----------

type jiraUser struct {
	AccountID    string `json:"accountId"` // Cloud
	Key          string `json:"key"`       // Server
	Name         string `json:"name"`      // Server username
	DisplayName  string `json:"displayName"`
	EmailAddress string `json:"emailAddress"`
	Active       *bool  `json:"active"`
}

func (u *jiraUser) id() string {
	if u == nil {
		return ""
	}
	switch {
	case u.AccountID != "":
		return u.AccountID
	case u.Key != "":
		return u.Key
	}
	return u.Name
}

type jiraStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	StatusCategory struct {
		Key string `json:"key"` // new | indeterminate | done
	} `json:"statusCategory"`
}

type jiraComment struct {
	ID      string          `json:"id"`
	Author  *jiraUser       `json:"author"`
	Body    json.RawMessage `json:"body"` // ADF (v3) or wiki string (v2)
	Created string          `json:"created"`
	Updated string          `json:"updated"`
}

type jiraCommentPage struct {
	Comments   []jiraComment `json:"comments"`
	StartAt    int           `json:"startAt"`
	MaxResults int           `json:"maxResults"`
	Total      int           `json:"total"`
}

type jiraAttachment struct {
	ID       string    `json:"id"`
	Filename string    `json:"filename"`
	Author   *jiraUser `json:"author"`
	Created  string    `json:"created"`
	Size     int64     `json:"size"`
	MimeType string    `json:"mimeType"`
	Content  string    `json:"content"`
}

type jiraIssueRef struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

type jiraLink struct {
	Type struct {
		Name    string `json:"name"`
		Inward  string `json:"inward"`
		Outward string `json:"outward"`
	} `json:"type"`
	InwardIssue  *jiraIssueRef `json:"inwardIssue"`
	OutwardIssue *jiraIssueRef `json:"outwardIssue"`
}

type jiraFields struct {
	Summary     string          `json:"summary"`
	Description json.RawMessage `json:"description"`
	Status      jiraStatus      `json:"status"`
	Priority    *struct {
		Name string `json:"name"`
	} `json:"priority"`
	IssueType struct {
		Name    string `json:"name"`
		Subtask bool   `json:"subtask"`
	} `json:"issuetype"`
	Assignee *jiraUser `json:"assignee"`
	Reporter *jiraUser `json:"reporter"`
	Parent   *struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	} `json:"parent"`
	Created     string   `json:"created"`
	Updated     string   `json:"updated"`
	Labels      []string `json:"labels"`
	FixVersions []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"fixVersions"`
	TimeOriginalEstimate *float64         `json:"timeoriginalestimate"`
	IssueLinks           []jiraLink       `json:"issuelinks"`
	Attachment           []jiraAttachment `json:"attachment"`
	Comment              *jiraCommentPage `json:"comment"`
}

type jiraIssue struct {
	ID     string          `json:"id"`
	Key    string          `json:"key"`
	Fields json.RawMessage `json:"fields"`
}

// jiraFieldIDs are custom field ids discovered via /field (never hard-coded).
type jiraFieldIDs struct {
	Sprint      string
	StoryPoints []string // e.g. "Story Points" (company-managed) and "Story point estimate" (team-managed)
	Rank        string
	EpicLink    string
}

func (f jiraFieldIDs) list() []string {
	var out []string
	for _, id := range append([]string{f.Sprint, f.Rank, f.EpicLink}, f.StoryPoints...) {
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

// ---------- Fetch ----------

func (s *Source) Fetch(ctx context.Context, logf func(format string, args ...any)) (*importer.Bundle, error) {
	s.logf = logf
	if s.logf == nil {
		s.logf = func(string, ...any) {}
	}
	if err := s.detect(ctx); err != nil {
		return nil, err
	}
	s.logf("Jira %s, REST API v%s, project %s", map[bool]string{true: "Cloud", false: "Server/Data Center"}[s.cloud], s.api, s.cfg.Project)

	b := &importer.Bundle{Source: "jira", SourceURL: s.base.String()}

	var proj struct {
		ID          string `json:"id"`
		Key         string `json:"key"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := s.getJSON(ctx, s.v("/project/"+url.PathEscape(s.cfg.Project)), nil, &proj); err != nil {
		return nil, err
	}
	b.Project = importer.Project{ExternalID: proj.ID, Key: proj.Key, Name: proj.Name, Description: strings.TrimSpace(proj.Description)}

	if err := s.discoverFields(ctx); err != nil {
		return nil, err
	}
	statuses, err := s.fetchStatuses(ctx)
	if err != nil {
		return nil, err
	}
	versions, err := s.fetchVersions(ctx)
	if err != nil {
		return nil, err
	}
	b.Versions = versions
	issues, err := s.fetchIssues(ctx)
	if err != nil {
		return nil, err
	}
	s.logf("fetched %d issues", len(issues))

	m := newJiraMapper(s, statuses, versions)
	for _, is := range issues {
		if err := m.addIssue(ctx, is); err != nil {
			return nil, err
		}
	}
	m.finish(b)

	b.Project.UseSprints = len(b.Sprints) > 0 || s.hasScrumBoard(ctx)
	b.Warnings = append(b.Warnings, s.warnings...)
	return b, nil
}

// v builds an API path for the detected version.
func (s *Source) v(path string) string { return "/rest/api/" + s.api + path }

func (s *Source) detect(ctx context.Context) error {
	var info struct {
		DeploymentType string `json:"deploymentType"`
		Version        string `json:"version"`
	}
	err := s.getJSON(ctx, "/rest/api/2/serverInfo", nil, &info)
	switch {
	case err == nil:
		s.cloud = strings.EqualFold(info.DeploymentType, "cloud")
	default:
		var he *jiraHTTPError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403) {
			return err
		}
		if errors.As(err, &he) && he.Status == 404 {
			return fmt.Errorf("jira: %s does not look like a Jira instance (no /rest/api/2/serverInfo) — check --url", s.base)
		}
		// serverInfo unreachable for another reason: fall back to the host name.
		h := strings.ToLower(s.base.Hostname())
		s.cloud = strings.HasSuffix(h, ".atlassian.net") || strings.HasSuffix(h, ".jira.com")
		if !s.cloud {
			return err
		}
	}
	switch s.cfg.API {
	case "3":
		if !s.cloud {
			return errors.New("jira: REST API v3 is only available on Jira Cloud — use --api 2")
		}
		s.api = "3"
	case "2":
		s.api = "2"
	default:
		s.api = map[bool]string{true: "3", false: "2"}[s.cloud]
	}
	return nil
}

func (s *Source) discoverFields(ctx context.Context) error {
	var fields []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Custom bool   `json:"custom"`
		Schema struct {
			Type   string `json:"type"`
			Custom string `json:"custom"`
		} `json:"schema"`
	}
	if err := s.getJSON(ctx, s.v("/field"), nil, &fields); err != nil {
		return err
	}
	for _, f := range fields {
		name := strings.ToLower(strings.TrimSpace(f.Name))
		switch {
		case f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-sprint" || (s.f.Sprint == "" && name == "sprint" && f.Custom):
			if s.f.Sprint == "" || f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-sprint" {
				s.f.Sprint = f.ID
			}
		case f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-lexo-rank" || (s.f.Rank == "" && name == "rank" && f.Custom):
			s.f.Rank = f.ID
		case f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-epic-link":
			s.f.EpicLink = f.ID
		case name == "story points" || name == "story point estimate":
			s.f.StoryPoints = append(s.f.StoryPoints, f.ID)
		}
	}
	return nil
}

type jiraStatusInfo struct {
	importer.Status
	cat   int
	order int
}

func jiraCategoryRank(key string) int {
	switch key {
	case "new":
		return 0
	case "done":
		return 2
	}
	return 1 // indeterminate / unknown
}

func (s *Source) fetchStatuses(ctx context.Context) (map[string]*jiraStatusInfo, error) {
	var types []struct {
		Name     string       `json:"name"`
		Statuses []jiraStatus `json:"statuses"`
	}
	if err := s.getJSON(ctx, s.v("/project/"+url.PathEscape(s.cfg.Project)+"/statuses"), nil, &types); err != nil {
		return nil, err
	}
	out := map[string]*jiraStatusInfo{}
	n := 0
	for _, t := range types {
		for _, st := range t.Statuses {
			if _, ok := out[st.ID]; ok {
				continue
			}
			out[st.ID] = &jiraStatusInfo{
				Status: importer.Status{ExternalID: st.ID, Name: st.Name, IsDone: st.StatusCategory.Key == "done"},
				cat:    jiraCategoryRank(st.StatusCategory.Key),
				order:  n,
			}
			n++
		}
	}
	return out, nil
}

func (s *Source) fetchVersions(ctx context.Context) ([]importer.Version, error) {
	var vs []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		ReleaseDate string `json:"releaseDate"`
		Released    bool   `json:"released"`
	}
	if err := s.getJSON(ctx, s.v("/project/"+url.PathEscape(s.cfg.Project)+"/versions"), nil, &vs); err != nil {
		return nil, err
	}
	out := make([]importer.Version, 0, len(vs))
	for _, v := range vs {
		out = append(out, importer.Version{ExternalID: v.ID, Name: v.Name, Description: v.Description, ReleaseDate: jiraDate(v.ReleaseDate), Released: v.Released})
	}
	return out, nil
}

func (s *Source) jql() string {
	q := fmt.Sprintf(`project = "%s"`, s.cfg.Project)
	if s.cfg.Since != "" {
		q += fmt.Sprintf(` AND updated >= "%s"`, s.cfg.Since)
	}
	if extra := strings.TrimSpace(s.cfg.JQL); extra != "" {
		q += " AND (" + extra + ")"
	}
	return q + " ORDER BY created ASC"
}

func (s *Source) fieldList() string {
	f := []string{"summary", "description", "status", "priority", "issuetype", "assignee", "reporter", "parent",
		"created", "updated", "labels", "fixVersions", "timeoriginalestimate", "issuelinks", "attachment", "comment"}
	return strings.Join(append(f, s.f.list()...), ",")
}

func (s *Source) fetchIssues(ctx context.Context) ([]jiraIssue, error) {
	var all []jiraIssue
	progress := func() { s.logf("… %d issues fetched", len(all)) }
	q := url.Values{"jql": {s.jql()}, "fields": {s.fieldList()}, "maxResults": {strconv.Itoa(jiraPageSize)}}
	if s.cloud {
		// Cloud: /search/jql with nextPageToken (the classic /search endpoint is deprecated there).
		token := ""
		for page := 0; page < 100000; page++ {
			if token != "" {
				q.Set("nextPageToken", token)
			}
			var res struct {
				Issues        []jiraIssue `json:"issues"`
				NextPageToken string      `json:"nextPageToken"`
				IsLast        *bool       `json:"isLast"`
			}
			if err := s.getJSON(ctx, s.v("/search/jql"), q, &res); err != nil {
				return nil, err
			}
			all = append(all, res.Issues...)
			if len(res.Issues) > 0 {
				progress()
			}
			if res.NextPageToken == "" || (res.IsLast != nil && *res.IsLast) || len(res.Issues) == 0 {
				return all, nil
			}
			token = res.NextPageToken
		}
		return all, nil
	}
	// Server / Data Center: classic startAt pagination.
	for startAt := 0; ; {
		q.Set("startAt", strconv.Itoa(startAt))
		var res struct {
			StartAt int         `json:"startAt"`
			Total   int         `json:"total"`
			Issues  []jiraIssue `json:"issues"`
		}
		if err := s.getJSON(ctx, s.v("/search"), q, &res); err != nil {
			return nil, err
		}
		all = append(all, res.Issues...)
		if len(res.Issues) > 0 {
			progress()
		}
		startAt += len(res.Issues)
		if len(res.Issues) == 0 || startAt >= res.Total {
			return all, nil
		}
	}
}

func (s *Source) fetchAllComments(ctx context.Context, key string, first *jiraCommentPage) ([]jiraComment, error) {
	if first == nil {
		return nil, nil
	}
	out := append([]jiraComment{}, first.Comments...)
	if first.Total <= len(out) {
		return out, nil
	}
	seen := map[string]bool{}
	for _, c := range out {
		seen[c.ID] = true
	}
	// The embedded list holds the first page; fetch the rest from the comment endpoint.
	for startAt := len(out); startAt < first.Total; {
		var page jiraCommentPage
		q := url.Values{"startAt": {strconv.Itoa(startAt)}, "maxResults": {strconv.Itoa(jiraPageSize)}}
		if err := s.getJSON(ctx, s.v("/issue/"+url.PathEscape(key)+"/comment"), q, &page); err != nil {
			return nil, err
		}
		if len(page.Comments) == 0 {
			break
		}
		for _, c := range page.Comments {
			if !seen[c.ID] {
				seen[c.ID] = true
				out = append(out, c)
			}
		}
		startAt += len(page.Comments)
		if page.Total > first.Total {
			first.Total = page.Total
		}
	}
	return out, nil
}

func (s *Source) hasScrumBoard(ctx context.Context) bool {
	var res struct {
		Values []json.RawMessage `json:"values"`
	}
	q := url.Values{"projectKeyOrId": {s.cfg.Project}, "type": {"scrum"}, "maxResults": {"1"}}
	if err := s.getJSON(ctx, "/rest/agile/1.0/board", q, &res); err != nil {
		return false // Agile API missing or not permitted: no sprints
	}
	return len(res.Values) > 0
}

// attachmentFetcher downloads an attachment; credentials are only sent to the Jira host itself.
func (s *Source) attachmentFetcher(content string) func(ctx context.Context) (io.ReadCloser, error) {
	return func(ctx context.Context) (io.ReadCloser, error) {
		u, err := url.Parse(content)
		if err != nil {
			return nil, fmt.Errorf("jira: invalid attachment URL")
		}
		if !u.IsAbs() {
			u = s.base.ResolveReference(u)
		}
		if !strings.EqualFold(u.Host, s.base.Host) || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, fmt.Errorf("jira: attachment URL on foreign host %s refused", u.Host)
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		resp, err := s.do(ctx, u.String())
		if err != nil {
			cancel()
			return nil, err
		}
		if resp.StatusCode >= 400 {
			resp.Body.Close()
			cancel()
			return nil, &jiraHTTPError{Status: resp.StatusCode, URL: jiraRedact(u.String())}
		}
		return &jiraCancelReadCloser{ReadCloser: resp.Body, cancel: cancel}, nil
	}
}

type jiraCancelReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *jiraCancelReadCloser) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

// ---------- mapping ----------

type jiraSprintVal struct {
	ID           string
	Name         string
	State        string // active | planned | closed
	Goal         string
	StartDate    string
	EndDate      string
	CompleteDate string
}

type jiraMapper struct {
	s        *Source
	statuses map[string]*jiraStatusInfo
	versions map[string]bool

	users   map[string]*importer.User
	sprints map[string]*importer.Sprint
	issues  []importer.Issue
	rank    map[string]string // issue id → lexorank
	byKey   map[string]string // key → id
	epicFor map[string]string // child id → epic key (legacy Epic Link)
	links   []importer.Link
	linkSet map[string]bool

	rawSP   map[string]*float64 // issue id → story points
	rawTime map[string]*float64 // issue id → original estimate (seconds)

	unknownPriorities map[string]bool
	multiVersions     int
	epicChildren      int
	droppedParents    int
}

func newJiraMapper(s *Source, statuses map[string]*jiraStatusInfo, versions []importer.Version) *jiraMapper {
	m := &jiraMapper{
		s: s, statuses: statuses, versions: map[string]bool{},
		users: map[string]*importer.User{}, sprints: map[string]*importer.Sprint{}, rank: map[string]string{},
		byKey: map[string]string{}, epicFor: map[string]string{}, linkSet: map[string]bool{},
		rawSP: map[string]*float64{}, rawTime: map[string]*float64{}, unknownPriorities: map[string]bool{},
	}
	for _, v := range versions {
		m.versions[v.ExternalID] = true
	}
	return m
}

func (m *jiraMapper) user(u *jiraUser) string {
	id := u.id()
	if id == "" {
		return ""
	}
	if _, ok := m.users[id]; !ok {
		active := true
		if u.Active != nil {
			active = *u.Active
		}
		m.users[id] = &importer.User{ExternalID: id, Name: u.DisplayName, Email: strings.TrimSpace(u.EmailAddress), Username: u.Name, Active: active}
	} else if m.users[id].Email == "" && u.EmailAddress != "" {
		m.users[id].Email = strings.TrimSpace(u.EmailAddress)
	}
	return id
}

func (m *jiraMapper) text(raw json.RawMessage) string {
	if m.s.api == "3" {
		return jiraADFToMarkdown(raw)
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return jiraWikiToMarkdown(str)
	}
	return jiraADFToMarkdown(raw) // some v2 fields may still carry ADF on Cloud
}

func (m *jiraMapper) addIssue(ctx context.Context, is jiraIssue) error {
	var f jiraFields
	if err := json.Unmarshal(is.Fields, &f); err != nil {
		return fmt.Errorf("jira: issue %s: %w", is.Key, err)
	}
	var custom map[string]json.RawMessage
	_ = json.Unmarshal(is.Fields, &custom)

	m.byKey[is.Key] = is.ID
	st, ok := m.statuses[f.Status.ID]
	if !ok && f.Status.ID != "" { // status not listed for the project (e.g. changed workflow): add it
		st = &jiraStatusInfo{
			Status: importer.Status{ExternalID: f.Status.ID, Name: f.Status.Name, IsDone: f.Status.StatusCategory.Key == "done"},
			cat:    jiraCategoryRank(f.Status.StatusCategory.Key),
			order:  len(m.statuses),
		}
		m.statuses[f.Status.ID] = st
	}

	prio := ""
	if f.Priority != nil {
		prio = f.Priority.Name
	}
	mapped, known := jiraPriority(prio)
	if !known && !m.unknownPriorities[prio] {
		m.unknownPriorities[prio] = true
	}

	out := importer.Issue{
		ExternalID:  is.ID,
		Key:         is.Key,
		Number:      jiraKeyNumber(is.Key),
		Title:       strings.TrimSpace(f.Summary),
		Description: m.text(f.Description),
		StatusID:    f.Status.ID,
		Priority:    mapped,
		Type:        f.IssueType.Name,
		AssigneeID:  m.user(f.Assignee),
		ReporterID:  m.user(f.Reporter),
		Labels:      f.Labels,
		CreatedAt:   jiraTime(f.Created),
		UpdatedAt:   jiraTime(f.Updated),
	}
	if out.Title == "" {
		out.Title = is.Key
	}

	// hierarchy: only real subtasks become subtasks; epics / other parents become "relates" links
	if f.Parent != nil && f.Parent.ID != "" {
		if f.IssueType.Subtask {
			out.ParentID = f.Parent.ID
		} else {
			m.addLink("relates", is.ID, f.Parent.ID)
			m.epicChildren++
		}
	}
	if m.s.f.EpicLink != "" {
		var epicKey string
		if json.Unmarshal(custom[m.s.f.EpicLink], &epicKey) == nil && epicKey != "" {
			m.epicFor[is.ID] = epicKey
		}
	}

	// versions
	if len(f.FixVersions) > 0 {
		if m.versions[f.FixVersions[0].ID] {
			out.VersionID = f.FixVersions[0].ID
		}
		if len(f.FixVersions) > 1 {
			m.multiVersions++
		}
	}

	// sprints
	if m.s.f.Sprint != "" {
		if vals := parseJiraSprints(custom[m.s.f.Sprint]); len(vals) > 0 {
			for _, v := range vals {
				if _, ok := m.sprints[v.ID]; !ok {
					m.sprints[v.ID] = &importer.Sprint{ExternalID: v.ID, Name: v.Name, Goal: v.Goal, State: v.State,
						StartDate: jiraDate(v.StartDate), EndDate: jiraDate(v.EndDate), ClosedAt: jiraTime(v.CompleteDate)}
				}
			}
			out.SprintID = pickJiraSprint(vals).ID
		}
	}

	// estimates (unit decided in finish)
	for _, id := range m.s.f.StoryPoints {
		var sp *float64
		if json.Unmarshal(custom[id], &sp) == nil && sp != nil {
			m.rawSP[is.ID] = sp
			break
		}
	}
	if f.TimeOriginalEstimate != nil && *f.TimeOriginalEstimate > 0 {
		m.rawTime[is.ID] = f.TimeOriginalEstimate
	}
	if m.s.f.Rank != "" {
		var r string
		if json.Unmarshal(custom[m.s.f.Rank], &r) == nil {
			m.rank[is.ID] = r
		}
	}

	// links (resolved against imported issues in finish)
	for _, l := range f.IssueLinks {
		typ := jiraLinkType(l.Type.Name, l.Type.Outward)
		switch {
		case l.OutwardIssue != nil: // this issue <outward> other   e.g. A blocks B
			m.addLink(typ, is.ID, l.OutwardIssue.ID)
		case l.InwardIssue != nil: // other <outward> this issue    e.g. B is blocked by A → A blocks B
			m.addLink(typ, l.InwardIssue.ID, is.ID)
		}
	}

	comments, err := m.s.fetchAllComments(ctx, is.Key, f.Comment)
	if err != nil {
		return err
	}
	for _, c := range comments {
		ic := importer.Comment{ExternalID: c.ID, AuthorID: m.user(c.Author), Body: m.text(c.Body), CreatedAt: jiraTime(c.Created), UpdatedAt: jiraTime(c.Updated)}
		if c.Author != nil {
			ic.AuthorName = c.Author.DisplayName
		}
		out.Comments = append(out.Comments, ic)
	}
	for _, a := range f.Attachment {
		out.Attachments = append(out.Attachments, importer.Attachment{
			ExternalID: a.ID, Filename: a.Filename, Mime: a.MimeType, Size: a.Size,
			AuthorID: m.user(a.Author), CreatedAt: jiraTime(a.Created), Fetch: m.s.attachmentFetcher(a.Content),
		})
	}
	m.issues = append(m.issues, out)
	return nil
}

func (m *jiraMapper) addLink(typ, src, dst string) {
	if src == "" || dst == "" || src == dst {
		return
	}
	k := typ + "|" + src + "|" + dst
	if typ == "relates" && src > dst { // undirected
		k = typ + "|" + dst + "|" + src
	}
	if m.linkSet[k] {
		return
	}
	m.linkSet[k] = true
	m.links = append(m.links, importer.Link{Type: typ, SourceID: src, TargetID: dst})
}

func (m *jiraMapper) finish(b *importer.Bundle) {
	present := map[string]bool{}
	for _, is := range m.issues {
		present[is.ExternalID] = true
	}

	// legacy Epic Link → relates link to the epic (when the epic is part of the import)
	for child, epicKey := range m.epicFor {
		if epicID, ok := m.byKey[epicKey]; ok {
			before := len(m.links)
			m.addLink("relates", child, epicID)
			if len(m.links) > before {
				m.epicChildren++
			}
		}
	}

	// estimation unit: story points win, else original estimates in hours
	unit := "points"
	if len(m.rawSP) == 0 && len(m.rawTime) > 0 {
		unit = "hours"
	}
	b.Project.Estimation = unit

	for i := range m.issues {
		is := &m.issues[i]
		if is.ParentID != "" && !present[is.ParentID] {
			is.ParentID = ""
			m.droppedParents++
		}
		if unit == "points" {
			is.Estimate = m.rawSP[is.ExternalID]
		} else if t := m.rawTime[is.ExternalID]; t != nil {
			h := math.Round(*t/3600*100) / 100
			is.Estimate = &h
		}
	}

	// order: lexorank where present, then creation order
	created := map[string]int{}
	for i, is := range m.issues {
		created[is.ExternalID] = i
	}
	order := append([]importer.Issue{}, m.issues...)
	sort.SliceStable(order, func(i, j int) bool {
		ri, rj := m.rank[order[i].ExternalID], m.rank[order[j].ExternalID]
		if (ri == "") != (rj == "") {
			return ri != "" // ranked issues first
		}
		if ri != rj {
			return ri < rj
		}
		return created[order[i].ExternalID] < created[order[j].ExternalID]
	})
	pos := map[string]int{}
	for i, is := range order {
		pos[is.ExternalID] = i
	}
	for i := range m.issues {
		m.issues[i].Rank = pos[m.issues[i].ExternalID]
	}
	b.Issues = m.issues

	// links between imported issues only
	for _, l := range m.links {
		if present[l.SourceID] && present[l.TargetID] {
			b.Links = append(b.Links, l)
		}
	}

	// statuses in board order: category (to do → in progress → done), then first appearance
	sts := make([]*jiraStatusInfo, 0, len(m.statuses))
	for _, st := range m.statuses {
		sts = append(sts, st)
	}
	sort.Slice(sts, func(i, j int) bool {
		if sts[i].cat != sts[j].cat {
			return sts[i].cat < sts[j].cat
		}
		return sts[i].order < sts[j].order
	})
	for i, st := range sts {
		st.Position = i
		b.Statuses = append(b.Statuses, st.Status)
	}

	// sprints: ordered by start date / name for stable output
	for _, sp := range m.sprints {
		b.Sprints = append(b.Sprints, *sp)
	}
	sort.SliceStable(b.Sprints, func(i, j int) bool {
		a, c := b.Sprints[i], b.Sprints[j]
		if a.StartDate != c.StartDate {
			return a.StartDate != "" && (c.StartDate == "" || a.StartDate < c.StartDate)
		}
		return a.Name < c.Name
	})

	// users
	noEmail := 0
	for _, u := range m.users {
		b.Users = append(b.Users, *u)
		if u.Email == "" {
			noEmail++
		}
	}
	sort.Slice(b.Users, func(i, j int) bool { return b.Users[i].Name < b.Users[j].Name })

	// warnings
	if noEmail > 0 {
		m.s.warnf("%d of %d Jira users have no visible e-mail address (Jira Cloud privacy settings) — they can only be matched by name/username", noEmail, len(m.users))
	}
	if len(m.unknownPriorities) > 0 {
		names := make([]string, 0, len(m.unknownPriorities))
		for n := range m.unknownPriorities {
			names = append(names, fmt.Sprintf("%q", n))
		}
		sort.Strings(names)
		m.s.warnf("unknown Jira priorities mapped to medium: %s", strings.Join(names, ", "))
	}
	if m.multiVersions > 0 {
		m.s.warnf("%d issues have several fix versions — only the first one is imported", m.multiVersions)
	}
	if m.epicChildren > 0 {
		m.s.warnf("%d issues belong to an epic/parent that is not a sub-task parent — imported as \"relates\" links (only one subtask level is supported)", m.epicChildren)
	}
	if m.droppedParents > 0 {
		m.s.warnf("%d sub-tasks reference a parent outside the import (filter) — imported as normal issues", m.droppedParents)
	}
}

// ---------- small helpers ----------

func jiraPriority(name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "highest", "blocker", "critical", "urgent", "showstopper":
		return "highest", true
	case "high", "major":
		return "high", true
	case "medium", "normal", "":
		return "medium", true
	case "low", "minor":
		return "low", true
	case "lowest", "trivial":
		return "lowest", true
	}
	return "medium", false
}

func jiraLinkType(name, outward string) string {
	n := strings.ToLower(name + " " + outward)
	switch {
	case strings.Contains(n, "block"):
		return "blocks"
	case strings.Contains(n, "duplicat"):
		return "duplicates"
	}
	return "relates"
}

func jiraKeyNumber(key string) int64 {
	i := strings.LastIndex(key, "-")
	if i < 0 {
		return 0
	}
	n, err := strconv.ParseInt(key[i+1:], 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

var jiraTimeLayouts = []string{
	"2006-01-02T15:04:05.000-0700",
	"2006-01-02T15:04:05-0700",
	time.RFC3339Nano,
	time.RFC3339,
}

// jiraTime converts Jira timestamps ("2024-01-15T09:30:00.000+0100") to RFC3339 UTC.
func jiraTime(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "<null>" {
		return ""
	}
	for _, l := range jiraTimeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

// jiraDate returns YYYY-MM-DD for dates and timestamps ("" when unknown).
func jiraDate(s string) string {
	s = strings.TrimSpace(s)
	if jiraDateRe.MatchString(s) {
		return s
	}
	if t := jiraTime(s); t != "" {
		return t[:10]
	}
	if len(s) >= 10 && jiraDateRe.MatchString(s[:10]) {
		return s[:10]
	}
	return ""
}

func jiraSprintState(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "active":
		return "active"
	case "closed":
		return "closed"
	}
	return "planned" // future
}

// parseJiraSprints reads the sprint custom field: an array of objects (Cloud, newer DC)
// or of legacy strings "com.atlassian.greenhopper.service.sprint.Sprint@1a2b[id=1,rapidViewId=2,state=CLOSED,name=Sprint 1,…]".
func parseJiraSprints(raw json.RawMessage) []jiraSprintVal {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	var out []jiraSprintVal
	for _, it := range items {
		var obj struct {
			ID           json.Number `json:"id"`
			Name         string      `json:"name"`
			State        string      `json:"state"`
			Goal         string      `json:"goal"`
			StartDate    string      `json:"startDate"`
			EndDate      string      `json:"endDate"`
			CompleteDate string      `json:"completeDate"`
		}
		if err := json.Unmarshal(it, &obj); err == nil && obj.ID != "" {
			out = append(out, jiraSprintVal{ID: obj.ID.String(), Name: obj.Name, State: jiraSprintState(obj.State), Goal: obj.Goal,
				StartDate: obj.StartDate, EndDate: obj.EndDate, CompleteDate: obj.CompleteDate})
			continue
		}
		var str string
		if json.Unmarshal(it, &str) == nil {
			if v, ok := parseLegacyJiraSprint(str); ok {
				out = append(out, v)
			}
		}
	}
	return out
}

var jiraSprintKeyRe = regexp.MustCompile(`,(id|rapidViewId|state|name|goal|startDate|endDate|completeDate|activatedDate|sequence|autoStartStop|synced|incompleteIssuesDestinationId)=`)

func parseLegacyJiraSprint(s string) (jiraSprintVal, bool) {
	open, end := strings.Index(s, "["), strings.LastIndex(s, "]")
	if open < 0 || end <= open {
		return jiraSprintVal{}, false
	}
	body := "," + s[open+1:end]
	idx := jiraSprintKeyRe.FindAllStringSubmatchIndex(body, -1)
	kv := map[string]string{}
	for i, m := range idx {
		stop := len(body)
		if i+1 < len(idx) {
			stop = idx[i+1][0]
		}
		v := body[m[1]:stop]
		if v == "<null>" {
			v = ""
		}
		kv[body[m[2]:m[3]]] = v
	}
	if kv["id"] == "" {
		return jiraSprintVal{}, false
	}
	return jiraSprintVal{ID: kv["id"], Name: kv["name"], State: jiraSprintState(kv["state"]), Goal: kv["goal"],
		StartDate: kv["startDate"], EndDate: kv["endDate"], CompleteDate: kv["completeDate"]}, true
}

// pickJiraSprint chooses the sprint an issue belongs to now: active, then future, else the last one.
func pickJiraSprint(vals []jiraSprintVal) jiraSprintVal {
	for _, st := range []string{"active", "planned"} {
		for i := len(vals) - 1; i >= 0; i-- {
			if vals[i].State == st {
				return vals[i]
			}
		}
	}
	return vals[len(vals)-1]
}
