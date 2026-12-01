package openproject

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"kanban/internal/domain"
	"kanban/internal/importer"
	"kanban/internal/importer/openproject/optest"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fakeSource(f *optest.Fake, mod ...func(*Config)) *Source {
	cfg := Config{
		BaseURL:       f.API.URL,
		Token:         optest.Token,
		Project:       "website-relaunch",
		VersionsAs:    "auto",
		IncludeClosed: true,
		Now:           optest.Now,
		RetryBase:     time.Millisecond,
	}
	for _, m := range mod {
		m(&cfg)
	}
	return &Source{cfg: cfg}
}

func issueByExt(t *testing.T, b *importer.Bundle, id string) importer.Issue {
	t.Helper()
	for _, is := range b.Issues {
		if is.ExternalID == id {
			return is
		}
	}
	t.Fatalf("issue %s not in bundle", id)
	return importer.Issue{}
}

func hasWarning(b *importer.Bundle, substr string) bool {
	for _, w := range b.Warnings {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

func TestOpenProjectFetchFullProject(t *testing.T) {
	f := optest.NewFake(t)
	f.FailStatuses.Store(1) // first /statuses call is rate limited
	var logs []string
	b, err := fakeSource(f).Fetch(context.Background(), func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) })
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range logs {
		if strings.Contains(l, optest.Token) {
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
	if len(b.Issues) != 5 || !f.Requested("offset=2") {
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
	users := map[string]importer.User{}
	for _, u := range b.Users {
		users[u.ExternalID] = u
	}
	if len(users) != 2 || users["3"].Email != "anna@example.com" || users["3"].Username != "anna" || !users["3"].Active {
		t.Fatalf("users: %+v", b.Users)
	}
	if users["4"].Email != "" || users["4"].Active || users["4"].Name != "Ben Berger" {
		t.Fatalf("ben: %+v", users["4"])
	}
	for _, w := range []string{"no e-mail", "groups", "placeholder users", "outside this import", "imported as sprints"} {
		if !hasWarning(b, w) {
			t.Errorf("missing warning containing %q: %v", w, b.Warnings)
		}
	}
	for _, w := range []string{"nested deeper", "epics have a parent"} {
		if hasWarning(b, w) {
			t.Errorf("unexpected warning containing %q: %v", w, b.Warnings)
		}
	}

	wp101, wp102, wp103, wp104, wp105 := issueByExt(t, b, "101"), issueByExt(t, b, "102"), issueByExt(t, b, "103"), issueByExt(t, b, "104"), issueByExt(t, b, "105")
	// keys, numbers, types, assignees (assignee preferred over responsible)
	if len(wp102.Labels) != 1 || wp102.Labels[0] != "Frontend" || len(wp101.Labels) != 0 {
		t.Fatalf("category labels = %v / %v", wp102.Labels, wp101.Labels)
	}
	if wp102.Key != "WR-102" || wp102.Number != 102 || wp101.Type != "Epic" || wp102.Title != "Hero-Bereich umsetzen" {
		t.Fatalf("wp102: %+v", wp102)
	}
	if wp102.AssigneeID != "3" || wp105.AssigneeID != "4" || wp103.AssigneeID != "" || wp104.AssigneeID != "" || wp104.ReporterID != "4" {
		t.Fatalf("assignees: 102=%q 105=%q 103=%q 104=%q", wp102.AssigneeID, wp105.AssigneeID, wp103.AssigneeID, wp104.AssigneeID)
	}
	if wp102.StatusID != "7" || wp104.StatusID != "12" {
		t.Fatalf("status ids: %q %q", wp102.StatusID, wp104.StatusID)
	}
	// hierarchy: 101 is an epic, so 102 belongs to it (top-level) and 103 becomes 102's subtask
	if wp102.ParentID != "" || wp102.EpicID != "101" || wp103.ParentID != "102" || wp103.EpicID != "" || wp101.ParentID != "" || wp101.EpicID != "" {
		t.Fatalf("hierarchy: 102=%q/%q 103=%q/%q", wp102.ParentID, wp102.EpicID, wp103.ParentID, wp103.EpicID)
	}
	// epic type and roadmap dates (epics only)
	if len(b.IssueTypes) != 1 || b.IssueTypes[0] != (importer.IssueType{Name: "Epic", IsEpic: true}) {
		t.Fatalf("issue types: %+v", b.IssueTypes)
	}
	if wp101.StartDate != "2026-10-01" || wp101.TargetDate != "2027-01-31" || wp102.StartDate != "" || wp102.TargetDate != "" {
		t.Fatalf("dates: 101=%s..%s 102=%s..%s", wp101.StartDate, wp101.TargetDate, wp102.StartDate, wp102.TargetDate)
	}
	// sprints / versions (auto: dated versions with story points → sprints)
	sprints := map[string]importer.Sprint{}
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
	if string(body) != "hello world" || f.StorageRequests.Load() != 1 || f.StorageSawAuth.Load() {
		t.Fatalf("foreign download: body=%q requests=%d sawAuth=%v", body, f.StorageRequests.Load(), f.StorageSawAuth.Load())
	}
	// relations: direction, dedupe, flattening, outside skipped
	var links []string
	for _, l := range b.Links {
		links = append(links, l.Type+":"+l.SourceID+">"+l.TargetID)
	}
	got := strings.Join(links, ",")
	for _, want := range []string{"blocks:104>102", "blocks:101>105", "relates:103>105"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing link %s in %s", want, got)
		}
	}
	if len(b.Links) != 3 {
		t.Errorf("expected 3 links, got %s", got)
	}
	if b.SourceURL != f.API.URL {
		t.Errorf("source url %q", b.SourceURL)
	}
}

func TestOpenProjectFiltersAndModes(t *testing.T) {
	f := optest.NewFake(t)
	// --since drops old work packages, --include-closed=false asks the server for open ones only
	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b, err := fakeSource(f, func(c *Config) { c.Since = since; c.IncludeClosed = false }).Fetch(context.Background(), nil)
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
	b, err = fakeSource(f, func(c *Config) { c.VersionsAs = "versions" }).Fetch(context.Background(), nil)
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
	b, err = fakeSource(f, func(c *Config) { c.VersionsAs = "sprints" }).Fetch(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Sprints) != 3 || len(b.Versions) != 0 || issueByExt(t, b, "105").SprintID != "3" {
		t.Fatalf("sprints mode: sprints=%d versions=%d", len(b.Sprints), len(b.Versions))
	}
}

func TestOpenProjectHoursEstimation(t *testing.T) {
	f := optest.NewFake(t)
	// drop story points from the fixture → hours from estimatedTime
	for i, raw := range f.WPs {
		f.WPs[i] = json.RawMessage(strings.Replace(string(raw), `"storyPoints": 5`, `"storyPoints": null`, 1))
		f.WPs[i] = json.RawMessage(strings.Replace(string(f.WPs[i]), `"storyPoints": 3`, `"storyPoints": null`, 1))
	}
	b, err := fakeSource(f).Fetch(context.Background(), nil)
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
	f := optest.NewFake(t)
	_, err := fakeSource(f, func(c *Config) { c.Token = "wrong" }).Fetch(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "API key") || strings.Contains(err.Error(), "wrong") {
		t.Fatalf("401 error: %v", err)
	}
	_, err = fakeSource(f, func(c *Config) { c.Project = "does-not-exist" }).Fetch(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "not found") || !strings.Contains(err.Error(), "does-not-exist") {
		t.Fatalf("404 error: %v", err)
	}
	// a non-retryable server error surfaces with the URL but without query secrets
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		io.WriteString(w, `{"message":"boom"}`)
	}))
	defer srv.Close()
	_, err = (&Source{cfg: Config{BaseURL: srv.URL, Token: "t", Project: "p", VersionsAs: "auto", RetryBase: time.Millisecond}}).Fetch(context.Background(), nil)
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
	_, err = (&Source{cfg: Config{BaseURL: srv2.URL, Token: "t", Project: "p", VersionsAs: "auto", RetryBase: time.Millisecond}}).Fetch(context.Background(), nil)
	if err == nil || calls.Load() != 5 {
		t.Fatalf("503 retries: calls=%d err=%v", calls.Load(), err)
	}
}

func TestOpenProjectFlags(t *testing.T) {
	parse := func(args []string, env string) (importer.Source, error) {
		t.Setenv("OPENPROJECT_TOKEN", env)
		fs := flag.NewFlagSet("openproject", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		build := registerFlags(fs)
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		return build()
	}
	src, err := parse([]string{"--url", "https://op.example.com/", "--project", "web"}, "envtoken")
	if err != nil {
		t.Fatal(err)
	}
	cfg := src.(*Source).cfg
	if cfg.Token != "envtoken" || cfg.BaseURL != "https://op.example.com" || cfg.VersionsAs != "auto" || !cfg.IncludeClosed {
		t.Fatalf("cfg: %+v", cfg)
	}
	dir := t.TempDir()
	os.WriteFile(dir+"/tok", []byte("filetoken\n"), 0o600)
	src, err = parse([]string{"--url", "http://op.local", "--project", "7", "--token-file", dir + "/tok", "--since", "2026-02-01", "--include-closed=false", "--versions-as", "sprints"}, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg = src.(*Source).cfg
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
	if _, ok := importer.Lookup("openproject"); !ok {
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
		got := suggestKey(in)
		if got != want || !domain.ValidProjectKey(got) {
			t.Errorf("key(%q) = %q, want %q (valid=%v)", in, got, want, domain.ValidProjectKey(got))
		}
	}

	named := priorityMap([]apiPriority{{1, "Niedrig", 1}, {2, "Normal", 2}, {3, "Hoch", 3}, {4, "Sofort", 4}})
	if named[1] != "low" || named[2] != "medium" || named[3] != "high" || named[4] != "highest" {
		t.Errorf("named priorities: %v", named)
	}
	pos := priorityMap([]apiPriority{{10, "P5", 5}, {11, "P4", 4}, {12, "P3", 3}, {13, "P2", 2}, {14, "P1", 1}})
	if pos[14] != "lowest" || pos[12] != "medium" || pos[10] != "highest" {
		t.Errorf("positional priorities: %v", pos)
	}

	versions := map[int64]apiVersion{
		1: {ID: 1, StartDate: "2026-11-01", EndDate: "2026-11-10", Status: "open"},   // past → closed
		2: {ID: 2, StartDate: "2026-11-20", EndDate: "2026-12-05", Status: "open"},   // running
		3: {ID: 3, StartDate: "2026-11-25", EndDate: "2026-12-10", Status: "locked"}, // running, newer → active
		4: {ID: 4, StartDate: "2026-12-11", EndDate: "2026-12-24", Status: "open"},   // future
		5: {ID: 5, StartDate: "2026-11-20", EndDate: "2026-12-31", Status: "closed"}, // closed wins
	}
	states := computeSprintStates(versions, []int64{1, 2, 3, 4, 5}, map[int64]bool{1: true, 2: true, 3: true, 4: true, 5: true}, "2026-11-27")
	want := map[int64]string{1: "closed", 2: "planned", 3: "active", 4: "planned", 5: "closed"}
	for id, w := range want {
		if states[id] != w {
			t.Errorf("sprint %d state %q, want %q", id, states[id], w)
		}
	}

	imported := map[int64]*apiWorkPackage{1: {}, 2: {}, 3: {}, 4: {}}
	h := flattenHierarchy(map[int64]int64{2: 1, 3: 2, 4: 99}, imported, func(int64) bool { return false })
	if h.parent[2] != 1 || len(h.parent) != 1 || len(h.epic) != 0 || h.deep != 1 || h.missing != 1 || len(h.links) != 1 || h.links[0].SourceID != "3" || h.links[0].TargetID != "2" {
		t.Errorf("flatten: %+v", h)
	}
	// with epics: 1 (epic) ← 2 ← 3 ← 4, and epic 6 below 5, epic 7 below epic 1
	imported = map[int64]*apiWorkPackage{1: {}, 2: {}, 3: {}, 4: {}, 5: {}, 6: {}, 7: {}}
	epics := map[int64]bool{1: true, 6: true, 7: true}
	h = flattenHierarchy(map[int64]int64{2: 1, 3: 2, 4: 3, 6: 5, 7: 1}, imported, func(id int64) bool { return epics[id] })
	if h.epic[2] != 1 || len(h.epic) != 1 || h.parent[3] != 2 || len(h.parent) != 1 || h.deep != 1 || h.nestedEpics != 2 || len(h.links) != 3 {
		t.Errorf("flatten with epics: %+v", h)
	}

	md := cleanMarkdown(`Hallo <mention class="mention" data-id="9" data-type="user" data-text="@Unbekannt">@Unbekannt</mention> &amp; <span style="x">Team</span>`, nil, "WR")
	if md != "Hallo @Unbekannt &amp; Team" {
		t.Errorf("mention without login: %q", md)
	}
	if got := cleanMarkdown("a\n\n\n\n<p>b</p>", nil, "WR"); got != "a\n\nb" {
		t.Errorf("paragraph cleanup: %q", got)
	}

	dd := dedupeLinks([]importer.Link{{Type: "relates", SourceID: "2", TargetID: "1"}, {Type: "relates", SourceID: "1", TargetID: "2"}, {Type: "blocks", SourceID: "1", TargetID: "2"}, {Type: "blocks", SourceID: "2", TargetID: "1"}, {Type: "blocks", SourceID: "1", TargetID: "2"}})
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
	_, err := (&Source{cfg: Config{BaseURL: srv.URL + "/openproject", Token: "t", Project: "web", VersionsAs: "auto"}}).Fetch(context.Background(), nil)
	if err == nil || len(seen) == 0 || seen[0] != "/openproject/api/v3/projects/web" {
		t.Fatalf("prefix: %v err=%v", seen, err)
	}
}

func TestCleanMarkdownNeverEmitsActiveContent(t *testing.T) {
	cases := map[string]struct{ in, want, notWant string }{
		"script removed":      {in: `before<script>alert(1)</script>after`, want: "beforeafter", notWant: "alert"},
		"style removed":       {in: `<style>p{}</style>text`, want: "text", notWant: "p{}"},
		"iframe removed":      {in: `x<iframe src="https://evil"></iframe>y`, want: "xy", notWant: "evil"},
		"javascript img":      {in: `<img src="javascript:alert(1)" alt="pic">`, want: "pic", notWant: "javascript"},
		"data img":            {in: `<img src="data:text/html;base64,AAA" alt="d">`, want: "d", notWant: "data:"},
		"relative img kept":   {in: `<img src="/api/v3/attachments/5/content" alt="shot">`, want: "![shot](/api/v3/attachments/5/content)"},
		"protocol-relative":   {in: `<img src="//evil.example/x.png" alt="p">`, want: "p", notWant: "evil"},
		"alt brackets escape": {in: `<img src="https://x/y.png" alt="a]b">`, want: "![ab](https://x/y.png)"},
	}
	for name, c := range cases {
		got := cleanMarkdown(c.in, nil, "WR")
		if !strings.Contains(got, c.want) || (c.notWant != "" && strings.Contains(got, c.notWant)) {
			t.Errorf("%s: cleanMarkdown(%q) = %q", name, c.in, got)
		}
	}
}

// The board order must follow the workflow, not OpenProject's position (creation order):
// a status created later, like a custom "Offen", must not end up right of "Erledigt".
func TestBoardStatusOrder(t *testing.T) {
	wp := func(id int64) apiWorkPackage {
		var w apiWorkPackage
		w.Links.Status = halLink{Href: fmt.Sprintf("/api/v3/statuses/%d", id)}
		return w
	}
	cases := []struct {
		name  string
		known map[int64]apiStatus
		want  string
	}{
		{"custom statuses created after the defaults", map[int64]apiStatus{
			20: {ID: 20, Name: "In Progress", Position: 3},
			21: {ID: 21, Name: "In Review", Position: 4},
			22: {ID: 22, Name: "Erledigt", Position: 5, IsClosed: true},
			23: {ID: 23, Name: "Offen", Position: 6},
		}, "Offen,In Progress,In Review,Erledigt"},
		{"default status first, whatever its name", map[int64]apiStatus{
			1: {ID: 1, Name: "Eingang", Position: 9, IsDefault: true},
			2: {ID: 2, Name: "Doing", Position: 1},
			3: {ID: 3, Name: "Closed", Position: 0, IsClosed: true},
		}, "Eingang,Doing,Closed"},
		{"position order within a stage", map[int64]apiStatus{
			1: {ID: 1, Name: "Rejected", Position: 13, IsClosed: true},
			2: {ID: 2, Name: "Closed", Position: 12, IsClosed: true},
			3: {ID: 3, Name: "Testing", Position: 8},
			4: {ID: 4, Name: "In progress", Position: 7},
		}, "In progress,Testing,Closed,Rejected"},
	}
	for _, c := range cases {
		var wps []apiWorkPackage
		for id := range c.known {
			wps = append(wps, wp(id))
		}
		var names []string
		for i, s := range boardStatuses(wps, c.known) {
			if s.Position != i {
				t.Fatalf("%s: position %d at index %d", c.name, s.Position, i)
			}
			names = append(names, s.Name)
		}
		if got := strings.Join(names, ","); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
