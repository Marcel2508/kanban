package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// ---------- fake Jira servers ----------

type fakeJira struct {
	t        *testing.T
	dir      string // testdata/jira/<flavour>
	wantAuth string
	srv      *httptest.Server
	hits     map[string]int
	limit429 int32 // number of 429 answers before serving /project
}

func newFakeJira(t *testing.T, flavour, wantAuth string) *fakeJira {
	f := &fakeJira{t: t, dir: filepath.Join("testdata", "jira", flavour), wantAuth: wantAuth, hits: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeJira) file(w http.ResponseWriter, name string) {
	b, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		f.t.Errorf("fixture %s: %v", name, err)
		http.Error(w, "missing fixture", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(strings.ReplaceAll(string(b), "{{BASE}}", f.srv.URL)))
}

func (f *fakeJira) serve(w http.ResponseWriter, r *http.Request) {
	f.hits[r.URL.Path]++
	if r.Header.Get("Authorization") != f.wantAuth {
		w.WriteHeader(401)
		w.Write([]byte(`{"errorMessages":["You are not authenticated"]}`))
		return
	}
	q := r.URL.Query()
	switch p := r.URL.Path; {
	case strings.HasSuffix(p, "/serverInfo"):
		f.file(w, "serverInfo.json")
	case strings.HasSuffix(p, "/statuses"):
		f.file(w, "statuses.json")
	case strings.HasSuffix(p, "/versions"):
		f.file(w, "versions.json")
	case strings.HasSuffix(p, "/field"):
		f.file(w, "fields.json")
	case strings.Contains(p, "/project/"):
		if atomic.AddInt32(&f.limit429, -1) >= 0 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		if !strings.HasSuffix(p, "/ABC") && !strings.HasSuffix(p, "/OPS") {
			w.WriteHeader(404)
			w.Write([]byte(`{"errorMessages":["No project could be found with key 'NOPE'."]}`))
			return
		}
		f.file(w, "project.json")
	case p == "/rest/api/3/search/jql":
		if !strings.Contains(q.Get("jql"), `project = "ABC"`) || !strings.Contains(q.Get("fields"), "customfield_10020") {
			f.t.Errorf("unexpected search query: jql=%q fields=%q", q.Get("jql"), q.Get("fields"))
		}
		if q.Get("nextPageToken") == "page-2" {
			f.file(w, "search-2.json")
		} else {
			f.file(w, "search-1.json")
		}
	case p == "/rest/api/2/search":
		f.file(w, "search-"+q.Get("startAt")+".json")
	case p == "/rest/api/3/issue/ABC-1/comment":
		if q.Get("startAt") != "2" {
			f.t.Errorf("comment page startAt=%s, want 2", q.Get("startAt"))
		}
		f.file(w, "comments-ABC-1.json")
	case p == "/rest/api/3/attachment/content/20001":
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("PNG-BYTES"))
	case p == "/rest/agile/1.0/board":
		if f.dir == filepath.Join("testdata", "jira", "cloud") {
			f.file(w, "board.json")
		} else {
			w.WriteHeader(404)
		}
	default:
		f.t.Errorf("unexpected request %s", r.URL.String())
		w.WriteHeader(404)
	}
}

func jiraNoSleep(context.Context, time.Duration) error { return nil }

func jiraFetchBundle(t *testing.T, c jiraConfig) (*ImportBundle, []string) {
	t.Helper()
	src, err := newJiraSource(c)
	if err != nil {
		t.Fatal(err)
	}
	src.sleep = jiraNoSleep
	var logs []string
	b, err := src.Fetch(context.Background(), func(f string, a ...any) { logs = append(logs, f) })
	if err != nil {
		t.Fatal(err)
	}
	return b, logs
}

func jiraIssueByKey(b *ImportBundle, key string) *ImportIssue {
	for i := range b.Issues {
		if b.Issues[i].Key == key {
			return &b.Issues[i]
		}
	}
	return nil
}

func jiraHasWarning(b *ImportBundle, sub string) bool {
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
	fj := newFakeJira(t, "cloud", auth)
	fj.limit429 = 1 // first /project call is rate limited
	b, logs := jiraFetchBundle(t, jiraConfig{BaseURL: fj.srv.URL + "/", Email: "anna@example.com", Token: "cloud-token", Project: "abc"})

	if fj.hits["/rest/api/3/project/ABC"] != 2 {
		t.Errorf("expected one retry after 429, got %d project calls", fj.hits["/rest/api/3/project/ABC"])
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
	i1 := jiraIssueByKey(b, "ABC-1")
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
		"📎 screen.png",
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
	if jiraIssueByKey(b, "ABC-2").Priority != "highest" || jiraIssueByKey(b, "ABC-3").Priority != "medium" ||
		jiraIssueByKey(b, "ABC-6").Priority != "lowest" || jiraIssueByKey(b, "ABC-7").Priority != "lowest" {
		t.Error("priority mapping")
	}
	if !jiraHasWarning(b, `"Wichtig"`) {
		t.Errorf("missing unknown-priority warning: %v", b.Warnings)
	}

	// sprint choice: active over future over closed
	if jiraIssueByKey(b, "ABC-2").SprintID != "2" || jiraIssueByKey(b, "ABC-3").SprintID != "" {
		t.Error("sprint choice")
	}
	if len(b.Sprints) != 3 {
		t.Fatalf("sprints: %+v", b.Sprints)
	}
	states := map[string]ImportSprint{}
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
	if !jiraHasWarning(b, "several fix versions") {
		t.Error("missing multiple-versions warning")
	}

	// hierarchy: real subtask keeps parent, orphan loses it, epic children become relates links
	if jiraIssueByKey(b, "ABC-4").ParentID != "10001" {
		t.Error("ABC-4 should be a subtask of ABC-1")
	}
	if jiraIssueByKey(b, "ABC-5").ParentID != "" || !jiraHasWarning(b, "parent outside the import") {
		t.Error("orphaned subtask parent should be dropped with a warning")
	}
	if !jiraHasWarning(b, "epic/parent") {
		t.Errorf("missing epic warning: %v", b.Warnings)
	}

	// links: deduplicated, correct direction, foreign issue skipped, epic relations
	type lk struct{ typ, src, dst string }
	got := map[lk]bool{}
	for _, l := range b.Links {
		got[lk{l.Type, l.SourceID, l.TargetID}] = true
	}
	want := []lk{{"blocks", "10001", "10002"}, {"duplicates", "10002", "10003"}, {"relates", "10001", "10006"}, {"relates", "10007", "10006"}}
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
	users := map[string]ImportUser{}
	for _, u := range b.Users {
		users[u.ExternalID] = u
	}
	if users["acc-anna"].Email != "anna@example.com" || users["acc-ben"].Email != "" || users["acc-clara"].Active {
		t.Errorf("users: %+v", b.Users)
	}
	if !jiraHasWarning(b, "no visible e-mail") {
		t.Error("missing hidden e-mail warning")
	}
}

// ---------- Server / Data Center (REST v2, wiki markup, startAt, PAT) ----------

func TestJiraServerImport(t *testing.T) {
	fj := newFakeJira(t, "server", "Bearer pat-secret")
	b, _ := jiraFetchBundle(t, jiraConfig{BaseURL: fj.srv.URL, Token: "pat-secret", Project: "OPS"})

	if fj.hits["/rest/api/2/search"] != 2 {
		t.Errorf("startAt pagination: %d search calls", fj.hits["/rest/api/2/search"])
	}
	if b.Project.Key != "OPS" || b.Project.Estimation != "hours" || !b.Project.UseSprints {
		t.Errorf("project %+v", b.Project)
	}
	if len(b.Issues) != 3 {
		t.Fatalf("issues: %d", len(b.Issues))
	}
	o1 := jiraIssueByKey(b, "OPS-1")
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
		"Fragen an @dave, Log: 📎 upgrade.log",
	} {
		if !strings.Contains(o1.Description, want) {
			t.Errorf("OPS-1 description lacks %q:\n%s", want, o1.Description)
		}
	}
	if len(o1.Comments) != 1 || o1.Comments[0].Body != "Läuft, **fast** fertig" {
		t.Errorf("comments: %+v", o1.Comments)
	}
	if jiraIssueByKey(b, "OPS-2").Estimate == nil || *jiraIssueByKey(b, "OPS-2").Estimate != 1 || jiraIssueByKey(b, "OPS-3").Estimate != nil {
		t.Error("hour estimates")
	}
	if jiraIssueByKey(b, "OPS-2").Rank != 0 || jiraIssueByKey(b, "OPS-1").Rank != 1 || jiraIssueByKey(b, "OPS-3").Rank != 2 {
		t.Error("rank order")
	}
	if jiraIssueByKey(b, "OPS-3").Description != "Nur nach Freigabe" {
		t.Error("plain wiki text")
	}
	if len(b.Users) != 1 || b.Users[0].Username != "dave" || b.Users[0].Email != "dave@example.com" {
		t.Errorf("users %+v", b.Users)
	}
}

// ---------- errors, auth, redirects ----------

func TestJiraErrors(t *testing.T) {
	fj := newFakeJira(t, "cloud", "Basic "+base64.StdEncoding.EncodeToString([]byte("a@b.c:right")))

	src, _ := newJiraSource(jiraConfig{BaseURL: fj.srv.URL, Email: "a@b.c", Token: "wrong", Project: "ABC"})
	src.sleep = jiraNoSleep
	_, err := src.Fetch(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "authentication failed") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("401 error: %v", err)
	}

	src, _ = newJiraSource(jiraConfig{BaseURL: fj.srv.URL, Email: "a@b.c", Token: "right", Project: "NOPE"})
	src.sleep = jiraNoSleep
	_, err = src.Fetch(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "No project could be found") {
		t.Errorf("404 error: %v", err)
	}

	for _, c := range []jiraConfig{
		{Token: "x", Project: "ABC"},
		{BaseURL: "https://x", Token: "x"},
		{BaseURL: "https://x", Project: "ABC"},
		{BaseURL: "ftp://x", Token: "x", Project: "ABC"},
		{BaseURL: "https://user:pw@x", Token: "x", Project: "ABC"},
		{BaseURL: "https://x", Token: "x", Project: "A B"},
		{BaseURL: "https://x", Token: "x", Project: "ABC", Since: "01.01.2026"},
		{BaseURL: "https://x", Token: "x", Project: "ABC", API: "4"},
	} {
		if _, err := newJiraSource(c); err == nil {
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

	src, _ := newJiraSource(jiraConfig{BaseURL: jira.URL, Token: "pat", Project: "ABC"})
	// redirect from the Jira host to a foreign host is refused
	if _, err := src.attachmentFetcher(jira.URL + "/secure/attachment/1/a.txt")(context.Background()); err == nil {
		t.Error("redirect to foreign host must fail")
	}
	if v, _ := foreignAuth.Load().(string); v != "" {
		t.Errorf("credentials sent to foreign host: %q", v)
	}
	// attachment URL on another host is refused without a request
	if _, err := src.attachmentFetcher(foreign.URL + "/a.txt")(context.Background()); err == nil {
		t.Error("foreign attachment URL must be refused")
	}
	if jiraTrustedMediaHost("api.media.atlassian.com") != true || jiraTrustedMediaHost("evil-atlassian.com") {
		t.Error("media host check")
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
	src, _ := newJiraSource(jiraConfig{BaseURL: srv.URL, Token: "pat", Project: "ABC"})
	var waits []time.Duration
	src.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	var out struct{ OK bool }
	if err := src.getJSON(context.Background(), "/x", nil, &out); err != nil || !out.OK {
		t.Fatalf("getJSON: %v %+v", err, out)
	}
	if len(waits) != 2 || waits[0] != 7*time.Second {
		t.Errorf("waits %v", waits)
	}
	if jiraRetryAfter("", 3) != 8*time.Second || jiraRetryAfter("999", 0) != 120*time.Second {
		t.Error("retry-after parsing")
	}
}

func TestJiraFlags(t *testing.T) {
	dir := t.TempDir()
	tf := filepath.Join(dir, "tok")
	os.WriteFile(tf, []byte("from-file\n"), 0o600)

	parse := func(args ...string) (*jiraSource, error) {
		fs := flag.NewFlagSet("jira", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		mk := jiraFlags(fs)
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		src, err := mk()
		if err != nil {
			return nil, err
		}
		return src.(*jiraSource), nil
	}
	t.Setenv("JIRA_TOKEN", "from-env")
	s, err := parse("--url", "https://x.atlassian.net", "--project", "ABC")
	if err != nil || s.cfg.Token != "from-env" || s.auth != "Bearer from-env" {
		t.Errorf("env token: %v %+v", err, s)
	}
	s, err = parse("--url", "https://x.atlassian.net", "--project", "ABC", "--token-file", tf, "--email", "me@x.de")
	if err != nil || s.cfg.Token != "from-file" || !strings.HasPrefix(s.auth, "Basic ") {
		t.Errorf("file token: %v", err)
	}
	s, err = parse("--url", "https://x.atlassian.net", "--project", "ABC", "--token", "flag", "--jql", "type = Bug", "--since", "2026-01-01")
	if err != nil || s.cfg.Token != "flag" {
		t.Fatalf("flag token: %v", err)
	}
	if q := s.jql(); q != `project = "ABC" AND updated >= "2026-01-01" AND (type = Bug) ORDER BY created ASC` {
		t.Errorf("jql %q", q)
	}
	if _, ok := importSources["jira"]; !ok {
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
		if got := jiraADFToMarkdown(json.RawMessage(c.in)); got != c.want {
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
		if got := jiraWikiToMarkdown(c.in); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestJiraHelpers(t *testing.T) {
	for in, want := range map[string]string{"Highest": "highest", "Blocker": "highest", "critical": "highest", "High": "high", "Major": "high",
		"Medium": "medium", "": "medium", "Low": "low", "Minor": "low", "Lowest": "lowest", "Trivial": "lowest"} {
		if got, ok := jiraPriority(in); got != want || !ok {
			t.Errorf("priority %q → %s %v", in, got, ok)
		}
	}
	if got, ok := jiraPriority("P1"); got != "medium" || ok {
		t.Error("unknown priority")
	}
	if jiraLinkType("Blocks", "blocks") != "blocks" || jiraLinkType("Duplicate", "duplicates") != "duplicates" ||
		jiraLinkType("Cloners", "clones") != "relates" || jiraLinkType("Problem/Incident", "causes") != "relates" {
		t.Error("link types")
	}
	if jiraKeyNumber("ABC-123") != 123 || jiraKeyNumber("A_B-7") != 7 || jiraKeyNumber("x") != 0 {
		t.Error("key numbers")
	}
	if jiraTime("2026-01-15T09:30:00.000+0100") != "2026-01-15T08:30:00Z" || jiraTime("<null>") != "" || jiraTime("garbage") != "" {
		t.Error("times")
	}
	if jiraDate("2026-03-01") != "2026-03-01" || jiraDate("2026-03-01T23:30:00.000-0500") != "2026-03-02" || jiraDate("") != "" {
		t.Error("dates")
	}
	vals := parseJiraSprints(json.RawMessage(`[{"id":1,"state":"closed","name":"a"},{"id":2,"state":"future","name":"b"},{"id":3,"state":"closed","name":"c"}]`))
	if len(vals) != 3 || pickJiraSprint(vals).ID != "2" {
		t.Errorf("pick future over closed: %+v", vals)
	}
	if pickJiraSprint(vals[2:]).ID != "3" {
		t.Error("last closed sprint")
	}
	if v, ok := parseLegacyJiraSprint("x@1[id=5,rapidViewId=1,state=FUTURE,name=S, mit Komma,goal=<null>,startDate=<null>]"); !ok || v.Name != "S, mit Komma" || v.Goal != "" || v.State != "planned" {
		t.Errorf("legacy sprint %+v", v)
	}
}
