package app

import (
	"context"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/importer"
	"kanban/internal/importer/writer"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleImportBundle() *importer.Bundle {
	est := 5.0
	return &importer.Bundle{
		Source: "test", SourceURL: "https://src.example",
		Project: importer.Project{ExternalID: "p1", Key: "abc", Name: "Alpha Beta", UseSprints: true, Estimation: "points"},
		Users: []importer.User{
			{ExternalID: "u-mia", Name: "Mia", Email: "MIA@example.com", Active: true},
			{ExternalID: "u-ext", Name: "Eva Extern", Email: "eva@extern.test", Active: true},
		},
		Statuses: []importer.Status{
			{ExternalID: "s-done", Name: "Closed", IsDone: true, Position: 2},
			{ExternalID: "s-open", Name: "Open", Position: 0},
			{ExternalID: "s-prog", Name: "In Progress", Position: 1},
		},
		Sprints: []importer.Sprint{
			{ExternalID: "sp1", Name: "Sprint 1", State: "closed", StartDate: "2026-01-01", EndDate: "2026-01-14"},
			{ExternalID: "sp2", Name: "Sprint 2", State: "active", StartDate: "2026-01-15", EndDate: "2026-01-28"},
		},
		Versions: []importer.Version{{ExternalID: "v1", Name: "1.0", Released: true, ReleaseDate: "2026-01-31"}},
		Issues: []importer.Issue{
			{
				ExternalID: "i5", Key: "ABC-5", Number: 5, Title: "Five", Description: "see ABC-7", StatusID: "s-prog",
				Priority: "high", AssigneeID: "u-mia", ReporterID: "u-ext", SprintID: "sp2", VersionID: "v1", Estimate: &est,
				Type: "Bug", Labels: []string{"ui", "bug"}, Rank: 1, CreatedAt: "2025-12-01T10:00:00.000+0100", UpdatedAt: "2025-12-03T10:00:00Z",
				Comments: []importer.Comment{
					{ExternalID: "c1", AuthorID: "u-ext", Body: "hello", CreatedAt: "2025-12-02T10:00:00Z"},
					{ExternalID: "c2", AuthorID: "u-mia", Body: "hi ABC-7"},
				},
			},
			{ExternalID: "i7", Key: "ABC-7", Number: 7, Title: "Seven", StatusID: "s-done", Rank: 2},
			{ExternalID: "i8", Key: "ABC-8", Number: 8, Title: "Sub of five", StatusID: "s-open", ParentID: "i5", Rank: 3},
			{ExternalID: "i9", Key: "ABC-9", Number: 9, Title: "Sub of sub", StatusID: "s-open", ParentID: "i8", Rank: 4},
		},
		Links: []importer.Link{{Type: "blocks", SourceID: "i7", TargetID: "i5"}, {Type: "blocks", SourceID: "i7", TargetID: "i5"}},
	}
}

func mustImport(t *testing.T, a *App, b *importer.Bundle, opt writer.Options) *writer.Report {
	t.Helper()
	rep, err := a.imports.Apply(context.Background(), b, opt, nil)
	if err != nil {
		t.Fatalf("applyImport: %v (warnings %v)", err, rep.Warnings)
	}
	return rep
}

func TestImportNewProject(t *testing.T) {
	f := newFixture(t)
	rep := mustImport(t, f.app, sampleImportBundle(), writer.Options{})
	if rep.ProjectKey != "ABC" || !rep.ProjectCreated {
		t.Fatalf("project: %+v", rep)
	}
	if rep.Counts["issues"].Created != 4 || rep.Counts["comments"].Created != 2 || rep.Counts["links"].Created != 2 || rep.Counts["links"].Skipped != 1 {
		t.Fatalf("counts: issues %+v comments %+v links %+v", rep.Counts["issues"], rep.Counts["comments"], rep.Counts["links"])
	}
	var pd struct {
		projectData
		Versions []domain.Version `json:"versions"`
	}
	f.admin.must("GET", "/api/projects/ABC", nil, 200, &pd)
	var names []string
	for _, l := range pd.Lanes {
		names = append(names, l.Name)
	}
	if strings.Join(names, ",") != "Open,In Progress,Closed" || !pd.Lanes[2].IsDone || pd.Lanes[0].IsDone {
		t.Fatalf("lanes %v", pd.Lanes)
	}
	if !pd.Project.UseSprints {
		t.Fatal("sprints should be enabled")
	}
	member := false
	for _, m := range pd.Members {
		member = member || m.UserID == f.uid["mia"]
	}
	if !member {
		t.Fatal("mapped user mia should become a member")
	}

	five := f.issueKey("ABC-5")
	if five.AssigneeID == nil || *five.AssigneeID != f.uid["mia"] || five.ReporterID == nil || *five.ReporterID != f.uid["admin"] {
		t.Fatalf("people: assignee %v reporter %v", five.AssigneeID, five.ReporterID)
	}
	if five.Priority != "high" || five.Estimate == nil || *five.Estimate != 5 || five.VersionID == nil || five.SprintID == nil {
		t.Fatalf("fields %+v", five.IssueSummary)
	}
	if five.CreatedAt != "2025-12-01T09:00:00Z" || five.UpdatedAt != "2025-12-03T10:00:00Z" {
		t.Fatalf("timestamps %s %s", five.CreatedAt, five.UpdatedAt)
	}
	if !strings.Contains(five.Description, "see ABC-7") || strings.Contains(five.Description, "Labels:") || len(five.LabelIDs) != 2 {
		t.Fatalf("description %q", five.Description)
	}
	if ls := f.projectLabels(five.Key[:strings.Index(five.Key, "-")]); len(ls) != 2 || ls[0].Name != "bug" || ls[1].Name != "ui" {
		t.Fatalf("imported labels %+v", ls)
	}
	if ts := f.projectTypes(five.Key[:strings.Index(five.Key, "-")]); len(ts) != 1 || ts[0].Name != "Bug" || ts[0].Icon != "bug" || five.TypeID == nil || *five.TypeID != ts[0].ID {
		t.Fatalf("imported types %+v / %v", ts, five.TypeID)
	}
	if len(five.Comments) != 2 || five.Comments[0].UserID != nil || !strings.HasPrefix(five.Comments[0].Body, "**Eva Extern** (imported):") ||
		five.Comments[0].CreatedAt != "2025-12-02T10:00:00Z" || five.Comments[1].UserID == nil || *five.Comments[1].UserID != f.uid["mia"] {
		t.Fatalf("comments %+v", five.Comments)
	}
	imported := false
	for _, a := range five.Activities {
		imported = imported || (a.Action == "imported" && a.NewValue == "test ABC-5")
	}
	if !imported {
		t.Fatalf("missing imported activity: %+v", five.Activities)
	}
	// subtask (one level), deeper level became a link
	if eight := f.issueKey("ABC-8"); eight.ParentID == nil || *eight.ParentID != five.ID || eight.SprintID == nil || *eight.SprintID != *five.SprintID {
		t.Fatalf("subtask: parent %v sprint %v", eight.ParentID, eight.SprintID)
	}
	if nine := f.issueKey("ABC-9"); nine.ParentID != nil {
		t.Fatalf("depth-2 subtask must not get a parent")
	}
	// numbering continues after the imported numbers
	var created domain.IssueSummary
	f.admin.must("POST", "/api/projects/ABC/issues", map[string]any{"title": "new"}, 201, &created)
	if created.Key != "ABC-10" {
		t.Fatalf("next key %s", created.Key)
	}
	if len(rep.KeyChanges) != 0 {
		t.Fatalf("no key changes expected: %v", rep.KeyChanges)
	}
	var mia, eva *writer.UserRow
	for i := range rep.Users {
		switch rep.Users[i].Email {
		case "MIA@example.com":
			mia = &rep.Users[i]
		case "eva@extern.test":
			eva = &rep.Users[i]
		}
	}
	if mia == nil || mia.Result != "matched" || mia.Local != "mia" || eva == nil || eva.Result != "unmapped" {
		t.Fatalf("user rows %+v", rep.Users)
	}
	var active int
	f.app.db.QueryRow(`SELECT COUNT(*) FROM sprints WHERE project_id = ? AND state = 'active'`, pd.Project.ID).Scan(&active)
	if active != 1 {
		t.Fatalf("active sprints %d", active)
	}
}

func (f *fixture) issueKey(key string) domain.IssueDetail {
	f.t.Helper()
	var d domain.IssueDetail
	f.admin.must("GET", "/api/issues/"+key, nil, 200, &d)
	return d
}

func TestImportIntoExistingProject(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.admin, map[string]any{"title": "existing"}) // WEB-1
	b := &importer.Bundle{
		Source: "test", SourceURL: "https://src.example",
		Project:  importer.Project{ExternalID: "old", Key: "OLD", Name: "Old"},
		Statuses: []importer.Status{{ExternalID: "a", Name: "to do"}, {ExternalID: "b", Name: "In Review", Position: 1}, {ExternalID: "c", Name: "Blocked", Position: 2}},
		Issues: []importer.Issue{
			{ExternalID: "1", Key: "OLD-1", Number: 1, Title: "collides", StatusID: "a"},
			{ExternalID: "2", Key: "OLD-2", Number: 2, Title: "keeps number", Description: "fixes OLD-1 and OLD-2, not FOO-1", StatusID: "b",
				Comments: []importer.Comment{{Body: "dup of OLD-1"}}},
			{ExternalID: "3", Key: "OLD-3", Number: 3, Title: "blocked", StatusID: "c"},
		},
	}
	rep := mustImport(t, f.app, b, writer.Options{Into: "web", StatusMap: map[string]string{"in review": "Review", "nope": "x"}})
	if rep.ProjectCreated || rep.ProjectKey != "WEB" {
		t.Fatalf("target %+v", rep)
	}
	changes := map[string]string{}
	for _, k := range rep.KeyChanges {
		changes[k.Old] = k.New
	}
	if changes["OLD-1"] != "WEB-4" || changes["OLD-2"] != "WEB-2" || changes["OLD-3"] != "WEB-3" {
		t.Fatalf("key changes %v", changes)
	}
	two := f.issueKey("WEB-2")
	if two.Description != "fixes WEB-4 and WEB-2, not FOO-1" || two.Comments[0].Body != "**Unknown** (imported):\n\ndup of WEB-4" {
		t.Fatalf("rewrite: %q / %q", two.Description, two.Comments[0].Body)
	}
	if f.issueKey("WEB-4").Title != "collides" || f.issueKey("WEB-1").Title != "existing" {
		t.Fatal("numbering")
	}
	var pd projectData
	f.admin.must("GET", "/api/projects/WEB", nil, 200, &pd)
	laneOf := func(id int64) string {
		for _, l := range pd.Lanes {
			if l.ID == id {
				return l.Name
			}
		}
		return ""
	}
	if laneOf(f.issueKey("WEB-4").LaneID) != "To Do" || laneOf(two.LaneID) != "Review" || laneOf(f.issueKey("WEB-3").LaneID) != "Blocked" {
		t.Fatalf("lanes: %v", pd.Lanes)
	}
	if len(pd.Lanes) != 5 || rep.Counts["lanes"].Created != 1 {
		t.Fatalf("expected one new lane, got %d lanes, report %+v", len(pd.Lanes), rep.Counts["lanes"])
	}
	warned := false
	for _, w := range rep.Warnings {
		warned = warned || strings.Contains(w, `"nope"`)
	}
	if !warned {
		t.Fatalf("unused status-map entry should warn: %v", rep.Warnings)
	}
}

func TestImportCreateUsers(t *testing.T) {
	f := newFixture(t)
	b := sampleImportBundle()
	b.Users = append(b.Users, importer.User{ExternalID: "u-noemail", Name: "No Mail", Active: true})
	rep := mustImport(t, f.app, b, writer.Options{CreateUsers: true})
	if rep.Counts["users"].Created != 1 {
		t.Fatalf("users %+v", rep.Counts["users"])
	}
	if !strings.Contains(strings.Join(rep.Warnings, "\n"), "No Mail has no e-mail address") {
		t.Fatalf("missing no-email warning: %v", rep.Warnings)
	}
	var u domain.User
	if err := f.app.db.QueryRow(`SELECT id FROM users WHERE email = 'eva@extern.test'`).Scan(&u.ID); err != nil {
		t.Fatal("eva not created")
	}
	eva, _ := access.UserByID(f.app.db, u.ID)
	if eva.Username != "eva" || eva.HasPassword || eva.IsAdmin || !eva.IsActive {
		t.Fatalf("created user %+v", eva)
	}
	if five := f.issueKey("ABC-5"); *five.ReporterID != eva.ID || five.Comments[0].UserID == nil || strings.Contains(five.Comments[0].Body, "imported") {
		t.Fatalf("reporter/comment should map to the new user")
	}
	// a created user cannot log in with a password
	if code, _ := f.tenv.client().do("POST", "/api/auth/login", map[string]any{"login": "eva", "password": "!import"}); code != 401 {
		t.Fatalf("login with placeholder hash: %d", code)
	}
}

func TestImportSprintConflictAndPermissions(t *testing.T) {
	f := newFixture(t)
	b := sampleImportBundle()
	b.Sprints = append(b.Sprints, importer.Sprint{ExternalID: "sp3", Name: "Old active", State: "active", StartDate: "2025-06-01"})
	rep := mustImport(t, f.app, b, writer.Options{})
	var state string
	f.app.db.QueryRow(`SELECT state FROM sprints WHERE name = 'Old active'`).Scan(&state)
	if state != "closed" || len(rep.Warnings) == 0 {
		t.Fatalf("older active sprint: %s %v", state, rep.Warnings)
	}

	for _, tc := range []struct {
		opt  writer.Options
		want string
	}{
		{writer.Options{As: "mia"}, "only admins may create projects"},
		{writer.Options{As: "vic", Into: "WEB"}, "may not import into WEB"},
		{writer.Options{As: "nobody"}, "not found"},
		{writer.Options{Key: "WEB"}, "already exists"},
	} {
		b := sampleImportBundle()
		b.SourceURL = "https://other.example"
		if _, err := f.app.imports.Apply(context.Background(), b, tc.opt, nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: err %v, want %q", tc.opt, err, tc.want)
		}
	}
	// project owner may import into their project
	b2 := sampleImportBundle()
	b2.SourceURL = "https://third.example"
	if _, err := f.app.imports.Apply(context.Background(), b2, writer.Options{As: "ollie", Into: "WEB"}, nil); err != nil {
		t.Fatalf("owner import: %v", err)
	}
}

func TestImportAttachments(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 100)...)
	os.WriteFile(filepath.Join(dir, "shot.png"), png, 0o644)
	os.WriteFile(filepath.Join(dir, "big.bin"), make([]byte, 1<<20+10), 0o644) // over the 1 MB test limit
	b := sampleImportBundle()
	b.Issues[1].Description = "Bild: ![shot](attachment:a1) und [nope](attachment:missing), [📎 big.bin](attachment:a2)"
	b.Issues[1].Attachments = []importer.Attachment{
		{ExternalID: "a1", Filename: "../../shot.png", Path: filepath.Join(dir, "shot.png"), AuthorID: "u-mia"},
		{ExternalID: "a2", Filename: "big.bin", Path: filepath.Join(dir, "big.bin")},
	}
	b.Issues[0].Comments[1].Body = "siehe ![x](attachment:a1)"
	rep := mustImport(t, f.app, b, writer.Options{})
	if rep.Counts["attachments"].Created != 1 || rep.Counts["attachments"].Skipped != 1 {
		t.Fatalf("attachments %+v warnings %v", rep.Counts["attachments"], rep.Warnings)
	}
	seven := f.issueKey("ABC-7")
	if len(seven.Attachments) != 1 || seven.Attachments[0].Filename != "shot.png" || seven.Attachments[0].Mime != "image/png" {
		t.Fatalf("attachment %+v", seven.Attachments)
	}
	ref := "/api/attachments/" + itoa(seven.Attachments[0].ID) + "?inline=1"
	// references to files that were not imported (unknown, too large) degrade to plain text
	if seven.Description != "Bild: ![shot]("+ref+") und 📎 nope, 📎 big.bin" {
		t.Fatalf("description %q", seven.Description)
	}
	if body := f.issueKey("ABC-5").Comments[1].Body; body != "siehe ![x]("+ref+")" {
		t.Fatalf("comment %q", body)
	}
	resp := f.admin.raw("GET", "/api/attachments/"+itoa(seven.Attachments[0].ID), nil, "")
	if resp.StatusCode != 200 {
		t.Fatalf("download %d", resp.StatusCode)
	}
	resp.Body.Close()
	// re-run: attachment not downloaded again
	rep2 := mustImport(t, f.app, b, writer.Options{})
	if rep2.Counts["attachments"].Created != 0 || len(f.issueKey("ABC-7").Attachments) != 1 {
		t.Fatalf("re-run attachments %+v", rep2.Counts["attachments"])
	}
	// re-run with --no-attachments: references keep pointing to the files of the first run
	mustImport(t, f.app, b, writer.Options{NoAttachments: true})
	if d := f.issueKey("ABC-7").Description; d != "Bild: ![shot]("+ref+") und 📎 nope, 📎 big.bin" {
		t.Fatalf("re-run --no-attachments description %q", d)
	}
}

func TestImportWithoutAttachmentsDegradesReferences(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "shot.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644)
	b := sampleImportBundle()
	b.Issues[1].Description = "Bild: ![shot \\[1\\].png](attachment:a1)\nLog: [📎 run.log](attachment:a2) bleibt attachment:a1 im Text"
	b.Issues[1].Attachments = []importer.Attachment{
		{ExternalID: "a1", Filename: "shot.png", Path: filepath.Join(dir, "shot.png")},
		{ExternalID: "a2", Filename: "run.log", Path: filepath.Join(dir, "shot.png")},
	}
	b.Issues[0].Comments[1].Body = "siehe ![x.png](attachment:a1)"
	rep := mustImport(t, f.app, b, writer.Options{NoAttachments: true})
	if rep.Counts["attachments"].Skipped != 2 || len(f.issueKey("ABC-7").Attachments) != 0 {
		t.Fatalf("attachments %+v", rep.Counts["attachments"])
	}
	want := "Bild: 📎 shot \\[1\\].png\nLog: 📎 run.log bleibt attachment:a1 im Text"
	if d := f.issueKey("ABC-7").Description; d != want {
		t.Fatalf("description %q, want %q", d, want)
	}
	if body := f.issueKey("ABC-5").Comments[1].Body; body != "siehe 📎 x.png" {
		t.Fatalf("comment %q", body)
	}
}

func TestImportIdempotentRerun(t *testing.T) {
	f := newFixture(t)
	mustImport(t, f.app, sampleImportBundle(), writer.Options{})
	b := sampleImportBundle()
	b.Issues[1].Title = "Seven (renamed)"
	b.Issues[1].Comments = []importer.Comment{{ExternalID: "c9", Body: "new comment"}}
	b.Links = append(b.Links, importer.Link{Type: "relates", SourceID: "i5", TargetID: "i7"})
	rep := mustImport(t, f.app, b, writer.Options{})
	if rep.ProjectCreated || rep.Counts["issues"].Created != 0 || rep.Counts["issues"].Updated != 4 {
		t.Fatalf("issues %+v", rep.Counts["issues"])
	}
	if rep.Counts["comments"].Created != 1 || rep.Counts["comments"].Skipped != 2 || rep.Counts["links"].Created != 1 {
		t.Fatalf("comments %+v links %+v", rep.Counts["comments"], rep.Counts["links"])
	}
	if f.issueKey("ABC-7").Title != "Seven (renamed)" {
		t.Fatal("title not updated")
	}
	var issues, comments int
	f.app.db.QueryRow(`SELECT COUNT(*) FROM issues i JOIN projects p ON p.id = i.project_id WHERE p.key = 'ABC'`).Scan(&issues)
	f.app.db.QueryRow(`SELECT COUNT(*) FROM comments`).Scan(&comments)
	if issues != 4 || comments != 3 {
		t.Fatalf("duplicates: %d issues, %d comments", issues, comments)
	}
	var sprints int
	f.app.db.QueryRow(`SELECT COUNT(*) FROM sprints`).Scan(&sprints)
	if sprints != 2 {
		t.Fatalf("sprints duplicated: %d", sprints)
	}
}

func TestImportDryRunWritesNothing(t *testing.T) {
	f := newFixture(t)
	var before struct{ users, projects, issues, maps int }
	count := func() (u, p, i, m int) {
		f.app.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&u)
		f.app.db.QueryRow(`SELECT COUNT(*) FROM projects`).Scan(&p)
		f.app.db.QueryRow(`SELECT COUNT(*) FROM issues`).Scan(&i)
		f.app.db.QueryRow(`SELECT COUNT(*) FROM import_map`).Scan(&m)
		return
	}
	before.users, before.projects, before.issues, before.maps = count()
	b := sampleImportBundle()
	b.Issues[0].Attachments = []importer.Attachment{{ExternalID: "x", Filename: "x.txt", Path: "/does/not/exist"}}
	rep := mustImport(t, f.app, b, writer.Options{DryRun: true, CreateUsers: true})
	if !rep.DryRun || rep.Counts["issues"].Created != 4 || rep.Counts["users"].Created != 1 || rep.Counts["attachments"].Created != 1 {
		t.Fatalf("dry-run report %+v", rep.Counts)
	}
	u, p, i, m := count()
	if u != before.users || p != before.projects || i != before.issues || m != before.maps {
		t.Fatalf("dry run wrote data: users %d→%d projects %d→%d issues %d→%d maps %d→%d", before.users, u, before.projects, p, before.issues, i, before.maps, m)
	}
	if code, _ := f.admin.do("GET", "/api/projects/ABC", nil); code != 404 {
		t.Fatalf("project exists after dry run: %d", code)
	}
}

func TestImportLabelAndTypeDefinitions(t *testing.T) {
	f := newFixture(t)
	b := sampleImportBundle()
	b.Labels = []importer.Label{{Name: "ui", Color: "teal"}, {Name: "Unused", Color: "mauve"}}
	b.IssueTypes = []importer.IssueType{{Name: "Bug", Icon: "bug", Color: "orange"}, {Name: "Aufgabe", Icon: "rocket", IsDefault: true}}
	rep := mustImport(t, f.app, b, writer.Options{})
	ls := f.projectLabels("ABC")
	if len(ls) != 3 || ls[1].Name != "ui" || ls[1].Color != "teal" || ls[2].Name != "Unused" || ls[2].Color == "mauve" {
		t.Fatalf("labels = %+v", ls)
	}
	ts := f.projectTypes("ABC")
	if len(ts) != 2 || ts[0].Name != "Bug" || ts[0].Color != "orange" || ts[0].IsDefault || ts[1].Name != "Aufgabe" || ts[1].Icon != "task" || !ts[1].IsDefault {
		t.Fatalf("types = %+v", ts)
	}
	if !strings.Contains(strings.Join(rep.Warnings, "\n"), "unknown colour") {
		t.Fatalf("no colour warning: %v", rep.Warnings)
	}

	// A new project without any type information starts with the default types.
	nb := sampleImportBundle()
	nb.Project.Key, nb.Project.ExternalID = "NOT", "p2"
	for i := range nb.Issues {
		nb.Issues[i].Type = ""
		nb.Issues[i].ExternalID += "-n"
		nb.Issues[i].ParentID = ""
	}
	nb.Links = nil
	mustImport(t, f.app, nb, writer.Options{})
	if ts := f.projectTypes("NOT"); len(ts) != 3 || !ts[0].IsDefault {
		t.Fatalf("default types = %+v", ts)
	}

	// An existing project keeps its default type, even when the bundle brings a new default.
	eb := sampleImportBundle()
	eb.SourceURL = "https://other.example"
	eb.IssueTypes = []importer.IssueType{{Name: "Epic", IsDefault: true}}
	mustImport(t, f.app, eb, writer.Options{Into: "WEB"})
	for _, ty := range f.projectTypes("WEB") {
		if ty.IsDefault != (ty.Name == "Task") {
			t.Fatalf("existing project's default changed: %+v", f.projectTypes("WEB"))
		}
	}
}

func TestImportUserMapAndMentions(t *testing.T) {
	f := newFixture(t)
	b := sampleImportBundle()
	b.Users[1].Username, b.Users[1].Email = "eextern", "" // hidden e-mail, no matching username
	b.Users[0].Username = "mmueller"                      // matched by e-mail to mia
	b.Issues[0].Description = "Hallo @eextern und @mmueller, mail an x@eextern.de, @unknown bleibt."
	b.Issues[0].Comments[0].Body = "@EEXTERN bitte prüfen"

	if _, err := f.app.imports.Apply(context.Background(), sampleImportBundle(), writer.Options{UserMap: map[string]string{"eva extern": "nobody"}, DryRun: true}, nil); err == nil ||
		!strings.Contains(err.Error(), "nobody") {
		t.Fatalf("unknown --user-map target: %v", err)
	}
	rep := mustImport(t, f.app, b, writer.Options{UserMap: map[string]string{"eextern": "ollie@example.com"}})
	for _, u := range rep.Users {
		if u.Result != "matched" {
			t.Fatalf("user rows %+v", rep.Users)
		}
	}
	five := f.issueKey("ABC-5")
	if five.ReporterID == nil || *five.ReporterID != f.uid["ollie"] {
		t.Fatalf("reporter not mapped: %v", five.ReporterID)
	}
	if want := "Hallo @ollie und @mia, mail an x@eextern.de, @unknown bleibt."; five.Description != want {
		t.Fatalf("mentions:\n got %q\nwant %q", five.Description, want)
	}
	if five.Comments[0].Body != "@ollie bitte prüfen" {
		t.Fatalf("comment mention %q", five.Comments[0].Body)
	}
}

func TestImportSkipsPeopleWhoLeft(t *testing.T) {
	f := newFixture(t)
	b := sampleImportBundle()
	b.Users = append(b.Users,
		importer.User{ExternalID: "u-gone", Name: "[X] Gerd Gone", Email: "gerd@extern.test", Active: true},
		importer.User{ExternalID: "u-off", Name: "Olga Off", Email: "olga@extern.test", Active: false},
		importer.User{ExternalID: "u-skip", Name: "Sam Skip", Email: "sam@extern.test", Username: "sam", Active: true},
		importer.User{ExternalID: "u-mia2", Name: "[x ] Mia", Email: "mia@example.com", Active: false}, // left, but has an account: still matched
	)
	b.Issues[1].AssigneeID, b.Issues[2].AssigneeID, b.Issues[3].AssigneeID = "u-gone", "u-off", "u-skip"
	b.Issues[0].Comments[0].AuthorID = "u-mia2"
	rep := mustImport(t, f.app, b, writer.Options{CreateUsers: true, UserMap: map[string]string{"sam": "-"}})
	got := map[string]string{}
	for _, u := range rep.Users {
		got[u.Name] = u.Result + "/" + u.Note
	}
	want := map[string]string{"[X] Gerd Gone": "unmapped/inactive in source", "Olga Off": "unmapped/inactive in source",
		"Sam Skip": "skipped/--user-map", "[x ] Mia": "matched/", "Eva Extern": "created/"}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s: %q, want %q", name, got[name], w)
		}
	}
	var n int
	f.app.db.QueryRow(`SELECT COUNT(*) FROM users WHERE email IN ('gerd@extern.test', 'olga@extern.test', 'sam@extern.test')`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d people who left were created", n)
	}
	if f.issueKey("ABC-7").AssigneeID != nil {
		t.Fatal("assignee of a skipped person was set")
	}
}

// The texts an import writes follow --lang, else the acting user's language (the fixture admin uses English).
func TestImportTextsFollowTheLanguage(t *testing.T) {
	for _, c := range []struct {
		lang                             string
		lanes                            []string
		task, prefix, untitled, userLang string
	}{
		{"", []string{"To Do", "In Progress", "Done"}, "Task", "**Ghost** (imported):", "(untitled)", "en"},
		{"de", []string{"Zu erledigen", "In Arbeit", "Erledigt"}, "Aufgabe", "**Ghost** (importiert):", "(ohne Titel)", "de"},
	} {
		f := newFixture(t)
		b := &importer.Bundle{
			Source: "test", SourceURL: "https://src.example",
			Project: importer.Project{ExternalID: "p", Key: "LNG", Name: "Lang"},
			Users:   []importer.User{{ExternalID: "eva", Name: "Eva Extern", Email: "eva@extern.test", Active: true}},
			Issues: []importer.Issue{{ExternalID: "1", Key: "LNG-1", Number: 1, Title: "  ",
				Comments: []importer.Comment{{AuthorID: "eva", AuthorName: "Eva Extern", Body: "hi"}, {AuthorName: "Ghost", Body: "boo"}}}},
		}
		// no statuses: the new project gets default lanes; no types: the default types
		mustImport(t, f.app, b, writer.Options{Lang: c.lang, CreateUsers: true, UserMap: map[string]string{}})
		var pd struct {
			Lanes []domain.Lane      `json:"lanes"`
			Types []domain.IssueType `json:"issue_types"`
		}
		f.admin.must("GET", "/api/projects/LNG", nil, 200, &pd)
		var lanes []string
		for _, l := range pd.Lanes {
			lanes = append(lanes, l.Name)
		}
		if strings.Join(lanes, ",") != strings.Join(c.lanes, ",") || pd.Types[0].Name != c.task {
			t.Fatalf("lang %q: lanes %v, first type %q", c.lang, lanes, pd.Types[0].Name)
		}
		one := f.issue("LNG-1")
		if one.Title != c.untitled || len(one.Comments) != 2 || !strings.HasPrefix(one.Comments[1].Body, c.prefix) {
			t.Fatalf("lang %q: title %q, comments %+v", c.lang, one.Title, one.Comments)
		}
		var userLang string
		if err := f.app.db.QueryRow(`SELECT lang FROM users WHERE email = 'eva@extern.test'`).Scan(&userLang); err != nil || userLang != c.userLang {
			t.Fatalf("lang %q: created user's language %q (%v)", c.lang, userLang, err)
		}
	}
}
