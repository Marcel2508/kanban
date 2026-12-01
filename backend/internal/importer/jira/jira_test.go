package jira

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"io"
	"kanban/internal/importer"
	"kanban/internal/importer/jira/jiratest"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func noSleep(context.Context, time.Duration) error { return nil }

func fetchBundle(t *testing.T, c Config) (*importer.Bundle, []string) {
	t.Helper()
	src, err := NewSource(c)
	if err != nil {
		t.Fatal(err)
	}
	src.sleep = noSleep
	var logs []string
	b, err := src.Fetch(context.Background(), func(f string, a ...any) { logs = append(logs, f) })
	if err != nil {
		t.Fatal(err)
	}
	return b, logs
}

func issueByKey(b *importer.Bundle, key string) *importer.Issue {
	for i := range b.Issues {
		if b.Issues[i].Key == key {
			return &b.Issues[i]
		}
	}
	return nil
}

func hasWarning(b *importer.Bundle, sub string) bool {
	for _, w := range b.Warnings {
		if strings.Contains(w, sub) {
			return true
		}
	}
	return false
}

// ---------- Cloud (REST v3, ADF, nextPageToken) ----------

func TestJiraCloudImport(t *testing.T) {
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte("anna@example.com:cloud-token"))
	fj := jiratest.NewFake(t, "cloud", auth)
	fj.Limit429 = 1 // first /project call is rate limited
	b, logs := fetchBundle(t, Config{BaseURL: fj.Srv.URL + "/", Email: "anna@example.com", Token: "cloud-token", Project: "abc"})

	if fj.Hits["/rest/api/3/project/ABC"] != 2 {
		t.Errorf("expected one retry after 429, got %d project calls", fj.Hits["/rest/api/3/project/ABC"])
	}
	for _, l := range logs {
		if strings.Contains(l, "cloud-token") {
			t.Fatal("token leaked into logs")
		}
	}
	if b.Source != "jira" || b.Project.Key != "ABC" || b.Project.Name != "Website Relaunch" || !b.Project.UseSprints || b.Project.Estimation != "points" {
		t.Errorf("project: %+v", b.Project)
	}

	// statuses: union over issue types, ordered by category then first appearance
	var names []string
	for i, s := range b.Statuses {
		names = append(names, s.Name)
		if s.Position != i {
			t.Errorf("status %s position %d, want %d", s.Name, s.Position, i)
		}
		if s.IsDone != (s.Name == "Done") {
			t.Errorf("status %s is_done=%v", s.Name, s.IsDone)
		}
	}
	if got := strings.Join(names, ","); got != "To Do,In Progress,In Review,Done" {
		t.Errorf("statuses %s", got)
	}

	if len(b.Issues) != 7 {
		t.Fatalf("issues: %d", len(b.Issues))
	}
	i1 := issueByKey(b, "ABC-1")
	if i1.Number != 1 || i1.Priority != "high" || i1.AssigneeID != "acc-anna" || i1.ReporterID != "acc-ben" || i1.StatusID != "10001" {
		t.Errorf("ABC-1 fields: %+v", i1)
	}
	if i1.SprintID != "2" || i1.VersionID != "10100" || i1.Estimate == nil || *i1.Estimate != 5 || i1.ParentID != "" {
		t.Errorf("ABC-1 sprint/version/estimate/parent: %+v", i1)
	}
	if i1.CreatedAt != "2026-11-03T08:30:00Z" || i1.UpdatedAt != "2026-11-20T13:05:10Z" {
		t.Errorf("ABC-1 times: %s %s", i1.CreatedAt, i1.UpdatedAt)
	}
	if strings.Join(i1.Labels, ",") != "frontend,ux" {
		t.Errorf("labels %v", i1.Labels)
	}
	for _, want := range []string{
		"## Ziel",
		"Neue **Startseite** mit `Hero`, siehe [Figma](https://figma.com/file/x). Frage an @Ben Hoffmann 🚀",
		"- Desktop\n  - 1440px\n- Mobil",
		"- [x] Entwurf\n- [ ] Review",
		"```css\n.hero { height: 60vh; }\n```",
		"| Breakpoint | Spalten |\n| --- | --- |\n| md | 2 |",
		"![screen.png](attachment:20001)",
	} {
		if !strings.Contains(i1.Description, want) {
			t.Errorf("ABC-1 description lacks %q:\n%s", want, i1.Description)
		}
	}

	// comments: 2 embedded + 1 fetched page
	if len(i1.Comments) != 3 || i1.Comments[2].Body != "Bitte noch Kontrast prüfen" || i1.Comments[0].AuthorID != "acc-ben" || i1.Comments[0].AuthorName != "Ben Hoffmann" {
		t.Errorf("ABC-1 comments: %+v", i1.Comments)
	}

	// attachment download with auth
	if len(i1.Attachments) != 1 || i1.Attachments[0].Filename != "screen.png" || i1.Attachments[0].Fetch == nil {
		t.Fatalf("attachments: %+v", i1.Attachments)
	}
	rc, err := i1.Attachments[0].Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if string(data) != "PNG-BYTES" {
		t.Errorf("attachment bytes %q", data)
	}

	// priorities incl. unknown ones
	if issueByKey(b, "ABC-2").Priority != "highest" || issueByKey(b, "ABC-3").Priority != "medium" ||
		issueByKey(b, "ABC-6").Priority != "lowest" || issueByKey(b, "ABC-7").Priority != "lowest" {
		t.Error("priority mapping")
	}
	if !hasWarning(b, `"Wichtig"`) {
		t.Errorf("missing unknown-priority warning: %v", b.Warnings)
	}

	// sprint choice: active over future over closed
	if issueByKey(b, "ABC-2").SprintID != "2" || issueByKey(b, "ABC-3").SprintID != "" {
		t.Error("sprint choice")
	}
	if len(b.Sprints) != 3 {
		t.Fatalf("sprints: %+v", b.Sprints)
	}
	states := map[string]importer.Sprint{}
	for _, s := range b.Sprints {
		states[s.ExternalID] = s
	}
	if states["1"].State != "closed" || states["1"].ClosedAt != "2026-11-16T10:00:00Z" || states["2"].State != "active" ||
		states["2"].Goal != "Beta fertig" || states["2"].StartDate != "2026-11-16" || states["3"].State != "planned" {
		t.Errorf("sprint mapping: %+v", b.Sprints)
	}

	// versions
	if len(b.Versions) != 3 || b.Versions[0].ReleaseDate != "2026-12-15" || !b.Versions[2].Released {
		t.Errorf("versions: %+v", b.Versions)
	}
	if !hasWarning(b, "several fix versions") {
		t.Error("missing multiple-versions warning")
	}

	// hierarchy: real subtask keeps parent, orphan loses it
	if issueByKey(b, "ABC-4").ParentID != "10001" {
		t.Error("ABC-4 should be a subtask of ABC-1")
	}
	if issueByKey(b, "ABC-5").ParentID != "" || !hasWarning(b, "parent outside the import") {
		t.Error("orphaned subtask parent should be dropped with a warning")
	}
	// epics: the Epic type is the epic type; its children (parent field and legacy Epic Link)
	// become members, only the epic carries the due date as target date
	if len(b.IssueTypes) != 1 || b.IssueTypes[0] != (importer.IssueType{Name: "Epic", IsEpic: true}) {
		t.Errorf("issue types: %+v", b.IssueTypes)
	}
	e6, i7 := issueByKey(b, "ABC-6"), issueByKey(b, "ABC-7")
	if e6.Type != "Epic" || e6.TargetDate != "2026-12-31" || e6.StartDate != "2026-10-01" || e6.EpicID != "" {
		t.Errorf("epic ABC-6: %+v", e6)
	}
	if i1.EpicID != "10006" || i1.ParentID != "" || i7.EpicID != "10006" || i7.TargetDate != "" {
		t.Errorf("epic members: ABC-1 epic %q parent %q, ABC-7 epic %q target %q", i1.EpicID, i1.ParentID, i7.EpicID, i7.TargetDate)
	}
	if issueByKey(b, "ABC-4").EpicID != "" {
		t.Error("subtasks follow their parent's epic")
	}
	for _, w := range []string{"neither the epic type", "Epic Link"} {
		if hasWarning(b, w) {
			t.Errorf("unexpected epic warning %q: %v", w, b.Warnings)
		}
	}

	// links: deduplicated, correct direction, foreign issue skipped, no links for epic members
	type lk struct{ typ, src, dst string }
	got := map[lk]bool{}
	for _, l := range b.Links {
		got[lk{l.Type, l.SourceID, l.TargetID}] = true
	}
	want := []lk{{"blocks", "10001", "10002"}, {"duplicates", "10002", "10003"}}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing link %+v in %+v", w, b.Links)
		}
	}
	if len(b.Links) != len(want) {
		t.Errorf("links: %+v", b.Links)
	}

	// rank: lexorank order (ABC-2 < ABC-1 < ABC-3 < ABC-4 < ABC-5 < ABC-7), unranked epic last
	order := map[string]int{}
	for _, is := range b.Issues {
		order[is.Key] = is.Rank
	}
	seq := []string{"ABC-2", "ABC-1", "ABC-3", "ABC-4", "ABC-5", "ABC-7", "ABC-6"}
	for i, k := range seq {
		if order[k] != i {
			t.Errorf("rank of %s = %d, want %d (%v)", k, order[k], i, order)
		}
	}

	// users: hidden e-mail warning, inactive user
	users := map[string]importer.User{}
	for _, u := range b.Users {
		users[u.ExternalID] = u
	}
	if users["acc-anna"].Email != "anna@example.com" || users["acc-ben"].Email != "" || users["acc-clara"].Active {
		t.Errorf("users: %+v", b.Users)
	}
	if !hasWarning(b, "no visible e-mail") {
		t.Error("missing hidden e-mail warning")
	}
}

// Epic resolution: membership where Kanban's rules allow it, "relates" links and warnings elsewhere.
func TestJiraEpicMapping(t *testing.T) {
	s, err := NewSource(Config{BaseURL: "https://jira.example.com", Token: "x", Project: "ABC"})
	if err != nil {
		t.Fatal(err)
	}
	s.api, s.f.EpicLink = "3", "customfield_10014"
	s.f.StartDate, s.f.TargetStart, s.f.TargetEnd = "customfield_10015", "customfield_20001", "customfield_20002"
	m := newMapper(s, map[string]*statusInfo{}, nil)
	epicT := `{"name":"Epic","subtask":false,"hierarchyLevel":1}`
	for _, is := range []struct{ id, fields string }{
		{"1", `"issuetype":` + epicT + `,"duedate":"2027-01-31","customfield_10015":"2026-11-01","customfield_20001":"2026-01-01","customfield_20002":"2028-01-01"`},
		{"2", `"issuetype":{"name":"Feature","subtask":false,"hierarchyLevel":1}`},                       // a second epic type
		{"3", `"issuetype":{"name":"Story"},"parent":{"id":"1","fields":{"issuetype":` + epicT + `}}`},   // member
		{"4", `"issuetype":{"name":"Story"},"parent":{"id":"2"}`},                                        // child of the second epic type
		{"5", `"issuetype":{"name":"Story"},"parent":{"id":"999","fields":{"issuetype":` + epicT + `}}`}, // epic not imported
		{"6", `"issuetype":` + epicT + `,"customfield_10014":"ABC-1"`},                                   // epic of an epic
		{"7", `"issuetype":{"name":"Sub-task","subtask":true},"parent":{"id":"3"},"customfield_10014":"ABC-1"`},
		{"8", `"issuetype":{"name":"Story"},"customfield_10014":"ABC-404"`}, // epic outside the import
		{"9", `"issuetype":{"name":"Story"},"customfield_10014":"ABC-2"`},   // Epic Link to the second epic type
		{"10", `"issuetype":{"name":"Story"},"duedate":"2027-02-01","customfield_10015":"2027-01-01","parent":{"id":"3"}`},
		{"11", `"issuetype":` + epicT + `,"customfield_10015":null,"customfield_20001":"2027-03-01","customfield_20002":"2027-06-30"`}, // Advanced Roadmaps dates only
	} {
		raw := json.RawMessage(`{"summary":"x",` + is.fields + `}`)
		if err := m.addIssue(context.Background(), apiIssue{ID: is.id, Key: "ABC-" + is.id, Fields: raw}); err != nil {
			t.Fatal(err)
		}
	}
	b := &importer.Bundle{}
	m.finish(b)

	if len(b.IssueTypes) != 1 || b.IssueTypes[0] != (importer.IssueType{Name: "Epic", IsEpic: true}) {
		t.Fatalf("issue types: %+v", b.IssueTypes)
	}
	want := map[string]string{"1": "", "2": "", "3": "1", "4": "", "5": "999", "6": "", "7": "", "8": "", "9": "", "10": "", "11": ""}
	for id, epic := range want {
		if got := issueByKey(b, "ABC-"+id).EpicID; got != epic {
			t.Errorf("ABC-%s epic = %q, want %q", id, got, epic)
		}
	}
	e1, e11, i10 := issueByKey(b, "ABC-1"), issueByKey(b, "ABC-11"), issueByKey(b, "ABC-10")
	if e1.StartDate != "2026-11-01" || e1.TargetDate != "2027-01-31" || e11.StartDate != "2027-03-01" || e11.TargetDate != "2027-06-30" {
		t.Errorf("epic dates: ABC-1 %q–%q, ABC-11 %q–%q", e1.StartDate, e1.TargetDate, e11.StartDate, e11.TargetDate)
	}
	if i10.StartDate != "" || i10.TargetDate != "" || issueByKey(b, "ABC-7").ParentID != "3" {
		t.Errorf("dates / subtask parent: %+v", b.Issues)
	}
	links := map[string]bool{}
	for _, l := range b.Links {
		links[l.Type+":"+l.SourceID+">"+l.TargetID] = true
	}
	for _, l := range []string{"relates:4>2", "relates:6>1", "relates:7>1", "relates:9>2", "relates:10>3"} {
		if !links[l] {
			t.Errorf("missing fallback link %s in %v", l, b.Links)
		}
	}
	if len(b.Links) != 5 {
		t.Errorf("links: %+v", b.Links)
	}
	warned := strings.Join(s.warnings, "\n")
	for _, w := range []string{`epics (Epic, Feature) — only "Epic"`, "3 issues have a parent that is neither the epic type", "1 epics belong to another epic",
		"1 sub-tasks have an Epic Link", "1 issues have an Epic Link to an epic that is not part of the import"} {
		if !strings.Contains(warned, w) {
			t.Errorf("missing warning %q in:\n%s", w, warned)
		}
	}
}

// ---------- Server / Data Center (REST v2, wiki markup, startAt, PAT) ----------

func TestJiraServerImport(t *testing.T) {
	fj := jiratest.NewFake(t, "server", "Bearer pat-secret")
	b, _ := fetchBundle(t, Config{BaseURL: fj.Srv.URL, Token: "pat-secret", Project: "OPS"})

	if fj.Hits["/rest/api/2/search"] != 2 {
		t.Errorf("startAt pagination: %d search calls", fj.Hits["/rest/api/2/search"])
	}
	if b.Project.Key != "OPS" || b.Project.Estimation != "hours" || !b.Project.UseSprints {
		t.Errorf("project %+v", b.Project)
	}
	if len(b.Issues) != 3 {
		t.Fatalf("issues: %d", len(b.Issues))
	}
	o1 := issueByKey(b, "OPS-1")
	if o1.Estimate == nil || *o1.Estimate != 7.5 || o1.Priority != "highest" || o1.AssigneeID != "JIRAUSER10100" {
		t.Errorf("OPS-1: %+v", o1)
	}
	if o1.SprintID != "7" || len(b.Sprints) != 1 || b.Sprints[0].Name != "OPS Sprint 7, Wartung" || b.Sprints[0].State != "active" ||
		b.Sprints[0].StartDate != "2026-11-16" || b.Sprints[0].Goal != "Patchen" {
		t.Errorf("legacy sprint: %+v / %s", b.Sprints, o1.SprintID)
	}
	for _, want := range []string{
		"## Ablauf",
		"**Wichtig:** Backup vor dem *Update* prüfen, siehe [Runbook](https://wiki.example.com/runbook) und `pg_dump`.",
		"- Server stoppen\n  - Dienste prüfen\n1. Paket installieren",
		"```bash\napt upgrade -y\n```",
		"| Host | Rolle |\n| --- | --- |\n| db1 | primary |\n| db2 | [Replica](https://db2.example.com) |",
		"> Nicht am Freitag!",
		"Fragen an @dave, Log: [📎 upgrade.log](attachment:40001)",
		"![screen.png](attachment:40002) und [🖼 https://img.example.com/x.png](https://img.example.com/x.png)",
	} {
		if !strings.Contains(o1.Description, want) {
			t.Errorf("OPS-1 description lacks %q:\n%s", want, o1.Description)
		}
	}
	if len(o1.Comments) != 1 || o1.Comments[0].Body != "Läuft, **fast** fertig" {
		t.Errorf("comments: %+v", o1.Comments)
	}
	if issueByKey(b, "OPS-2").Estimate == nil || *issueByKey(b, "OPS-2").Estimate != 1 || issueByKey(b, "OPS-3").Estimate != nil {
		t.Error("hour estimates")
	}
	if issueByKey(b, "OPS-2").Rank != 0 || issueByKey(b, "OPS-1").Rank != 1 || issueByKey(b, "OPS-3").Rank != 2 {
		t.Error("rank order")
	}
	if issueByKey(b, "OPS-3").Description != "Nur nach Freigabe" {
		t.Error("plain wiki text")
	}
	if len(b.Users) != 2 || b.Users[0].Username != "dave" || b.Users[0].Email != "dave@example.com" || b.Users[1].Email != "eva@example.com" {
		t.Errorf("users (masked e-mail) %+v", b.Users)
	}
	if o1.Type != "Task" || strings.Join(o1.Labels, ",") != "wartung,Datenbank" {
		t.Errorf("OPS-1 type/labels: %q %v", o1.Type, o1.Labels)
	}
	if o3 := issueByKey(b, "OPS-3"); o3.ParentID != "30001" || o3.Type != "" || o3.Priority != "low" {
		t.Errorf("OPS-3 subtask: parent %q type %q prio %q", o3.ParentID, o3.Type, o3.Priority)
	}
	if p := issueByKey(b, "OPS-2").Priority; p != "high" {
		t.Errorf("priority by id: %s", p)
	}
	// Attachment URLs built from another Jira base URL are loaded from the import URL.
	for _, a := range o1.Attachments {
		rc, err := a.Fetch(context.Background())
		if err != nil {
			t.Fatalf("attachment %s: %v", a.Filename, err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		if string(data) != "LOG" {
			t.Errorf("attachment %s content %q", a.Filename, data)
		}
	}
}

func TestJiraServerPasswordLogin(t *testing.T) {
	fj := jiratest.NewFakeAuth(t, "server", "jdoe", "geh:eim")
	b, _ := fetchBundle(t, Config{BaseURL: fj.Srv.URL, User: "jdoe", Token: "geh:eim", Project: "OPS"})
	if len(b.Issues) != 3 {
		t.Fatalf("issues: %d", len(b.Issues))
	}
	if _, err := NewSource(Config{BaseURL: fj.Srv.URL, User: "jdoe", Project: "OPS"}); err == nil || !strings.Contains(err.Error(), "password") {
		t.Errorf("missing password: %v", err)
	}
	if _, err := NewSource(Config{BaseURL: fj.Srv.URL, User: "jdoe", Email: "a@b.c", Token: "x", Project: "OPS"}); err == nil {
		t.Error("--user and --email together must fail")
	}
	if _, err := NewSource(Config{BaseURL: fj.Srv.URL, Token: "x", Project: "OPS", CAFile: "/does/not/exist"}); err == nil {
		t.Error("missing CA file must fail")
	}
}

// ---------- errors, auth, redirects ----------

func TestJiraErrors(t *testing.T) {
	fj := jiratest.NewFake(t, "cloud", "Basic "+base64.StdEncoding.EncodeToString([]byte("a@b.c:right")))

	src, _ := NewSource(Config{BaseURL: fj.Srv.URL, Email: "a@b.c", Token: "wrong", Project: "ABC"})
	src.sleep = noSleep
	_, err := src.Fetch(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "authentication failed") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("401 error: %v", err)
	}

	src, _ = NewSource(Config{BaseURL: fj.Srv.URL, Email: "a@b.c", Token: "right", Project: "NOPE"})
	src.sleep = noSleep
	_, err = src.Fetch(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "No project could be found") {
		t.Errorf("404 error: %v", err)
	}

	for _, c := range []Config{
		{Token: "x", Project: "ABC"},
		{BaseURL: "https://x", Token: "x"},
		{BaseURL: "https://x", Project: "ABC"},
		{BaseURL: "ftp://x", Token: "x", Project: "ABC"},
		{BaseURL: "https://user:pw@x", Token: "x", Project: "ABC"},
		{BaseURL: "https://x", Token: "x", Project: "A B"},
		{BaseURL: "https://x", Token: "x", Project: "ABC", Since: "01.01.2026"},
		{BaseURL: "https://x", Token: "x", Project: "ABC", API: "4"},
	} {
		if _, err := NewSource(c); err == nil {
			t.Errorf("config %+v should be rejected", c)
		}
	}
}

func TestJiraAttachmentHostGuard(t *testing.T) {
	var foreignAuth atomic.Value
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignAuth.Store(r.Header.Get("Authorization"))
		w.Write([]byte("x"))
	}))
	defer foreign.Close()
	jira := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, foreign.URL+"/file", http.StatusFound)
	}))
	defer jira.Close()

	src, _ := NewSource(Config{BaseURL: jira.URL, Token: "pat", Project: "ABC"})
	// redirect from the Jira host to a foreign host is refused
	if _, err := src.attachmentFetcher("1", "a.txt", jira.URL+"/secure/attachment/1/a.txt")(context.Background()); err == nil {
		t.Error("redirect to foreign host must fail")
	}
	if v, _ := foreignAuth.Load().(string); v != "" {
		t.Errorf("credentials sent to foreign host: %q", v)
	}
	// attachment URL on another host is refused without a request
	if _, err := src.attachmentFetcher("", "a.txt", foreign.URL+"/a.txt")(context.Background()); err == nil {
		t.Error("foreign attachment URL must be refused")
	}
	if _, err := src.attachmentFetcher("1/../../x", "a.txt", foreign.URL+"/a.txt")(context.Background()); err == nil {
		t.Error("non-numeric attachment id must not be rebuilt into a URL")
	}
	if trustedMediaHost("api.media.atlassian.com") != true || trustedMediaHost("evil-atlassian.com") {
		t.Error("media host check")
	}
}

// Server attachment URLs from another base URL are rebuilt on the import URL, escaped once.
func TestJiraServerAttachmentURLRewrite(t *testing.T) {
	var gotPath, gotRaw, gotAuth string
	jira := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotRaw, gotAuth = r.URL.Path, r.URL.EscapedPath(), r.Header.Get("Authorization")
		w.Write([]byte("ok"))
	}))
	defer jira.Close()
	src, _ := NewSource(Config{BaseURL: jira.URL + "/jira", Token: "pat", Project: "ABC"})
	rc, err := src.attachmentFetcher("40003", "my report?#1/../x.log", "http://jira.internal:8080/secure/attachment/40003/my%20report.log")(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()
	if gotPath != "/jira/secure/attachment/40003/my report?#1_.._x.log" || gotRaw != "/jira/secure/attachment/40003/my%20report%3F%231_.._x.log" || gotAuth != "Bearer pat" {
		t.Errorf("path %q raw %q auth %q", gotPath, gotRaw, gotAuth)
	}
}

func TestJiraRetryAfter(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) <= 2 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(503)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	src, _ := NewSource(Config{BaseURL: srv.URL, Token: "pat", Project: "ABC"})
	var waits []time.Duration
	src.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	var out struct{ OK bool }
	if err := src.getJSON(context.Background(), "/x", nil, &out); err != nil || !out.OK {
		t.Fatalf("getJSON: %v %+v", err, out)
	}
	if len(waits) != 2 || waits[0] != 7*time.Second {
		t.Errorf("waits %v", waits)
	}
}

func TestJiraFlags(t *testing.T) {
	dir := t.TempDir()
	tf := filepath.Join(dir, "tok")
	os.WriteFile(tf, []byte("from-file\n"), 0o600)

	parse := func(args ...string) (*Source, error) {
		fs := flag.NewFlagSet("jira", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		mk := registerFlags(fs)
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		src, err := mk()
		if err != nil {
			return nil, err
		}
		return src.(*Source), nil
	}
	t.Setenv("JIRA_TOKEN", "from-env")
	s, err := parse("--url", "https://x.atlassian.net", "--project", "ABC")
	if err != nil || s.cfg.Token != "from-env" || s.cfg.Email != "" {
		t.Errorf("env token: %v %+v", err, s)
	}
	s, err = parse("--url", "https://x.atlassian.net", "--project", "ABC", "--token-file", tf, "--email", "me@x.de")
	if err != nil || s.cfg.Token != "from-file" || s.cfg.Email != "me@x.de" {
		t.Errorf("file token: %v", err)
	}
	s, err = parse("--url", "https://x.atlassian.net", "--project", "ABC", "--token", "flag", "--jql", "type = Bug", "--since", "2026-01-01")
	if err != nil || s.cfg.Token != "flag" {
		t.Fatalf("flag token: %v", err)
	}
	if q := s.jql(); q != `project = "ABC" AND updated >= "2026-01-01" AND (type = Bug) ORDER BY created ASC` {
		t.Errorf("jql %q", q)
	}
	if _, ok := importer.Lookup("jira"); !ok {
		t.Error("jira source not registered")
	}
}

// ---------- converters ----------

func TestJiraADFToMarkdown(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"null", `null`, ""},
		{"plain string", `"just text"`, "just text"},
		{"marks", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"a "},{"type":"text","text":"bold ","marks":[{"type":"strong"}]},
			{"type":"text","text":"x","marks":[{"type":"em"},{"type":"strike"}]},
			{"type":"text","text":" link","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]}]}`,
			"a **bold** *~~x~~* link"},
		{"merge adjacent", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"ab","marks":[{"type":"strong"}]},{"type":"text","text":"cd","marks":[{"type":"strong"}]}]}]}`, "**abcd**"},
		{"ordered nested", `{"type":"doc","content":[{"type":"orderedList","attrs":{"order":3},"content":[
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"drei"}]},
				{"type":"orderedList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]}]}]}]},
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"vier"}]}]}]}]}`,
			"3. drei\n   1. a\n4. vier"},
		{"quote panel rule break", `{"type":"doc","content":[
			{"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"q1"},{"type":"hardBreak"},{"type":"text","text":"q2"}]}]},
			{"type":"rule"},
			{"type":"panel","attrs":{"panelType":"info"},"content":[{"type":"paragraph","content":[{"type":"text","text":"Info"}]}]}]}`,
			"> q1  \n> q2\n\n---\n\n> Info"},
		{"inline nodes", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"mention","attrs":{"text":"Ben"}},{"type":"text","text":" "},
			{"type":"emoji","attrs":{"shortName":":ok:"}},{"type":"text","text":" "},
			{"type":"inlineCard","attrs":{"url":"https://example.com/x"}},{"type":"text","text":" "},
			{"type":"date","attrs":{"timestamp":"1767225600000"}},{"type":"text","text":" "},
			{"type":"status","attrs":{"text":"DONE"}},{"type":"text","text":" "},
			{"type":"text","text":"a\u0060b","marks":[{"type":"code"}]}]}]}`,
			"@Ben :ok: [https://example.com/x](https://example.com/x) 2026-01-01 `DONE` `` a`b ``"},
		{"code no lang + unknown", `{"type":"doc","content":[{"type":"codeBlock","content":[{"type":"text","text":"x := 1"}]},
			{"type":"unknownBlock","content":[{"type":"paragraph","content":[{"type":"text","text":"kept"}]}]},
			{"type":"expand","attrs":{"title":"Mehr"},"content":[{"type":"paragraph","content":[{"type":"text","text":"Details"}]}]}]}`,
			"```\nx := 1\n```\n\nkept\n\n**Mehr**\n\nDetails"},
		{"nested task list", `{"type":"doc","content":[{"type":"taskList","content":[
			{"type":"taskItem","attrs":{"state":"TODO"},"content":[{"type":"text","text":"a"}]},
			{"type":"taskList","content":[{"type":"taskItem","attrs":{"state":"DONE"},"content":[{"type":"text","text":"b"}]}]}]}]}`,
			"- [ ] a\n  - [x] b"},
		{"table pipes", `{"type":"doc","content":[{"type":"table","content":[
			{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"a|b"}]}]}]}]}]}`,
			"| a\\|b |\n| --- |"},
	}
	for _, c := range cases {
		if got := adfToMarkdown(json.RawMessage(c.in)); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestJiraWikiToMarkdown(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"headings", "h1. Titel\nh3. Unter", "# Titel\n### Unter"},
		{"emphasis", "*fett* und _kursiv_ und -weg- und +unter+ und ??Zitat??", "**fett** und *kursiv* und ~~weg~~ und unter und *Zitat*"},
		{"no false emphasis", "e-mail 2026-01-02 a*b*c snake_case_name 3 * 4 * 5", "e-mail 2026-01-02 a*b*c snake_case_name 3 * 4 * 5"},
		{"links", "[Doku|https://x.de/a_b_c] [https://y.de] [kaputt|javascript:alert(1)] [~anna] [^a.pdf] !bild.png|thumbnail!",
			"[Doku](https://x.de/a_b_c) [https://y.de](https://y.de) kaputt @anna 📎 a.pdf 📎 bild.png"},
		{"external image url stays one link", "!https://x.de/a (1).png!", "[🖼 https://x.de/a (1).png](https://x.de/a%20%281%29.png)"},
		{"monospace protects", "{{a*b*c}} and {{x_y_z}}", "`a*b*c` and `x_y_z`"},
		{"lists", "* a\n** b\n*# c\n# d", "- a\n  - b\n  1. c\n1. d"},
		{"code inline start/end", "{code:java}int x = 1;{code}\nnach", "```java\nint x = 1;\n```\nnach"},
		{"code block keeps markup", "{code}\n*nicht fett*\n{code}", "```\n*nicht fett*\n```"},
		{"noformat", "{noformat}\nraw _text_\n{noformat}", "```\nraw _text_\n```"},
		{"quote block", "{quote}\nZeile 1\n*Zeile 2*\n{quote}\nweiter", "> Zeile 1\n> **Zeile 2**\nweiter"},
		{"quote inline + bq", "{quote}kurz{quote}\nbq. auch", "> kurz\n> auch"},
		{"panel", "{panel:title=Hinweis}\nAchtung\n{panel}", "> Achtung"},
		{"table", "||A||B||\n|1|[x|https://x.de]|\n|2| |", "| A | B |\n| --- | --- |\n| 1 | [x](https://x.de) |\n| 2 |  |"},
		{"rule + color + crlf", "a\r\n----\r\n{color:red}rot{color}", "a\n---\nrot"},
		{"unterminated code", "{code}\nx", "```\nx\n```"},
	}
	for _, c := range cases {
		if got := wikiToMarkdown(c.in); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestJiraHelpers(t *testing.T) {
	for in, want := range map[string]string{"Highest": "highest", "Blocker": "highest", "critical": "highest", "High": "high", "Major": "high",
		"Medium": "medium", "": "medium", "Low": "low", "Minor": "low", "Lowest": "lowest", "Trivial": "lowest",
		"Kritisch": "highest", "Hoch": "high", "Mittel": "medium", "Niedrig": "low", "Niedrigste": "lowest"} {
		if got, ok := mapPriority("", in); got != want || !ok {
			t.Errorf("priority %q → %s %v", in, got, ok)
		}
	}
	if got, ok := mapPriority("10000", "P1"); got != "medium" || ok {
		t.Error("unknown priority")
	}
	if got, _ := mapPriority("5", "P5"); got != "lowest" {
		t.Error("priority by default id")
	}
	for in, want := range map[string]string{"anna@example.com": "anna@example.com", "anna at example dot com": "anna@example.com",
		"a.b at sub dot example dot org": "a.b@sub.example.org", "": "", "hidden": "", "x at y": ""} {
		if got := unmaskEmail(in); got != want {
			t.Errorf("unmaskEmail(%q) = %q", in, got)
		}
	}
	if mapLinkType("Blocks", "blocks") != "blocks" || mapLinkType("Duplicate", "duplicates") != "duplicates" ||
		mapLinkType("Cloners", "clones") != "relates" || mapLinkType("Problem/Incident", "causes") != "relates" {
		t.Error("link types")
	}
	if keyNumber("ABC-123") != 123 || keyNumber("A_B-7") != 7 || keyNumber("x") != 0 {
		t.Error("key numbers")
	}
	if normalizeTime("2026-01-15T09:30:00.000+0100") != "2026-01-15T08:30:00Z" || normalizeTime("<null>") != "" || normalizeTime("garbage") != "" {
		t.Error("times")
	}
	if normalizeDate("2026-03-01") != "2026-03-01" || normalizeDate("2026-03-01T23:30:00.000-0500") != "2026-03-02" || normalizeDate("") != "" {
		t.Error("dates")
	}
	vals := parseSprints(json.RawMessage(`[{"id":1,"state":"closed","name":"a"},{"id":2,"state":"future","name":"b"},{"id":3,"state":"closed","name":"c"}]`))
	if len(vals) != 3 || pickSprint(vals).ID != "2" {
		t.Errorf("pick future over closed: %+v", vals)
	}
	if pickSprint(vals[2:]).ID != "3" {
		t.Error("last closed sprint")
	}
	if v, ok := parseLegacySprint("x@1[id=5,rapidViewId=1,state=FUTURE,name=S, mit Komma,goal=<null>,startDate=<null>]"); !ok || v.Name != "S, mit Komma" || v.Goal != "" || v.State != "planned" {
		t.Errorf("legacy sprint %+v", v)
	}
}
