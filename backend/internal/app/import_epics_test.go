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

// "From the previous release" survives export and import; a start date of the source turns it off on
// a re-run, a source without either keeps it; non-epics never carry it.
func TestImportStartAfterRelease(t *testing.T) {
	f := newFixture(t)
	b := epicBundle()
	b.Issues[0].StartAfterRelease = true // with a start date: the flag wins
	b.Issues[2].StartAfterRelease = true // a story
	rep := mustImport(t, f.app, b, writer.Options{})
	if e := f.issueKey("EP-1"); !e.StartAfterRelease || e.StartDate != nil {
		t.Fatalf("flagged epic: %v %v", e.StartAfterRelease, e.StartDate)
	}
	if f.issueKey("EP-3").StartAfterRelease || !hasWarning(rep, "EP-3: start/target date ignored") {
		t.Fatalf("story carries the flag (warnings %v)", rep.Warnings)
	}
	out, err := f.app.imports.Export("EP", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !out.Issues[0].StartAfterRelease || out.Issues[0].StartDate != "" {
		t.Fatalf("export: %+v", out.Issues[0])
	}

	// re-run without flag or start: kept; with a start date: replaced
	b = epicBundle()
	b.Issues[0].StartDate = ""
	mustImport(t, f.app, b, writer.Options{})
	if !f.issueKey("EP-1").StartAfterRelease {
		t.Fatal("flag lost on a re-run without a start")
	}
	mustImport(t, f.app, epicBundle(), writer.Options{})
	if e := f.issueKey("EP-1"); e.StartAfterRelease || e.StartDate == nil || *e.StartDate != "2027-01-01" {
		t.Fatalf("re-run with a start: %v %v", e.StartAfterRelease, e.StartDate)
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

// A re-run after the epic type was renamed in Kanban keeps the epics: the source's epic type maps
// to the renamed type instead of becoming a new normal type that would turn the epics into plain
// issues (their dates and members gone, the epics back in their sprint).
func TestImportReRunAfterEpicTypeRenamed(t *testing.T) {
	f := newFixture(t)
	mustImport(t, f.app, epicBundle(), writer.Options{})
	var et domain.IssueType
	for _, ty := range f.projectTypes("EP") {
		if ty.IsEpic {
			et = ty
		}
	}
	f.admin.must("PATCH", "/api/issue-types/"+itoa(et.ID), map[string]any{"name": "Vorhaben"}, 200, nil)

	rep := mustImport(t, f.app, epicBundle(), writer.Options{})
	if !hasWarning(rep, `epic type "Epic" is mapped to the epic type "Vorhaben"`) || rep.Counts["epics"].Updated != 2 {
		t.Fatalf("warnings %v, epics %+v", rep.Warnings, rep.Counts["epics"])
	}
	if ts := f.projectTypes("EP"); len(ts) != 2 {
		t.Fatalf("types: %+v", ts)
	}
	e1 := f.issueKey("EP-1")
	if e1.TypeID == nil || *e1.TypeID != et.ID || e1.SprintID != nil || e1.TargetDate == nil || len(e1.Children) != 2 || len(e1.Subtasks) != 0 {
		t.Fatalf("epic after the re-run: %+v, %d children, %d subtasks", e1.IssueSummary, len(e1.Children), len(e1.Subtasks))
	}
}

// Ids of an earlier run that live in another project are never used for epics or parents.
func TestImportEpicReferencesStayInTheProject(t *testing.T) {
	f := newFixture(t)
	mustImport(t, f.app, epicBundle(), writer.Options{}) // project EP: e1 epic, s1 story
	b := epicBundle()
	b.Project = importer.Project{ExternalID: "p-other", Key: "OT", Name: "Other"}
	b.Issues = []importer.Issue{
		{ExternalID: "x1", Number: 1, Key: "OT-1", Title: "Member elsewhere", Type: "Story", EpicID: "e1", Rank: 1},
		{ExternalID: "x2", Number: 2, Key: "OT-2", Title: "Subtask elsewhere", Type: "Story", ParentID: "s1", Rank: 2},
	}
	rep := mustImport(t, f.app, b, writer.Options{})
	x1, x2 := f.issueKey("OT-1"), f.issueKey("OT-2")
	if x1.EpicID != nil || x2.ParentID != nil {
		t.Fatalf("cross-project references: epic %v, parent %v", x1.EpicID, x2.ParentID)
	}
	if !hasWarning(rep, "OT-1: epic e1 is not part of the import") || !hasWarning(rep, "OT-2: parent issue s1 is not part of the import") {
		t.Fatalf("warnings: %v", rep.Warnings)
	}
	if e1 := f.issueKey("EP-1"); len(e1.Children) != 2 {
		t.Fatalf("epic in EP changed: %+v", e1.Children)
	}
}

// The bundle's epic type cannot be the project's default type, nor a type whose issues are
// subtasks or have subtasks: it is imported as a normal type, with a warning.
func TestImportEpicTypeRefusedByTheProject(t *testing.T) {
	bundle := func(epicType string) *importer.Bundle {
		b := epicBundle()
		b.IssueTypes = []importer.IssueType{{Name: epicType, IsEpic: true}}
		b.Issues = b.Issues[:3]
		b.Issues[0].Type, b.Issues[1].Type = epicType, epicType
		return b
	}
	f := newFixture(t)
	types := f.projectTypes("WEB")
	task, bug := types[0], types[1]
	rep := mustImport(t, f.app, bundle(task.Name), writer.Options{Into: "WEB"})
	if !hasWarning(rep, `issue type "`+task.Name+`" is the default type of project WEB and cannot be its epic type`) || rep.Counts["epics"] != nil {
		t.Fatalf("default type: warnings %v, epics %+v", rep.Warnings, rep.Counts["epics"])
	}

	f = newFixture(t)
	parent := f.createIssue(f.member, map[string]any{"title": "bug with subtask", "type_id": bug.ID})
	f.createIssue(f.member, map[string]any{"title": "sub", "parent_id": parent.ID})
	rep = mustImport(t, f.app, bundle(bug.Name), writer.Options{Into: "WEB"})
	if !hasWarning(rep, `issue type "Bug" cannot become the epic type of project WEB: 1 of its issues`) || rep.Counts["epics"] != nil {
		t.Fatalf("type with subtasks: warnings %v, epics %+v", rep.Warnings, rep.Counts["epics"])
	}
	for _, ty := range f.projectTypes("WEB") {
		if ty.IsEpic {
			t.Fatalf("epic type set: %+v", ty)
		}
	}
	if d := f.issue(parent.Key); len(d.Subtasks) != 1 || d.ParentID != nil {
		t.Fatalf("existing hierarchy changed: %+v", d.IssueSummary)
	}
}

// A re-run whose source changed the hierarchy brings local data in line with the epic rules and
// reports each correction; the dry run of that re-run changes nothing.
func TestImportReRunEnforcesEpicRules(t *testing.T) {
	f := newFixture(t)
	mustImport(t, f.app, epicBundle(), writer.Options{})
	// Kanban-side changes: a local issue joins epic one, another becomes a subtask of the member s1.
	var local, sub domain.IssueSummary
	f.admin.must("POST", "/api/projects/EP/issues", map[string]any{"title": "local member", "epic_id": f.issueKey("EP-1").ID}, 201, &local)
	f.admin.must("POST", "/api/projects/EP/issues", map[string]any{"title": "local subtask", "parent_id": f.issueKey("EP-3").ID}, 201, &sub)

	// The source turns epic one into a story and the member s1 into an epic.
	b := epicBundle()
	b.Issues[0].Type = "Story"
	b.Issues[2].Type = "Epic"
	snapshot := func() string {
		var out []string
		for _, k := range []string{"EP-1", "EP-3", "EP-4", local.Key, sub.Key} {
			d := f.issueKey(k)
			out = append(out, k+":"+itoa(ptrOr(d.TypeID))+"/"+itoa(ptrOr(d.EpicID))+"/"+itoa(ptrOr(d.ParentID))+"/"+itoa(ptrOr(d.SprintID))+"/"+strPtrOr(d.TargetDate))
		}
		return strings.Join(out, " ")
	}
	before := snapshot()
	mustImport(t, f.app, b, writer.Options{DryRun: true})
	if after := snapshot(); after != before {
		t.Fatalf("dry run changed data:\n%s\n%s", before, after)
	}

	rep := mustImport(t, f.app, b, writer.Options{})
	e1, s1, s2, l, ls := f.issueKey("EP-1"), f.issueKey("EP-3"), f.issueKey("EP-4"), f.issueKey(local.Key), f.issueKey(sub.Key)
	if e1.StartDate != nil || e1.TargetDate != nil || len(e1.Children) != 0 || e1.SprintID == nil {
		t.Fatalf("former epic: %+v, children %d", e1.IssueSummary, len(e1.Children))
	}
	if l.EpicID != nil {
		t.Fatalf("local issue kept the former epic: %+v", l.IssueSummary)
	}
	if s1.EpicID != nil || s1.SprintID != nil || len(s1.Subtasks) != 0 {
		t.Fatalf("new epic: %+v, subtasks %d", s1.IssueSummary, len(s1.Subtasks))
	}
	for _, d := range []domain.IssueDetail{s2, ls} { // the source's and the local subtask join the new epic
		if d.ParentID != nil || d.EpicID == nil || *d.EpicID != s1.ID {
			t.Fatalf("subtask of the new epic: %+v", d.IssueSummary)
		}
	}
	for _, w := range []string{"EP-3: epics are not planned in sprints", "EP-3: epics cannot belong to an epic", "EP-4: sub-task of an epic",
		"1 sub-tasks of epics became issues of the epic", "1 issues left an epic that is no epic any more", "1 issues that are no epics lost their start / target date"} {
		if !hasWarning(rep, w) {
			t.Errorf("missing warning %q in %v", w, rep.Warnings)
		}
	}
}

// A parent that only an earlier run imported (e.g. a later run with a filter) is checked like
// one of the bundle: an epic takes the issue as a member, a subtask cannot be a parent.
func TestImportParentsFromAnEarlierRun(t *testing.T) {
	f := newFixture(t)
	mustImport(t, f.app, epicBundle(), writer.Options{}) // EP-1 epic, EP-3 story, EP-4 its subtask
	b := epicBundle()
	b.Issues = []importer.Issue{
		{ExternalID: "n1", Number: 20, Key: "EP-20", Title: "below the epic", Type: "Story", ParentID: "e1", Rank: 20},
		{ExternalID: "n2", Number: 21, Key: "EP-21", Title: "below a subtask", Type: "Story", ParentID: "s2", Rank: 21},
		{ExternalID: "n3", Number: 22, Key: "EP-22", Title: "below the story", Type: "Story", ParentID: "s1", Rank: 22},
	}
	rep := mustImport(t, f.app, b, writer.Options{})
	e1, s1, s2 := f.issueKey("EP-1"), f.issueKey("EP-3"), f.issueKey("EP-4")
	n1, n2, n3 := f.issueKey("EP-20"), f.issueKey("EP-21"), f.issueKey("EP-22")
	if n1.ParentID != nil || n1.EpicID == nil || *n1.EpicID != e1.ID {
		t.Fatalf("issue below the epic: %+v", n1.IssueSummary)
	}
	if n2.ParentID != nil || !hasWarning(rep, "EP-21: multi-level hierarchy — imported as a \"relates\" link to s2") {
		t.Fatalf("subtask of a subtask: %+v, warnings %v", n2.IssueSummary, rep.Warnings)
	}
	var links int
	f.app.db.QueryRow(`SELECT COUNT(*) FROM issue_links WHERE type = 'relates' AND source_id = ? AND target_id = ?`, s2.ID, n2.ID).Scan(&links)
	if links != 1 {
		t.Fatalf("no fallback link EP-4 → EP-21")
	}
	if n3.ParentID == nil || *n3.ParentID != s1.ID || n3.EpicID != nil {
		t.Fatalf("subtask of a story: %+v", n3.IssueSummary)
	}
}

func ptrOr(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func strPtrOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
