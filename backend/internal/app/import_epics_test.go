package app

// Imports with epics: epic type, membership, roadmap dates, fallbacks, re-runs and dry runs.

import (
	"kanban/internal/domain"
	"kanban/internal/importer"
	"kanban/internal/importer/writer"
	"strings"
	"testing"
)

func epicBundle() *importer.Bundle {
	b := &importer.Bundle{
		Source: "test", SourceURL: "https://epics.example",
		Project:  importer.Project{ExternalID: "p-ep", Key: "EP", Name: "Epics", UseSprints: true},
		Statuses: []importer.Status{{ExternalID: "open", Name: "Open"}, {ExternalID: "done", Name: "Done", IsDone: true, Position: 1}},
		Sprints:  []importer.Sprint{{ExternalID: "sp", Name: "S1", State: "active"}},
		// only the epic type is defined (even as default): it must still not become the default
		IssueTypes: []importer.IssueType{{Name: "Epic", Icon: "epic", IsEpic: true, IsDefault: true}},
		Issues: []importer.Issue{
			{ExternalID: "e1", Number: 1, Title: "Epic one", Type: "Epic", StatusID: "open", SprintID: "sp", StartDate: "2027-01-01", TargetDate: "2027-03-31", Rank: 1},
			{ExternalID: "e2", Number: 2, Title: "Epic two", Type: "Epic", EpicID: "e1", StartDate: "2027-05-01", TargetDate: "2027-04-01", Rank: 2},
			{ExternalID: "s1", Number: 3, Title: "Member", Type: "Story", EpicID: "e1", SprintID: "sp", Rank: 3},
			{ExternalID: "s2", Number: 4, Title: "Subtask with an epic", Type: "Story", ParentID: "s1", EpicID: "e1", Rank: 4},
			{ExternalID: "s3", Number: 5, Title: "Subtask of an epic", Type: "Story", ParentID: "e1", Rank: 5},
			{ExternalID: "s4", Number: 6, Title: "Epic is no epic", Type: "Story", EpicID: "s1", TargetDate: "2027-01-01", Rank: 6},
			{ExternalID: "s5", Number: 7, Title: "Epic elsewhere", Type: "Story", EpicID: "gone", Rank: 7},
		},
	}
	for i := range b.Issues {
		b.Issues[i].Key = "EP-" + itoa(b.Issues[i].Number)
	}
	return b
}

func hasWarning(rep *writer.Report, sub string) bool {
	for _, w := range rep.Warnings {
		if strings.Contains(w, sub) {
			return true
		}
	}
	return false
}

func TestImportEpics(t *testing.T) {
	f := newFixture(t)

	// The dry run counts epics and memberships exactly, and stores nothing.
	rep := mustImport(t, f.app, epicBundle(), writer.Options{DryRun: true})
	if c, m := rep.Counts["epics"], rep.Counts["memberships"]; c == nil || m == nil || c.Created != 2 || m.Created != 2 || m.Skipped != 4 {
		t.Fatalf("dry-run counts: epics %+v memberships %+v", c, m)
	}
	if code, _ := f.admin.do("GET", "/api/projects/EP", nil); code != 404 {
		t.Fatalf("project exists after dry run: %d", code)
	}

	rep = mustImport(t, f.app, epicBundle(), writer.Options{})
	if c, m := rep.Counts["epics"], rep.Counts["memberships"]; c.Created != 2 || m.Created != 2 || m.Skipped != 4 {
		t.Fatalf("counts: epics %+v memberships %+v", c, m)
	}
	ts := f.projectTypes("EP")
	if len(ts) != 2 || ts[0].Name != "Story" || !ts[0].IsDefault || ts[0].IsEpic || ts[1].Name != "Epic" || !ts[1].IsEpic || ts[1].IsDefault {
		t.Fatalf("types: %+v", ts)
	}
	e1, e2 := f.issueKey("EP-1"), f.issueKey("EP-2")
	if e1.SprintID != nil || e1.EpicID != nil || e1.StartDate == nil || *e1.StartDate != "2027-01-01" || e1.TargetDate == nil || *e1.TargetDate != "2027-03-31" {
		t.Fatalf("epic one: %+v", e1.IssueSummary)
	}
	if e2.EpicID != nil || e2.StartDate != nil || e2.TargetDate == nil || *e2.TargetDate != "2027-04-01" {
		t.Fatalf("epic two (nested epic, start after target): %+v", e2.IssueSummary)
	}
	member, sub, subOfEpic, noEpic, lost := f.issueKey("EP-3"), f.issueKey("EP-4"), f.issueKey("EP-5"), f.issueKey("EP-6"), f.issueKey("EP-7")
	if member.EpicID == nil || *member.EpicID != e1.ID || member.SprintID == nil {
		t.Fatalf("member: %+v", member.IssueSummary)
	}
	if sub.ParentID == nil || *sub.ParentID != member.ID || sub.EpicID != nil {
		t.Fatalf("subtask keeps its parent, not an epic of its own: %+v", sub.IssueSummary)
	}
	if subOfEpic.ParentID != nil || subOfEpic.EpicID == nil || *subOfEpic.EpicID != e1.ID {
		t.Fatalf("subtask of an epic joins the epic: %+v", subOfEpic.IssueSummary)
	}
	if noEpic.EpicID != nil || noEpic.TargetDate != nil || lost.EpicID != nil {
		t.Fatalf("impossible memberships / dates: %+v %+v", noEpic.IssueSummary, lost.IssueSummary)
	}
	if len(e1.Children) != 2 {
		t.Fatalf("children of epic one: %+v", e1.Children)
	}
	// impossible memberships became "relates" links
	for _, l := range [][2]domain.IssueDetail{{e1, e2}, {e1, sub}, {member, noEpic}} {
		var n int
		f.app.db.QueryRow(`SELECT COUNT(*) FROM issue_links WHERE type = 'relates' AND source_id = ? AND target_id = ?`, l[0].ID, l[1].ID).Scan(&n)
		if n != 1 {
			t.Errorf("no fallback link %s → %s", l[0].Key, l[1].Key)
		}
	}
	for _, w := range []string{"EP-1: epics are not planned in sprints", "EP-2: epics cannot belong to an epic", "EP-2: start date 2027-05-01 is after",
		"EP-4: subtasks belong to their parent's epic", "EP-5: sub-task of an epic", "EP-6: s1 is not an epic", "EP-6: start/target date ignored",
		"EP-7: epic gone is not part of the import"} {
		if !hasWarning(rep, w) {
			t.Errorf("missing warning %q in %v", w, rep.Warnings)
		}
	}

	// Re-run: membership and dates are updated like other fields, nothing is duplicated. A date the
	// source no longer provides keeps what was planned here (e.g. on the roadmap).
	b := epicBundle()
	b.Issues[0].TargetDate = "2027-06-30"
	b.Issues[0].StartDate = ""
	b.Issues[2].EpicID = "" // the member leaves its epic
	b.Issues[6].EpicID = "e2"
	rep = mustImport(t, f.app, b, writer.Options{})
	if c, m := rep.Counts["epics"], rep.Counts["memberships"]; c.Created != 0 || c.Updated != 2 || m.Created != 0 || m.Updated != 2 || rep.Counts["links"].Created != 0 {
		t.Fatalf("re-run counts: epics %+v memberships %+v links %+v", c, m, rep.Counts["links"])
	}
	if d := f.issueKey("EP-1"); d.TargetDate == nil || *d.TargetDate != "2027-06-30" || d.StartDate == nil || *d.StartDate != "2027-01-01" || len(d.Children) != 1 {
		t.Fatalf("epic one after re-run: %+v / %d children", d.IssueSummary, len(d.Children))
	}
	if f.issueKey("EP-3").EpicID != nil {
		t.Fatal("membership not removed on re-run")
	}
	if d := f.issueKey("EP-7"); d.EpicID == nil || *d.EpicID != e2.ID {
		t.Fatalf("membership not set on re-run: %v", d.EpicID)
	}
	if len(f.projectTypes("EP")) != 2 {
		t.Fatalf("types duplicated: %+v", f.projectTypes("EP"))
	}
}

// A project has one epic type: the bundle's epic type maps to it by name, is imported as a
// normal type when the names differ, and becomes the epic type when the project has none.
func TestImportEpicTypeIntoExistingProject(t *testing.T) {
	bundle := func() *importer.Bundle {
		b := epicBundle()
		b.Issues = b.Issues[:3] // e1, e2 (nested), s1 (member)
		return b
	}
	find := func(f *fixture, title string) domain.IssueSummary {
		t.Helper()
		var list []domain.IssueSummary
		f.admin.must("GET", "/api/projects/WEB/issues?include_closed=1", nil, 200, &list)
		for _, is := range list {
			if is.Title == title {
				return is
			}
		}
		t.Fatalf("issue %q not found", title)
		return domain.IssueSummary{}
	}

	// same name (case-insensitive) → the existing epic type
	f := newFixture(t)
	f.owner.must("POST", "/api/projects/WEB/issue-types", map[string]any{"name": "EPIC", "is_epic": true}, 201, nil)
	before := len(f.projectTypes("WEB"))
	rep := mustImport(t, f.app, bundle(), writer.Options{Into: "WEB"})
	if len(f.projectTypes("WEB")) != before || rep.Counts["epics"].Created != 2 || rep.Counts["memberships"].Created != 1 {
		t.Fatalf("types %+v, counts %+v / %+v", f.projectTypes("WEB"), rep.Counts["epics"], rep.Counts["memberships"])
	}
	if m := find(f, "Member"); m.EpicID == nil || *m.EpicID != find(f, "Epic one").ID {
		t.Fatalf("member: %+v", m)
	}

	// another epic type → the source's type is a normal type, memberships become links
	f = newFixture(t)
	f.owner.must("POST", "/api/projects/WEB/issue-types", map[string]any{"name": "Initiative", "is_epic": true}, 201, nil)
	rep = mustImport(t, f.app, bundle(), writer.Options{Into: "WEB"})
	if !hasWarning(rep, `already has the epic type "Initiative"`) || rep.Counts["epics"] != nil || rep.Counts["memberships"].Created != 0 {
		t.Fatalf("warnings %v, counts %+v / %+v", rep.Warnings, rep.Counts["epics"], rep.Counts["memberships"])
	}
	for _, ty := range f.projectTypes("WEB") {
		if ty.IsEpic != (ty.Name == "Initiative") {
			t.Fatalf("types: %+v", f.projectTypes("WEB"))
		}
	}
	if e := find(f, "Epic one"); e.StartDate != nil || e.SprintID == nil || find(f, "Member").EpicID != nil {
		t.Fatalf("issues of a normal type are no epics: %+v", e)
	}

	// no epic type yet → the source's epic type becomes it
	f = newFixture(t)
	rep = mustImport(t, f.app, bundle(), writer.Options{Into: "WEB"})
	if !hasWarning(rep, `issue type "Epic" is now the epic type of project WEB`) || rep.Counts["epics"].Created != 2 {
		t.Fatalf("warnings %v, counts %+v", rep.Warnings, rep.Counts["epics"])
	}
	if m := find(f, "Member"); m.EpicID == nil || *m.EpicID != find(f, "Epic one").ID {
		t.Fatalf("member: %+v", m)
	}
}
