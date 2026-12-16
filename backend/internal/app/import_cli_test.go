package app

import (
	"bytes"
	"context"
	"encoding/json"
	"kanban/internal/domain"
	"kanban/internal/importer/jsonfile"
	"kanban/internal/importer/writer"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runCommand(args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func TestCLIDispatchAndUsage(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
		out  string
	}{
		{[]string{"bogus"}, 2, ""},
		{[]string{"help"}, 0, "kanban import"},
		{[]string{"version"}, 0, "kanban "},
		{[]string{"import"}, 2, ""},
		{[]string{"import", "--help"}, 0, "json"},
		{[]string{"import", "trello"}, 2, ""},
		{[]string{"import", "json"}, 2, ""},
		{[]string{"import", "json", "--file", "x.json", "--status-map", "broken"}, 2, ""},
		{[]string{"import", "json", "--file", "x.json", "extra"}, 2, ""},
		{[]string{"export"}, 2, ""},
		{[]string{"export", "csv"}, 2, ""},
		{[]string{"export", "json", "--project", "WEB"}, 2, ""},
	} {
		code, out, _ := runCLI(t, tc.args...)
		if code != tc.code || (tc.out != "" && !strings.Contains(out, tc.out)) {
			t.Errorf("%v: code %d (want %d), out %q", tc.args, code, tc.code, out)
		}
	}
}

func TestParseStatusMap(t *testing.T) {
	m, err := parseStatusMap(" In Review = Review , Blocked=In Arbeit,")
	if err != nil || m["in review"] != "Review" || m["blocked"] != "In Arbeit" || len(m) != 2 {
		t.Fatalf("%v %v", m, err)
	}
	for _, bad := range []string{"x", "=y", "x="} {
		if _, err := parseStatusMap(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func TestCLIImportAndExportJSON(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "bundle.json")
	data, _ := json.Marshal(sampleImportBundle())
	os.WriteFile(file, data, 0o644)

	code, out, errOut := runCLI(t, "import", "json", "--file", file, "--data-dir", f.app.cfg.DataDir, "--dry-run")
	if code != 0 || !strings.Contains(out, "DRY-RUN") || !strings.Contains(out, "Issues") {
		t.Fatalf("dry run: %d\n%s\n%s", code, out, errOut)
	}
	if c, _ := f.admin.do("GET", "/api/projects/ABC", nil); c != 404 {
		t.Fatal("dry run created the project")
	}
	code, out, errOut = runCLI(t, "import", "json", "--file", file, "--data-dir", f.app.cfg.DataDir, "--yes", "--json", "--create-users")
	if code != 0 {
		t.Fatalf("import: %d\n%s\n%s", code, out, errOut)
	}
	var rep writer.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil || rep.ProjectKey != "ABC" || rep.Counts["issues"].Created != 4 {
		t.Fatalf("report %v: %s", err, out)
	}
	if f.issueKey("ABC-5").Title != "Five" {
		t.Fatal("imported issue missing")
	}
	// importing into a taken key fails with a helpful message
	code, _, errOut = runCLI(t, "import", "json", "--file", file, "--data-dir", f.app.cfg.DataDir, "--yes", "--key", "WEB")
	if code != 1 || !strings.Contains(errOut, "--into") {
		t.Fatalf("taken key: %d %s", code, errOut)
	}
	out2 := filepath.Join(dir, "export.json")
	code, _, errOut = runCLI(t, "export", "json", "--project", "abc", "--out", out2, "--data-dir", f.app.cfg.DataDir)
	if code != 0 {
		t.Fatalf("export: %d %s", code, errOut)
	}
	b, err := jsonfile.ReadFile(out2)
	if err != nil || len(b.Issues) != 4 || b.Project.Key != "ABC" {
		t.Fatalf("export content: %v %+v", err, b)
	}
}

// Export a project with all kinds of data and import it into a fresh instance: the result must match.
func TestJSONExportImportRoundTrip(t *testing.T) {
	f := newFixture(t)
	v := struct{ ID int64 }{}
	f.admin.must("POST", "/api/projects/WEB/versions", map[string]any{"name": "2.0"}, 201, &v)
	var sp domain.Sprint
	f.admin.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &sp)
	parent := f.createIssue(f.admin, map[string]any{"title": "Parent", "description": "Beschreibung mit **Markdown**", "priority": "high",
		"assignee_id": f.uid["mia"], "estimate": 3, "version_id": v.ID, "sprint_id": sp.ID})
	child := f.createIssue(f.admin, map[string]any{"title": "Child", "parent_id": parent.ID})
	var lb domain.Label
	f.admin.must("POST", "/api/projects/WEB/labels", map[string]any{"name": "Backend", "color": "indigo"}, 201, &lb)
	f.admin.must("POST", "/api/projects/WEB/labels", map[string]any{"name": "Unused", "color": "pink"}, 201, nil)
	f.admin.must("PATCH", "/api/issues/"+parent.Key, map[string]any{"label_ids": []int64{lb.ID}}, 200, nil)
	f.admin.must("POST", "/api/projects/WEB/issue-types", map[string]any{"name": "Initiative", "icon": "epic", "color": "teal", "is_default": true}, 201, nil)
	et := f.epicType()
	epic := f.createIssue(f.admin, map[string]any{"title": "Roadmap epic", "type_id": et.ID})
	f.admin.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"start_date": "2027-01-01", "target_date": "2027-03-31"}, 200, nil)
	f.admin.must("PATCH", "/api/issues/"+parent.Key, map[string]any{"epic_id": epic.ID}, 200, nil)
	other := f.createIssue(f.member, map[string]any{"title": "Other", "lane_id": f.lanes[3].ID})
	f.member.must("POST", "/api/issues/"+parent.Key+"/comments", map[string]any{"body": "Kommentar @admin"}, 201, nil)
	f.admin.must("POST", "/api/issues/"+other.Key+"/links", map[string]any{"target_key": parent.Key, "type": "blocks"}, 201, nil)
	if code, body := f.admin.upload("/api/issues/"+parent.Key+"/attachments", map[string][]byte{"notes.txt": []byte("hello attachment")}); code != 201 {
		t.Fatalf("upload %d %s", code, body)
	}

	dir := t.TempDir()
	b, err := f.app.imports.Export("WEB", filepath.Join(dir, "files"), dir)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.MarshalIndent(b, "", "  ")
	file := filepath.Join(dir, "web.json")
	os.WriteFile(file, data, 0o644)

	// fresh instance with only an admin
	e2 := newEnv(t)
	a2 := e2.client()
	a2.must("POST", "/api/setup", map[string]any{"email": "root@example.com", "username": "root", "name": "Root", "password": testPassword, "lang": "de"}, 201, nil)
	b2, err := jsonfile.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := e2.app.imports.Apply(context.Background(), b2, writer.Options{CreateUsers: true}, nil)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if rep.ProjectKey != "WEB" || len(rep.KeyChanges) != 0 {
		t.Fatalf("report %+v", rep)
	}

	var orig, got []domain.IssueSummary
	f.admin.must("GET", "/api/projects/WEB/issues", nil, 200, &orig)
	a2.must("GET", "/api/projects/WEB/issues", nil, 200, &got)
	summary := func(list []domain.IssueSummary) []string {
		var s []string
		for _, i := range list {
			s = append(s, i.Key+"|"+i.Title+"|"+i.Priority+"|"+itoa(int64(i.SubtaskCount))+"|"+itoa(int64(i.CommentCount))+"|"+itoa(int64(i.AttachmentCount)))
		}
		sort.Strings(s)
		return s
	}
	if strings.Join(summary(orig), "\n") != strings.Join(summary(got), "\n") {
		t.Fatalf("issues differ:\n%v\n%v", summary(orig), summary(got))
	}
	var pd1, pd2 projectData
	f.admin.must("GET", "/api/projects/WEB", nil, 200, &pd1)
	a2.must("GET", "/api/projects/WEB", nil, 200, &pd2)
	for i := range pd1.Lanes {
		if pd1.Lanes[i].Name != pd2.Lanes[i].Name || pd1.Lanes[i].IsDone != pd2.Lanes[i].IsDone {
			t.Fatalf("lanes differ: %+v vs %+v", pd1.Lanes, pd2.Lanes)
		}
	}
	if len(pd1.Labels) != 2 || len(pd2.Labels) != 2 {
		t.Fatalf("labels differ: %+v vs %+v", pd1.Labels, pd2.Labels)
	}
	for i, l := range pd1.Labels {
		if l.Name != pd2.Labels[i].Name || l.Color != pd2.Labels[i].Color {
			t.Fatalf("labels differ: %+v vs %+v", pd1.Labels, pd2.Labels)
		}
	}
	if len(pd1.Types) != len(pd2.Types) {
		t.Fatalf("types differ: %+v vs %+v", pd1.Types, pd2.Types)
	}
	for i, x := range pd1.Types {
		y := pd2.Types[i]
		if x.Name != y.Name || x.Icon != y.Icon || x.Color != y.Color || x.IsDefault != y.IsDefault || x.IsEpic != y.IsEpic {
			t.Fatalf("types differ: %+v vs %+v", pd1.Types, pd2.Types)
		}
	}
	var d domain.IssueDetail
	a2.must("GET", "/api/issues/"+parent.Key, nil, 200, &d)
	if d.Description != "Beschreibung mit **Markdown**" || d.Estimate == nil || *d.Estimate != 3 || d.VersionID == nil || d.SprintID == nil ||
		len(d.Subtasks) != 1 || d.Subtasks[0].Key != child.Key || len(d.Comments) != 1 || d.Comments[0].Body != "Kommentar @admin" || d.Comments[0].UserName != "Mia" {
		t.Fatalf("detail %+v", d)
	}
	if d.AssigneeID == nil {
		t.Fatal("assignee lost (user should be created by e-mail)")
	}
	// epic type, membership and roadmap dates survive the round trip
	var e domain.IssueDetail
	a2.must("GET", "/api/issues/"+epic.Key, nil, 200, &e)
	if d.EpicID == nil || *d.EpicID != e.ID || e.StartDate == nil || *e.StartDate != "2027-01-01" || e.TargetDate == nil || *e.TargetDate != "2027-03-31" ||
		len(e.Children) != 1 || e.Children[0].Key != parent.Key || rep.Counts["epics"].Created != 1 || rep.Counts["memberships"].Created != 1 {
		t.Fatalf("epic after round trip: member %v, epic %+v, counts %+v / %+v", d.EpicID, e.IssueSummary, rep.Counts["epics"], rep.Counts["memberships"])
	}
	resp := a2.raw("GET", "/api/attachments/"+itoa(d.Attachments[0].ID), nil, "")
	var buf bytes.Buffer
	buf.ReadFrom(resp.Body)
	resp.Body.Close()
	if buf.String() != "hello attachment" {
		t.Fatalf("attachment content %q", buf.String())
	}
	var links int
	e2.app.db.QueryRow(`SELECT COUNT(*) FROM issue_links WHERE type = 'blocks'`).Scan(&links)
	if links != 1 {
		t.Fatalf("links %d", links)
	}
}

func TestVersionString(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	// A release tag or `git describe` output names the commit itself: no second hash from the build info.
	for _, v := range []string{"v1.2.0", "v1.2.0-3-gabc1234", "abc1234"} {
		version = v
		if got := versionString(); got != v {
			t.Errorf("versionString() with %q = %q", v, got)
		}
	}
	version = "dev"
	if got := versionString(); !strings.HasPrefix(got, "dev") {
		t.Errorf("versionString() with dev = %q", got)
	}
}
