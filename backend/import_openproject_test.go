package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const opTestToken = "secret-token"

// opFake emulates the OpenProject API v3 for one project, plus an "object storage" host.
type opFake struct {
	t        *testing.T
	api      *httptest.Server
	storage  *httptest.Server
	routes   map[string]json.RawMessage
	wps      []json.RawMessage
	closed   map[int64]bool
	pageSize int

	mu              sync.Mutex
	paths           []string
	storageSawAuth  atomic.Bool
	storageRequests atomic.Int32
	failStatuses    atomic.Int32 // number of 429 responses before /statuses succeeds
}

func newOPFake(t *testing.T) *opFake {
	t.Helper()
	raw, err := os.ReadFile("testdata/openproject/api.json")
	if err != nil {
		t.Fatal(err)
	}
	f := &opFake{t: t, pageSize: 3, closed: map[int64]bool{}}
	f.storage = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.storageRequests.Add(1)
		if r.Header.Get("Authorization") != "" {
			f.storageSawAuth.Store(true)
		}
		if r.URL.Path == "/bucket/log.txt" {
			io.WriteString(w, "hello world")
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(f.storage.Close)
	raw = []byte(strings.ReplaceAll(string(raw), "{{FOREIGN}}", f.storage.URL))
	var fx struct {
		Closed []int64                    `json:"closed_status_ids"`
		WPs    []json.RawMessage          `json:"work_packages"`
		Routes map[string]json.RawMessage `json:"routes"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	f.routes, f.wps = fx.Routes, fx.WPs
	for _, id := range fx.Closed {
		f.closed[id] = true
	}
	f.api = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.api.Close)
	return f
}

func (f *opFake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path+"?"+r.URL.RawQuery)
	f.mu.Unlock()
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("apikey:"+opTestToken))
	if r.Header.Get("Authorization") != want {
		w.Header().Set("Content-Type", "application/hal+json")
		w.WriteHeader(401)
		io.WriteString(w, `{"_type":"Error","errorIdentifier":"urn:openproject-org:api:v3:errors:Unauthenticated","message":"You did not provide the correct credentials."}`)
		return
	}
	w.Header().Set("Content-Type", "application/hal+json")
	path := r.URL.Path
	switch {
	case path == "/api/v3/statuses" && f.failStatuses.Load() > 0:
		f.failStatuses.Add(-1)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(429)
		return
	case path == "/api/v3/attachments/501/content":
		w.Header().Set("Content-Type", "image/png")
		io.WriteString(w, "PNGDATA!!")
		return
	case path == "/api/v3/projects/7/work_packages":
		f.serveWorkPackages(w, r)
		return
	}
	offset := r.URL.Query().Get("offset")
	if body, ok := f.routes[path]; ok {
		if offset != "" && offset != "1" {
			io.WriteString(w, `{"_type":"Collection","total":0,"count":0,"_embedded":{"elements":[]}}`)
			return
		}
		w.Write(body)
		return
	}
	if strings.HasPrefix(path, "/api/v3/work_packages/") {
		// activities / attachments / relations without data → empty collection
		io.WriteString(w, `{"_type":"Collection","total":0,"count":0,"_embedded":{"elements":[]}}`)
		return
	}
	w.WriteHeader(404)
	io.WriteString(w, `{"_type":"Error","errorIdentifier":"urn:openproject-org:api:v3:errors:NotFound","message":"The requested resource could not be found."}`)
}

func (f *opFake) serveWorkPackages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	openOnly := strings.Contains(q.Get("filters"), `"operator":"o"`)
	var all []json.RawMessage
	for _, raw := range f.wps {
		var wp struct {
			Links struct {
				Status struct {
					Href string `json:"href"`
				} `json:"status"`
			} `json:"_links"`
		}
		json.Unmarshal(raw, &wp)
		_, sid, _ := hrefID(wp.Links.Status.Href)
		if openOnly && f.closed[sid] {
			continue
		}
		all = append(all, raw)
	}
	page, _ := strconv.Atoi(q.Get("offset"))
	if page < 1 {
		page = 1
	}
	start := (page - 1) * f.pageSize
	end := min(start+f.pageSize, len(all))
	if start > len(all) {
		start = end
	}
	els := all[start:end]
	resp := map[string]any{
		"_type": "WorkPackageCollection", "total": len(all), "count": len(els), "pageSize": f.pageSize, "offset": page,
		"_embedded": map[string]any{"elements": els},
	}
	links := map[string]any{"self": map[string]string{"href": r.URL.RequestURI()}}
	if end < len(all) {
		links["nextByOffset"] = map[string]string{"href": fmt.Sprintf("/api/v3/projects/7/work_packages?offset=%d&pageSize=%d", page+1, f.pageSize)}
	}
	resp["_links"] = links
	json.NewEncoder(w).Encode(resp)
}

func (f *opFake) source(mod ...func(*opConfig)) *opSource {
	cfg := opConfig{
		BaseURL:       f.api.URL,
		Token:         opTestToken,
		Project:       "website-relaunch",
		VersionsAs:    "auto",
		IncludeClosed: true,
		Now:           func() time.Time { return time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC) },
		RetryBase:     time.Millisecond,
	}
	for _, m := range mod {
		m(&cfg)
	}
	return &opSource{cfg: cfg}
}

func (f *opFake) requested(substr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.paths {
		if strings.Contains(p, substr) {
			return true
		}
	}
	return false
}

func issueByExt(t *testing.T, b *ImportBundle, id string) ImportIssue {
	t.Helper()
	for _, is := range b.Issues {
		if is.ExternalID == id {
			return is
		}
	}
	t.Fatalf("issue %s not in bundle", id)
	return ImportIssue{}
}

func hasWarning(b *ImportBundle, substr string) bool {
	for _, w := range b.Warnings {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

func TestOpenProjectFetchFullProject(t *testing.T) {
	f := newOPFake(t)
	f.failStatuses.Store(1) // first /statuses call is rate limited
	var logs []string
	b, err := f.source().Fetch(context.Background(), func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) })
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range logs {
		if strings.Contains(l, opTestToken) {
			t.Fatalf("log line leaks the API key: %q", l)
		}
	}

	// project
	if b.Source != "openproject" || b.Project.Key != "WR" || b.Project.Name != "Website Relaunch" || b.Project.ExternalID != "7" {
		t.Fatalf("project: %+v", b.Project)
	}
	if b.Project.Description != "Neuer Webauftritt 2027" || b.Project.Estimation != "points" || !b.Project.UseSprints {
		t.Fatalf("project details: %+v", b.Project)
	}
	// pagination followed nextByOffset
	if len(b.Issues) != 5 || !f.requested("offset=2") {
		t.Fatalf("expected 5 issues over 2 pages, got %d", len(b.Issues))
	}
	// statuses: only used ones, board order, done flag
	var st []string
	for _, s := range b.Statuses {
		st = append(st, fmt.Sprintf("%s:%v:%d", s.Name, s.IsDone, s.Position))
	}
	if strings.Join(st, ",") != "New:false:0,In progress:false:1,Closed:true:2" {
		t.Fatalf("statuses: %v", st)
	}
	// priorities
	for id, want := range map[string]string{"101": "high", "102": "medium", "103": "low", "104": "highest", "105": "medium"} {
		if got := issueByExt(t, b, id).Priority; got != want {
			t.Errorf("priority of %s = %s, want %s", id, got, want)
		}
	}
	// users: anna with e-mail, ben without (warning), groups/placeholders unmapped
	users := map[string]ImportUser{}
	for _, u := range b.Users {
		users[u.ExternalID] = u
	}
	if len(users) != 2 || users["3"].Email != "anna@example.com" || users["3"].Username != "anna" || !users["3"].Active {
		t.Fatalf("users: %+v", b.Users)
	}
	if users["4"].Email != "" || users["4"].Active || users["4"].Name != "Ben Berger" {
		t.Fatalf("ben: %+v", users["4"])
	}
	for _, w := range []string{"no e-mail", "groups", "placeholder users", "nested deeper", "outside this import", "imported as sprints"} {
		if !hasWarning(b, w) {
			t.Errorf("missing warning containing %q: %v", w, b.Warnings)
		}
	}

	wp101, wp102, wp103, wp104, wp105 := issueByExt(t, b, "101"), issueByExt(t, b, "102"), issueByExt(t, b, "103"), issueByExt(t, b, "104"), issueByExt(t, b, "105")
	// keys, numbers, types, assignees (assignee preferred over responsible)
	if wp102.Key != "WR-102" || wp102.Number != 102 || wp101.Type != "Epic" || wp102.Title != "Hero-Bereich umsetzen" {
		t.Fatalf("wp102: %+v", wp102)
	}
	if wp102.AssigneeID != "3" || wp105.AssigneeID != "4" || wp103.AssigneeID != "" || wp104.AssigneeID != "" || wp104.ReporterID != "4" {
		t.Fatalf("assignees: 102=%q 105=%q 103=%q 104=%q", wp102.AssigneeID, wp105.AssigneeID, wp103.AssigneeID, wp104.AssigneeID)
	}
	if wp102.StatusID != "7" || wp104.StatusID != "12" {
		t.Fatalf("status ids: %q %q", wp102.StatusID, wp104.StatusID)
	}
	// hierarchy: 102 → 101 is a subtask; 103 (grandchild) is linked instead
	if wp102.ParentID != "101" || wp103.ParentID != "" || wp101.ParentID != "" {
		t.Fatalf("parents: 102=%q 103=%q", wp102.ParentID, wp103.ParentID)
	}
	// sprints / versions (auto: dated versions with story points → sprints)
	sprints := map[string]ImportSprint{}
	for _, s := range b.Sprints {
		sprints[s.ExternalID] = s
	}
	if sprints["1"].State != "closed" || sprints["2"].State != "active" || sprints["2"].Goal != "Hero fertig" || sprints["1"].ClosedAt == "" {
		t.Fatalf("sprints: %+v", b.Sprints)
	}
	if len(b.Versions) != 1 || b.Versions[0].ExternalID != "3" || b.Versions[0].Name != "1.0" || b.Versions[0].ReleaseDate != "2026-12-20" || b.Versions[0].Released {
		t.Fatalf("versions: %+v", b.Versions)
	}
	if wp102.SprintID != "2" || wp104.SprintID != "1" || wp105.VersionID != "3" || wp102.VersionID != "" {
		t.Fatalf("sprint/version refs: 102=%q/%q 104=%q 105=%q", wp102.SprintID, wp102.VersionID, wp104.SprintID, wp105.VersionID)
	}
	// estimates (points)
	if wp102.Estimate == nil || *wp102.Estimate != 5 || wp104.Estimate == nil || *wp104.Estimate != 3 || wp103.Estimate != nil {
		t.Fatalf("estimates: %v %v %v", wp102.Estimate, wp104.Estimate, wp103.Estimate)
	}
	// description cleanup: mentions, work package refs, <br>, images; code blocks untouched
	d := wp101.Description
	for _, want := range []string{"Konzept von @ben, siehe WR-102.", "\nZweite Zeile", "![Entwurf](/api/v3/attachments/501/content)", "```html\n<br> bleibt im Code\n```"} {
		if !strings.Contains(d, want) {
			t.Errorf("description missing %q:\n%s", want, d)
		}
	}
	if strings.Contains(d, "<mention") || strings.Contains(d, "<figure") {
		t.Errorf("html left in description:\n%s", d)
	}
	if wp102.Description != "- [ ] Bilder\n- [x] Text" {
		t.Errorf("markdown changed: %q", wp102.Description)
	}
	// comments: only real comments, mentions cleaned
	if len(wp101.Comments) != 0 || len(wp102.Comments) != 1 || len(wp104.Comments) != 1 {
		t.Fatalf("comments: %d %d %d", len(wp101.Comments), len(wp102.Comments), len(wp104.Comments))
	}
	c := wp102.Comments[0]
	if c.Body != "Bitte prüfen @ben" || c.AuthorID != "3" || c.AuthorName != "Anna Schneider" || c.CreatedAt != "2026-11-21T09:00:00Z" {
		t.Fatalf("comment: %+v", c)
	}
	// attachments: auth only for the OpenProject host
	if len(wp102.Attachments) != 1 || len(wp104.Attachments) != 1 {
		t.Fatalf("attachments: %d %d", len(wp102.Attachments), len(wp104.Attachments))
	}
	a1 := wp102.Attachments[0]
	if a1.Filename != "entwurf.png" || a1.Mime != "image/png" || a1.Size != 9 || a1.AuthorID != "3" || a1.Fetch == nil {
		t.Fatalf("attachment: %+v", a1)
	}
	rc, err := a1.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rc)
	rc.Close()
	if string(body) != "PNGDATA!!" {
		t.Fatalf("attachment body %q", body)
	}
	rc, err = wp104.Attachments[0].Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(rc)
	rc.Close()
	if string(body) != "hello world" || f.storageRequests.Load() != 1 || f.storageSawAuth.Load() {
		t.Fatalf("foreign download: body=%q requests=%d sawAuth=%v", body, f.storageRequests.Load(), f.storageSawAuth.Load())
	}
	// relations: direction, dedupe, flattening, outside skipped
	var links []string
	for _, l := range b.Links {
		links = append(links, l.Type+":"+l.SourceID+">"+l.TargetID)
	}
	got := strings.Join(links, ",")
	for _, want := range []string{"blocks:104>102", "blocks:101>105", "relates:103>105", "relates:103>102"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing link %s in %s", want, got)
		}
	}
	if len(b.Links) != 4 {
		t.Errorf("expected 4 links, got %s", got)
	}
	if b.SourceURL != f.api.URL {
		t.Errorf("source url %q", b.SourceURL)
	}
}

func TestOpenProjectFiltersAndModes(t *testing.T) {
	f := newOPFake(t)
	// --since drops old work packages, --include-closed=false asks the server for open ones only
	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b, err := f.source(func(c *opConfig) { c.Since = since; c.IncludeClosed = false }).Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, is := range b.Issues {
		ids = append(ids, is.ExternalID)
	}
	if strings.Join(ids, ",") != "101,102,103" {
		t.Fatalf("filtered issues: %v", ids)
	}
	if !hasWarning(b, "not updated since 2026-01-01") {
		t.Errorf("missing since warning: %v", b.Warnings)
	}
	for _, s := range b.Statuses {
		if s.IsDone {
			t.Errorf("closed status imported although closed work packages were excluded: %+v", s)
		}
	}

	// --versions-as versions keeps everything as versions
	b, err = f.source(func(c *opConfig) { c.VersionsAs = "versions" }).Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Sprints) != 0 || len(b.Versions) != 3 || b.Project.UseSprints {
		t.Fatalf("versions mode: sprints=%d versions=%d", len(b.Sprints), len(b.Versions))
	}
	if issueByExt(t, b, "104").VersionID != "1" {
		t.Fatalf("104 version ref missing")
	}
	var released []string
	for _, v := range b.Versions {
		if v.Released {
			released = append(released, v.Name)
		}
	}
	if strings.Join(released, ",") != "Sprint 1" {
		t.Fatalf("released versions: %v", released)
	}

	// --versions-as sprints turns every version into a sprint
	b, err = f.source(func(c *opConfig) { c.VersionsAs = "sprints" }).Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Sprints) != 3 || len(b.Versions) != 0 || issueByExt(t, b, "105").SprintID != "3" {
		t.Fatalf("sprints mode: sprints=%d versions=%d", len(b.Sprints), len(b.Versions))
	}
}

func TestOpenProjectHoursEstimation(t *testing.T) {
	f := newOPFake(t)
	// drop story points from the fixture → hours from estimatedTime
	for i, raw := range f.wps {
		f.wps[i] = json.RawMessage(strings.Replace(string(raw), `"storyPoints": 5`, `"storyPoints": null`, 1))
		f.wps[i] = json.RawMessage(strings.Replace(string(f.wps[i]), `"storyPoints": 3`, `"storyPoints": null`, 1))
	}
	b, err := f.source().Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if b.Project.Estimation != "hours" {
		t.Fatalf("estimation %q", b.Project.Estimation)
	}
	e102, e103 := issueByExt(t, b, "102").Estimate, issueByExt(t, b, "103").Estimate
	if e102 == nil || *e102 != 6.5 || e103 == nil || *e103 != 26 {
		t.Fatalf("hours: %v %v", e102, e103)
	}
	// without story points, dated versions stay versions in auto mode
	if len(b.Sprints) != 0 || len(b.Versions) != 3 {
		t.Fatalf("auto without points: sprints=%d versions=%d", len(b.Sprints), len(b.Versions))
	}
}

func TestOpenProjectErrors(t *testing.T) {
	f := newOPFake(t)
	_, err := f.source(func(c *opConfig) { c.Token = "wrong" }).Fetch(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "API key") || strings.Contains(err.Error(), "wrong") {
		t.Fatalf("401 error: %v", err)
	}
	_, err = f.source(func(c *opConfig) { c.Project = "does-not-exist" }).Fetch(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "not found") || !strings.Contains(err.Error(), "does-not-exist") {
		t.Fatalf("404 error: %v", err)
	}
	// a non-retryable server error surfaces with the URL but without query secrets
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		io.WriteString(w, `{"message":"boom"}`)
	}))
	defer srv.Close()
	_, err = (&opSource{cfg: opConfig{BaseURL: srv.URL, Token: "t", Project: "p", VersionsAs: "auto", RetryBase: time.Millisecond}}).Fetch(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("500 error: %v", err)
	}
	// persistent 503 gives up after retries
	var calls atomic.Int32
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(503)
	}))
	defer srv2.Close()
	_, err = (&opSource{cfg: opConfig{BaseURL: srv2.URL, Token: "t", Project: "p", VersionsAs: "auto", RetryBase: time.Millisecond}}).Fetch(context.Background(), nil)
	if err == nil || calls.Load() != 5 {
		t.Fatalf("503 retries: calls=%d err=%v", calls.Load(), err)
	}
}

func TestOpenProjectFlags(t *testing.T) {
	parse := func(args []string, env string) (importSource, error) {
		t.Setenv("OPENPROJECT_TOKEN", env)
		fs := flag.NewFlagSet("openproject", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		build := openProjectFlags(fs)
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		return build()
	}
	src, err := parse([]string{"--url", "https://op.example.com/", "--project", "web"}, "envtoken")
	if err != nil {
		t.Fatal(err)
	}
	cfg := src.(*opSource).cfg
	if cfg.Token != "envtoken" || cfg.BaseURL != "https://op.example.com" || cfg.VersionsAs != "auto" || !cfg.IncludeClosed {
		t.Fatalf("cfg: %+v", cfg)
	}
	dir := t.TempDir()
	os.WriteFile(dir+"/tok", []byte("filetoken\n"), 0o600)
	src, err = parse([]string{"--url", "http://op.local", "--project", "7", "--token-file", dir + "/tok", "--since", "2026-02-01", "--include-closed=false", "--versions-as", "sprints"}, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg = src.(*opSource).cfg
	if cfg.Token != "filetoken" || cfg.IncludeClosed || cfg.VersionsAs != "sprints" || cfg.Since.Format("2006-01-02") != "2026-02-01" {
		t.Fatalf("cfg2: %+v", cfg)
	}
	for _, bad := range [][]string{
		{"--url", "https://op.example.com"},                                         // no project
		{"--project", "x"},                                                          // no url
		{"--url", "ftp://op", "--project", "x"},                                     // bad scheme
		{"--url", "https://op", "--project", "x", "--versions-as", "epics"},         // bad mode
		{"--url", "https://op", "--project", "x", "--since", "01.02.2026"},          // bad date
		{"--url", "https://op", "--project", "x", "--token-file", dir + "/missing"}, // unreadable file
	} {
		if _, err := parse(bad, "tok"); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
	if _, err := parse([]string{"--url", "https://op", "--project", "x"}, ""); err == nil || !strings.Contains(err.Error(), "OPENPROJECT_TOKEN") {
		t.Errorf("missing token error: %v", err)
	}
	if _, ok := importSources["openproject"]; !ok {
		t.Fatal("openproject source not registered")
	}
}

func TestOpenProjectHelpers(t *testing.T) {
	for in, want := range map[string]float64{"PT5H30M": 5.5, "PT6H": 6, "P1DT2H": 26, "PT0S": 0, "PT45M": 0.75, "P1W": 168, "pt1.5h": 1.5} {
		got, err := parseISODurationHours(in)
		if err != nil || got != want {
			t.Errorf("duration %q = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "P", "PT", "5H", "PTH", "1 hour"} {
		if _, err := parseISODurationHours(bad); err == nil {
			t.Errorf("duration %q should fail", bad)
		}
	}

	for in, want := range map[string]string{
		"website-relaunch": "WR", "my-app": "MYAPP", "intranet": "INTRANET", "customer-portal-2027": "CP2",
		"verylongidentifiername": "VERYLONGID", "2027-plan": "P2027PLAN", "x": "XP", "": "OP", "ops": "OPS",
	} {
		got := opSuggestKey(in)
		if got != want || !projectKeyRe.MatchString(got) {
			t.Errorf("key(%q) = %q, want %q (valid=%v)", in, got, want, projectKeyRe.MatchString(got))
		}
	}

	named := opPriorityMap([]opPriority{{1, "Niedrig", 1}, {2, "Normal", 2}, {3, "Hoch", 3}, {4, "Sofort", 4}})
	if named[1] != "low" || named[2] != "medium" || named[3] != "high" || named[4] != "highest" {
		t.Errorf("named priorities: %v", named)
	}
	pos := opPriorityMap([]opPriority{{10, "P5", 5}, {11, "P4", 4}, {12, "P3", 3}, {13, "P2", 2}, {14, "P1", 1}})
	if pos[14] != "lowest" || pos[12] != "medium" || pos[10] != "highest" {
		t.Errorf("positional priorities: %v", pos)
	}

	versions := map[int64]opVersion{
		1: {ID: 1, StartDate: "2026-11-01", EndDate: "2026-11-10", Status: "open"},   // past → closed
		2: {ID: 2, StartDate: "2026-11-20", EndDate: "2026-12-05", Status: "open"},   // running
		3: {ID: 3, StartDate: "2026-11-25", EndDate: "2026-12-10", Status: "locked"}, // running, newer → active
		4: {ID: 4, StartDate: "2026-12-11", EndDate: "2026-12-24", Status: "open"},   // future
		5: {ID: 5, StartDate: "2026-11-20", EndDate: "2026-12-31", Status: "closed"}, // closed wins
	}
	states := opSprintStates(versions, []int64{1, 2, 3, 4, 5}, map[int64]bool{1: true, 2: true, 3: true, 4: true, 5: true}, "2026-11-27")
	want := map[int64]string{1: "closed", 2: "planned", 3: "active", 4: "planned", 5: "closed"}
	for id, w := range want {
		if states[id] != w {
			t.Errorf("sprint %d state %q, want %q", id, states[id], w)
		}
	}

	imported := map[int64]*opWorkPackage{1: {}, 2: {}, 3: {}, 4: {}}
	parent, links, deep, missing := opFlattenHierarchy(map[int64]int64{2: 1, 3: 2, 4: 99}, imported)
	if parent[2] != 1 || len(parent) != 1 || deep != 1 || missing != 1 || len(links) != 1 || links[0].SourceID != "3" || links[0].TargetID != "2" {
		t.Errorf("flatten: parent=%v links=%v deep=%d missing=%d", parent, links, deep, missing)
	}

	md := cleanOPMarkdown(`Hallo <mention class="mention" data-id="9" data-type="user" data-text="@Unbekannt">@Unbekannt</mention> &amp; <span style="x">Team</span>`, nil, "WR")
	if md != "Hallo @Unbekannt &amp; Team" {
		t.Errorf("mention without login: %q", md)
	}
	if got := cleanOPMarkdown("a\n\n\n\n<p>b</p>", nil, "WR"); got != "a\n\nb" {
		t.Errorf("paragraph cleanup: %q", got)
	}

	dd := dedupeImportLinks([]ImportLink{{"relates", "2", "1"}, {"relates", "1", "2"}, {"blocks", "1", "2"}, {"blocks", "2", "1"}, {"blocks", "1", "2"}})
	if len(dd) != 3 {
		t.Errorf("dedupe: %v", dd)
	}

	for _, href := range []string{"/api/v3/users/5", "https://op/x/api/v3/users/5"} {
		if k, id, ok := hrefID(href); !ok || k != "users" || id != 5 {
			t.Errorf("hrefID(%q) = %q %d %v", href, k, id, ok)
		}
	}
	if _, _, ok := hrefID(""); ok {
		t.Error("empty href")
	}
}

// A base URL with a path prefix (sub-directory installs) keeps the prefix for API calls.
func TestOpenProjectPathPrefix(t *testing.T) {
	var seen []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path)
		mu.Unlock()
		w.WriteHeader(404)
	}))
	defer srv.Close()
	_, err := (&opSource{cfg: opConfig{BaseURL: srv.URL + "/openproject", Token: "t", Project: "web", VersionsAs: "auto"}}).Fetch(context.Background(), nil)
	if err == nil || len(seen) == 0 || seen[0] != "/openproject/api/v3/projects/web" {
		t.Fatalf("prefix: %v err=%v", seen, err)
	}
}
