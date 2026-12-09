package app

import (
	"strings"
	"testing"

	"kanban/internal/domain"
)

// epicType creates a type "Epic" and makes it the project's epic type.
func (f *fixture) epicType() domain.IssueType {
	f.t.Helper()
	var et domain.IssueType
	f.owner.must("POST", "/api/projects/WEB/issue-types", map[string]any{"name": "Epic", "is_epic": true}, 201, &et)
	if !et.IsEpic {
		f.t.Fatalf("epic type = %+v", et)
	}
	return et
}

func (f *fixture) doneLane() int64 {
	for _, l := range f.lanes {
		if l.IsDone {
			return l.ID
		}
	}
	f.t.Fatal("no done lane")
	return 0
}

func hasActivity(d domain.IssueDetail, field, oldV, newV string) bool {
	for _, a := range d.Activities {
		if a.Field == field && a.OldValue == oldV && a.NewValue == newV {
			return true
		}
	}
	return false
}

func TestEpicTypeIsOnePerProjectAndNeverTheDefault(t *testing.T) {
	f := newFixture(t)
	types := f.projectTypes("WEB")
	task, bug := types[0], types[1]

	// Only owners configure it.
	f.member.must("PATCH", "/api/issue-types/"+itoa(bug.ID), map[string]any{"is_epic": true}, 403, nil)

	// The default type cannot be the epic type, in either order.
	if code, data := f.owner.do("PATCH", "/api/issue-types/"+itoa(task.ID), map[string]any{"is_epic": true}); code != 400 || errCode(data) != "epic_default" {
		t.Fatalf("default as epic: %d %s", code, data)
	}
	if code, data := f.owner.do("POST", "/api/projects/WEB/issue-types", map[string]any{"name": "E", "is_epic": true, "is_default": true}); code != 400 || errCode(data) != "epic_default" {
		t.Fatalf("new default epic: %d %s", code, data)
	}
	et := f.epicType()
	if code, data := f.owner.do("PATCH", "/api/issue-types/"+itoa(et.ID), map[string]any{"is_default": true}); code != 400 || errCode(data) != "epic_default" {
		t.Fatalf("epic as default: %d %s", code, data)
	}
	if code, _ := f.owner.do("PATCH", "/api/issue-types/"+itoa(et.ID), map[string]any{"is_epic": "yes"}); code != 400 {
		t.Fatalf("non-boolean is_epic: %d", code)
	}

	// Moving the flag leaves exactly one epic type.
	f.owner.must("PATCH", "/api/issue-types/"+itoa(bug.ID), map[string]any{"is_epic": true}, 200, nil)
	n := 0
	for _, ty := range f.projectTypes("WEB") {
		if ty.IsEpic {
			n++
			if ty.ID != bug.ID {
				t.Fatalf("epic type = %s", ty.Name)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d epic types", n)
	}
}

func TestEpicTypeChangesBringIssuesInLine(t *testing.T) {
	f := newFixture(t)
	types := f.projectTypes("WEB")
	story := types[2]
	var sp domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &sp)

	// Stories with subtasks (or that are subtasks) cannot become epics.
	parent := f.createIssue(f.member, map[string]any{"title": "parent", "type_id": story.ID})
	sub := f.createIssue(f.member, map[string]any{"title": "sub", "parent_id": parent.ID})
	if code, data := f.owner.do("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": true}); code != 409 || errCode(data) != "epic_type_conflict" {
		t.Fatalf("conflict: %d %s", code, data)
	}
	f.member.must("DELETE", "/api/issues/"+sub.Key, nil, 200, nil)

	// A story in a sprint leaves it when stories become epics.
	inSprint := f.createIssue(f.member, map[string]any{"title": "in sprint", "type_id": story.ID, "sprint_id": sp.ID})
	f.owner.must("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": true}, 200, nil)
	if d := f.issue(inSprint.Key); d.SprintID != nil {
		t.Fatalf("epic kept its sprint %v", *d.SprintID)
	}

	// Children and dates; unflagging the type releases both.
	child := f.createIssue(f.member, map[string]any{"title": "child", "epic_id": parent.ID})
	f.member.must("PATCH", "/api/issues/"+parent.Key, map[string]any{"start_date": "2027-01-01", "target_date": "2027-02-01"}, 200, nil)
	f.owner.must("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": false}, 200, nil)
	if d := f.issue(child.Key); d.EpicID != nil {
		t.Fatal("child kept the epic after the type stopped being one")
	}
	if d := f.issue(parent.Key); d.StartDate != nil || d.TargetDate != nil {
		t.Fatal("former epic kept its dates")
	}

	// Deleting the epic type releases the children as well.
	f.owner.must("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": true}, 200, nil)
	f.member.must("PATCH", "/api/issues/"+child.Key, map[string]any{"epic_id": parent.ID}, 200, nil)
	f.owner.must("DELETE", "/api/issue-types/"+itoa(story.ID), nil, 200, nil)
	if d := f.issue(child.Key); d.EpicID != nil {
		t.Fatal("child kept the epic after its type was deleted")
	}
}

func TestEpicMembershipAndProgress(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	epic := f.createIssue(f.member, map[string]any{"title": "Checkout", "type_id": et.ID})
	other := f.createIssue(f.member, map[string]any{"title": "Search", "type_id": et.ID})

	a := f.createIssue(f.member, map[string]any{"title": "a", "epic_id": epic.ID})
	if a.EpicID == nil || *a.EpicID != epic.ID || a.EpicKey == nil || *a.EpicKey != epic.Key {
		t.Fatalf("created child = %+v", a)
	}
	if d := f.issue(a.Key); !hasActivity(d, "epic", "", epic.Key) {
		t.Fatalf("missing epic activity on create: %+v", d.Activities)
	}
	b := f.createIssue(f.member, map[string]any{"title": "b"})
	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+b.Key, map[string]any{"epic_id": epic.ID, "lane_id": f.doneLane()}, 200, &d)
	if !hasActivity(d, "epic", "", epic.Key) {
		t.Fatalf("missing epic activity: %+v", d.Activities)
	}

	// Progress and the epic's issue list.
	e := f.issue(epic.Key)
	if e.ChildCount != 2 || e.ChildDone != 1 || len(e.Children) != 2 {
		t.Fatalf("epic progress = %d/%d, children %v", e.ChildDone, e.ChildCount, keysOf(e.Children))
	}
	if len(f.issue(a.Key).Children) != 0 {
		t.Fatal("a normal issue lists children")
	}

	// Moving to another epic, leaving it.
	f.member.must("PATCH", "/api/issues/"+a.Key, map[string]any{"epic_id": other.ID}, 200, &d)
	if !hasActivity(d, "epic", epic.Key, other.Key) {
		t.Fatalf("missing move activity: %+v", d.Activities)
	}
	f.member.must("PATCH", "/api/issues/"+a.Key, map[string]any{"epic_id": nil}, 200, &d)
	if d.EpicID != nil {
		t.Fatal("epic not cleared")
	}

	// Only epics of the same project, never a plain issue.
	if code, data := f.member.do("PATCH", "/api/issues/"+a.Key, map[string]any{"epic_id": b.ID}); code != 400 || errCode(data) != "invalid_epic" {
		t.Fatalf("plain issue as epic: %d %s", code, data)
	}
	if code, data := f.member.do("PATCH", "/api/issues/"+a.Key, map[string]any{"epic_id": 999999}); code != 400 || errCode(data) != "invalid_epic" {
		t.Fatalf("unknown epic: %d %s", code, data)
	}
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	var opsTypes struct {
		Types []domain.IssueType `json:"issue_types"`
	}
	f.admin.must("GET", "/api/projects/OPS", nil, 200, &opsTypes)
	var opsEpicType domain.IssueType
	f.admin.must("POST", "/api/projects/OPS/issue-types", map[string]any{"name": "Epic", "is_epic": true}, 201, &opsEpicType)
	var opsEpic domain.IssueSummary
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "ops epic", "type_id": opsEpicType.ID}, 201, &opsEpic)
	if code, data := f.member.do("PATCH", "/api/issues/"+a.Key, map[string]any{"epic_id": opsEpic.ID}); code != 400 || errCode(data) != "invalid_epic" {
		t.Fatalf("foreign epic: %d %s", code, data)
	}
	if code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "x", "epic_id": opsEpic.ID}); code != 400 || errCode(data) != "invalid_epic" {
		t.Fatalf("foreign epic on create: %d %s", code, data)
	}

	// Viewers read only.
	f.viewer.must("PATCH", "/api/issues/"+a.Key, map[string]any{"epic_id": epic.ID}, 403, nil)

	// Deleting the epic keeps its issues, without epic.
	f.member.must("DELETE", "/api/issues/"+epic.Key, nil, 200, nil)
	if d := f.issue(b.Key); d.EpicID != nil {
		t.Fatal("child kept a deleted epic")
	}
}

func TestSubtasksFollowTheirParentsEpic(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": et.ID})
	parent := f.createIssue(f.member, map[string]any{"title": "parent", "epic_id": epic.ID})
	sub := f.createIssue(f.member, map[string]any{"title": "sub", "parent_id": parent.ID})

	if code, data := f.member.do("PATCH", "/api/issues/"+sub.Key, map[string]any{"epic_id": epic.ID}); code != 400 || errCode(data) != "subtask_epic" {
		t.Fatalf("subtask with epic: %d %s", code, data)
	}
	if code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "s2", "parent_id": parent.ID, "epic_id": epic.ID}); code != 400 || errCode(data) != "subtask_epic" {
		t.Fatalf("new subtask with epic: %d %s", code, data)
	}
	// An issue of an epic that becomes a subtask leaves the epic.
	loose := f.createIssue(f.member, map[string]any{"title": "loose", "epic_id": epic.ID})
	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+loose.Key, map[string]any{"parent_id": parent.ID}, 200, &d)
	if d.EpicID != nil || !hasActivity(d, "epic", epic.Key, "") {
		t.Fatalf("subtask kept its own epic: %+v", d.EpicID)
	}

	// A subtask that becomes a top-level issue keeps its parent's epic (recorded) …
	f.member.must("PATCH", "/api/issues/"+sub.Key, map[string]any{"parent_id": nil}, 200, &d)
	if d.ParentID != nil || d.EpicID == nil || *d.EpicID != epic.ID || !hasActivity(d, "epic", "", epic.Key) {
		t.Fatalf("detached subtask: %+v", d.IssueSummary)
	}
	// … unless the request sets the epic itself.
	other := f.createIssue(f.member, map[string]any{"title": "E2", "type_id": et.ID})
	sub2 := f.createIssue(f.member, map[string]any{"title": "sub2", "parent_id": parent.ID})
	f.member.must("PATCH", "/api/issues/"+sub2.Key, map[string]any{"parent_id": nil, "epic_id": other.ID}, 200, &d)
	if d.EpicID == nil || *d.EpicID != other.ID {
		t.Fatalf("explicit epic: %+v", d.EpicID)
	}
	sub3 := f.createIssue(f.member, map[string]any{"title": "sub3", "parent_id": parent.ID})
	f.member.must("PATCH", "/api/issues/"+sub3.Key, map[string]any{"parent_id": nil, "epic_id": nil}, 200, &d)
	if d.EpicID != nil {
		t.Fatalf("explicit no epic: %+v", d.EpicID)
	}
	// A subtask moving to another parent follows that parent (no epic of its own).
	plain := f.createIssue(f.member, map[string]any{"title": "plain parent"})
	sub4 := f.createIssue(f.member, map[string]any{"title": "sub4", "parent_id": parent.ID})
	f.member.must("PATCH", "/api/issues/"+sub4.Key, map[string]any{"parent_id": plain.ID}, 200, &d)
	if d.EpicID != nil || d.ParentID == nil || *d.ParentID != plain.ID {
		t.Fatalf("subtask moved to another parent: %+v", d.IssueSummary)
	}
}

func TestEpicsStayOutOfSprintsAndHierarchies(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	types := f.projectTypes("WEB")
	task := types[0]
	var sp domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &sp)

	// A new epic is refused a sprint and a parent.
	if code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "E0", "type_id": et.ID, "sprint_id": sp.ID}); code != 400 || errCode(data) != "epic_sprint" {
		t.Fatalf("new epic in a sprint: %d %s", code, data)
	}
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": et.ID})
	plain := f.createIssue(f.member, map[string]any{"title": "plain"})
	if code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "E2", "type_id": et.ID, "parent_id": plain.ID}); code != 400 || errCode(data) != "epic_parent" {
		t.Fatalf("epic as subtask: %d %s", code, data)
	}
	other := f.createIssue(f.member, map[string]any{"title": "E3", "type_id": et.ID})
	if code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "E4", "type_id": et.ID, "epic_id": other.ID}); code != 400 || errCode(data) != "epic_nested" {
		t.Fatalf("epic in epic on create: %d %s", code, data)
	}

	for body, want := range map[string]map[string]any{
		"epic_sprint": {"sprint_id": sp.ID},
		"epic_parent": {"parent_id": plain.ID},
		"epic_nested": {"epic_id": other.ID},
	} {
		if code, data := f.member.do("PATCH", "/api/issues/"+epic.Key, want); code != 400 || errCode(data) != body {
			t.Fatalf("%v: %d %s", want, code, data)
		}
	}
	if code, data := f.member.do("POST", "/api/issues/"+epic.Key+"/move", map[string]any{"sprint_id": sp.ID}); code != 400 || errCode(data) != "epic_sprint" {
		t.Fatalf("epic dragged into a sprint: %d %s", code, data)
	}
	// Nulls are fine (nothing to clear), other fields still apply.
	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"sprint_id": nil, "parent_id": nil, "title": "Epic!"}, 200, &d)
	if d.Title != "Epic!" {
		t.Fatalf("title = %q", d.Title)
	}

	// A task in a sprint, with a parent and an epic, that becomes an epic drops all three.
	child := f.createIssue(f.member, map[string]any{"title": "child", "epic_id": other.ID, "sprint_id": sp.ID})
	f.member.must("PATCH", "/api/issues/"+child.Key, map[string]any{"type_id": et.ID}, 200, &d)
	if d.SprintID != nil || d.EpicID != nil {
		t.Fatalf("new epic kept sprint %v / epic %v", d.SprintID, d.EpicID)
	}
	sub := f.createIssue(f.member, map[string]any{"title": "sub", "parent_id": plain.ID})
	f.member.must("PATCH", "/api/issues/"+sub.Key, map[string]any{"type_id": et.ID}, 200, &d)
	if d.ParentID != nil || !hasActivity(d, "parent", plain.Key, "") {
		t.Fatalf("new epic kept its parent: %v", d.ParentID)
	}
	// An issue with subtasks cannot become an epic.
	f.createIssue(f.member, map[string]any{"title": "sub2", "parent_id": plain.ID})
	if code, data := f.member.do("PATCH", "/api/issues/"+plain.Key, map[string]any{"type_id": et.ID}); code != 400 || errCode(data) != "epic_parent" {
		t.Fatalf("issue with subtasks as epic: %d %s", code, data)
	}

	// An epic that becomes a task releases its issues and loses its dates (recorded).
	member := f.createIssue(f.member, map[string]any{"title": "member", "epic_id": other.ID})
	f.member.must("PATCH", "/api/issues/"+other.Key, map[string]any{"target_date": "2027-03-01"}, 200, nil)
	f.member.must("PATCH", "/api/issues/"+other.Key, map[string]any{"type_id": task.ID}, 200, nil)
	if d := f.issue(member.Key); d.EpicID != nil || !hasActivity(d, "epic", other.Key, "") {
		t.Fatalf("issue kept a former epic: %v", d.EpicID)
	}
	if d := f.issue(other.Key); d.TargetDate != nil || !hasActivity(d, "target_date", "2027-03-01", "") {
		t.Fatalf("dates of a former epic: %v / %+v", d.TargetDate, d.Activities)
	}
}

func TestEpicDates(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": et.ID, "start_date": "2027-01-10", "target_date": "2027-03-31"})
	if epic.StartDate == nil || *epic.StartDate != "2027-01-10" || epic.TargetDate == nil || *epic.TargetDate != "2027-03-31" {
		t.Fatalf("dates = %v %v", epic.StartDate, epic.TargetDate)
	}
	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"target_date": "2027-04-30"}, 200, &d)
	if !hasActivity(d, "target_date", "2027-03-31", "2027-04-30") {
		t.Fatalf("missing date activity: %+v", d.Activities)
	}
	f.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"start_date": nil}, 200, &d)
	if d.StartDate != nil || *d.TargetDate != "2027-04-30" {
		t.Fatalf("after clearing start: %v %v", d.StartDate, d.TargetDate)
	}

	for _, body := range []map[string]any{
		{"target_date": "31.03.2027"},
		{"target_date": "2027-02-30"},
		{"start_date": 20270101},
		{"start_date": "2027-05-01"}, // after the target
	} {
		if code, _ := f.member.do("PATCH", "/api/issues/"+epic.Key, body); code != 400 {
			t.Fatalf("%v accepted: %d", body, code)
		}
	}
	if code, data := f.member.do("PATCH", "/api/issues/"+epic.Key, map[string]any{"start_date": "2027-06-01", "target_date": "2027-05-01"}); code != 400 || errCode(data) != "date_order" {
		t.Fatalf("reversed dates: %d %s", code, data)
	}
	if code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "x", "type_id": et.ID, "start_date": "2027-06-01", "target_date": "2027-05-01"}); code != 400 || errCode(data) != "date_order" {
		t.Fatalf("reversed dates on create: %d %s", code, data)
	}

	// Plain issues have no dates.
	plain := f.createIssue(f.member, map[string]any{"title": "plain"})
	if code, data := f.member.do("PATCH", "/api/issues/"+plain.Key, map[string]any{"target_date": "2027-01-01"}); code != 400 || errCode(data) != "epic_dates" {
		t.Fatalf("dates on a task: %d %s", code, data)
	}
	if code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "x", "start_date": "2027-01-01"}); code != 400 || errCode(data) != "epic_dates" {
		t.Fatalf("dates on a new task: %d %s", code, data)
	}
	f.member.must("PATCH", "/api/issues/"+plain.Key, map[string]any{"target_date": nil}, 200, nil)
}

func TestEpicStartAfterRelease(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": et.ID, "start_date": "2027-01-10", "target_date": "2027-03-31"})
	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"start_after_release": true}, 200, &d)
	if !d.StartAfterRelease || d.StartDate != nil || *d.TargetDate != "2027-03-31" {
		t.Fatalf("after switching on: %v %v %v", d.StartAfterRelease, d.StartDate, d.TargetDate)
	}
	if !hasActivity(d, "start_after_release", "", "on") || !hasActivity(d, "start_date", "2027-01-10", "") {
		t.Fatalf("missing activity: %+v", d.Activities)
	}
	// a start date of its own turns it off
	f.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"start_date": "2027-02-01"}, 200, &d)
	if d.StartAfterRelease || d.StartDate == nil || *d.StartDate != "2027-02-01" || !hasActivity(d, "start_after_release", "on", "") {
		t.Fatalf("after a start date: %v %v", d.StartAfterRelease, d.StartDate)
	}
	// switched on together with a start date: the flag wins (the start is computed)
	f.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"start_date": "2027-02-02", "start_after_release": true}, 200, &d)
	if !d.StartAfterRelease || d.StartDate != nil {
		t.Fatalf("both: %v %v", d.StartAfterRelease, d.StartDate)
	}
	if code, data := f.member.do("PATCH", "/api/issues/"+epic.Key, map[string]any{"start_after_release": "yes"}); code != 400 {
		t.Fatalf("string accepted: %d %s", code, data)
	}
	// the clone keeps it
	var c domain.IssueSummary
	f.member.must("POST", "/api/issues/"+epic.Key+"/clone", map[string]any{}, 201, &c)
	if !c.StartAfterRelease {
		t.Fatalf("clone lost the flag")
	}

	// plain issues never have it; an epic that stops being one loses it
	plain := f.createIssue(f.member, map[string]any{"title": "plain"})
	if code, data := f.member.do("PATCH", "/api/issues/"+plain.Key, map[string]any{"start_after_release": true}); code != 400 || errCode(data) != "epic_dates" {
		t.Fatalf("flag on a task: %d %s", code, data)
	}
	f.member.must("PATCH", "/api/issues/"+plain.Key, map[string]any{"start_after_release": false}, 200, nil)
	task := f.projectTypes("WEB")[0]
	f.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"type_id": task.ID}, 200, &d)
	if d.StartAfterRelease || !hasActivity(d, "start_after_release", "on", "") {
		t.Fatalf("type change kept the flag: %v", d.StartAfterRelease)
	}
	// so does every epic when the type stops being the epic type
	if !f.issue(c.Key).StartAfterRelease {
		t.Fatal("clone lost the flag")
	}
	f.owner.must("PATCH", "/api/issue-types/"+itoa(et.ID), map[string]any{"is_epic": false}, 200, nil)
	if f.issue(c.Key).StartAfterRelease {
		t.Fatal("epic type off kept the flag")
	}
}

func TestReleaseStart(t *testing.T) {
	day := func(s string) *string { return &s }
	id := func(n int64) *int64 { return &n }
	vs := []*domain.Version{
		{ID: 1, ReleaseDate: day("2027-01-15")},
		{ID: 2, ReleaseDate: day("2027-03-31")},
		{ID: 3, ReleaseDate: day("2026-12-31")},
		{ID: 4},
		{ID: 5, ReleaseDate: day("2027-03-31")},
	}
	for _, c := range []struct {
		version *int64
		want    string
	}{{id(2), "2027-01-16"}, {id(5), "2027-01-16"}, {id(1), "2027-01-01"}, {id(3), ""}, {id(4), ""}, {nil, ""}, {id(9), ""}} {
		if got := domain.ReleaseStart(c.version, vs); got != c.want {
			t.Fatalf("version %v: %q, want %q", c.version, got, c.want)
		}
	}
}

func TestCloneKeepsEpicAndDates(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": et.ID, "target_date": "2027-03-31"})
	child := f.createIssue(f.member, map[string]any{"title": "c", "epic_id": epic.ID})
	var c domain.IssueSummary
	f.member.must("POST", "/api/issues/"+child.Key+"/clone", map[string]any{}, 201, &c)
	if c.EpicID == nil || *c.EpicID != epic.ID {
		t.Fatalf("clone lost the epic: %v", c.EpicID)
	}
	f.member.must("POST", "/api/issues/"+epic.Key+"/clone", map[string]any{}, 201, &c)
	if c.TargetDate == nil || *c.TargetDate != "2027-03-31" || c.ChildCount != 0 {
		t.Fatalf("epic clone = %+v", c)
	}
}

func TestAdoptEpicLinks(t *testing.T) {
	f := newFixture(t)
	types := f.projectTypes("WEB")
	story := types[2]
	// As imported from Jira: epics (stories here) linked to their issues with "relates".
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": story.ID})
	a := f.createIssue(f.member, map[string]any{"title": "a"})
	b := f.createIssue(f.member, map[string]any{"title": "b"})
	sub := f.createIssue(f.member, map[string]any{"title": "sub", "parent_id": b.ID})
	unrelated := f.createIssue(f.member, map[string]any{"title": "u"})
	for _, k := range []string{a.Key, sub.Key} {
		f.member.must("POST", "/api/issues/"+epic.Key+"/links", map[string]any{"target_key": k, "type": "relates"}, 201, nil)
	}
	f.member.must("POST", "/api/issues/"+b.Key+"/links", map[string]any{"target_key": epic.Key, "type": "relates"}, 201, nil)
	f.member.must("POST", "/api/issues/"+unrelated.Key+"/links", map[string]any{"target_key": a.Key, "type": "blocks"}, 201, nil)

	f.owner.must("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": true, "adopt_links": true}, 200, nil)
	for key, want := range map[string]bool{a.Key: true, b.Key: true, sub.Key: false, unrelated.Key: false} {
		d := f.issue(key)
		if got := d.EpicID != nil && *d.EpicID == epic.ID; got != want {
			t.Fatalf("%s in epic = %v, want %v", key, got, want)
		}
	}
	if e := f.issue(epic.Key); e.ChildCount != 2 {
		t.Fatalf("child count = %d", e.ChildCount)
	}
	var links []domain.IssueLink
	f.member.must("GET", "/api/projects/WEB/links", nil, 200, &links)
	if len(links) != 4 {
		t.Fatalf("links were removed: %d", len(links))
	}
}

func TestEpicsHaveNoSubtasksAndNoSelfReference(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	types := f.projectTypes("WEB")
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": et.ID})
	plain := f.createIssue(f.member, map[string]any{"title": "plain"})

	// An epic is never a parent.
	if code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "s", "parent_id": epic.ID}); code != 400 || errCode(data) != "epic_parent" {
		t.Fatalf("subtask of an epic on create: %d %s", code, data)
	}
	if code, data := f.member.do("PATCH", "/api/issues/"+plain.Key, map[string]any{"parent_id": epic.ID}); code != 400 || errCode(data) != "epic_parent" {
		t.Fatalf("subtask of an epic on update: %d %s", code, data)
	}

	// Becoming a subtask while keeping the (unchanged) epic in the same request is refused.
	member := f.createIssue(f.member, map[string]any{"title": "m", "epic_id": epic.ID})
	if code, data := f.member.do("PATCH", "/api/issues/"+member.Key, map[string]any{"parent_id": plain.ID, "epic_id": epic.ID}); code != 400 || errCode(data) != "subtask_epic" {
		t.Fatalf("subtask keeping its epic: %d %s", code, data)
	}

	// An epic that becomes a task cannot put itself into "its" epic.
	if code, data := f.member.do("PATCH", "/api/issues/"+epic.Key, map[string]any{"type_id": types[0].ID, "epic_id": epic.ID}); code != 400 || errCode(data) != "invalid_epic" {
		t.Fatalf("own epic: %d %s", code, data)
	}
}

func TestDefaultTypeIsNeverTheEpicType(t *testing.T) {
	f := newFixture(t)
	types := f.projectTypes("WEB")
	task := types[0]
	// The epic type comes first in the list; deleting the default must not make it the default.
	et := f.epicType()
	f.owner.must("PATCH", "/api/issue-types/"+itoa(et.ID), map[string]any{"position": -1}, 200, nil)
	f.owner.must("DELETE", "/api/issue-types/"+itoa(task.ID), nil, 200, nil)
	for _, ty := range f.projectTypes("WEB") {
		if ty.IsDefault && ty.IsEpic {
			t.Fatalf("epic type became the default: %+v", ty)
		}
	}
	// With only the epic type left, new issues get no type rather than becoming epics.
	for _, ty := range f.projectTypes("WEB") {
		if !ty.IsEpic {
			f.owner.must("DELETE", "/api/issue-types/"+itoa(ty.ID), nil, 200, nil)
		}
	}
	if is := f.createIssue(f.member, map[string]any{"title": "x"}); is.TypeID != nil {
		t.Fatalf("new issue got type %d", *is.TypeID)
	}
}

func TestClosedSprintsStayWhenATypeBecomesTheEpicType(t *testing.T) {
	f := newFixture(t)
	story := f.projectTypes("WEB")[2]
	var old, open domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "Old"}, 201, &old)
	done := f.createIssue(f.member, map[string]any{"title": "done", "type_id": story.ID, "sprint_id": old.ID, "lane_id": f.doneLane()})
	f.member.must("POST", "/api/sprints/"+itoa(old.ID)+"/start", map[string]any{}, 200, nil)
	f.member.must("POST", "/api/sprints/"+itoa(old.ID)+"/complete", map[string]any{}, 200, nil)
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "Open"}, 201, &open)
	running := f.createIssue(f.member, map[string]any{"title": "running", "type_id": story.ID, "sprint_id": open.ID})

	f.owner.must("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": true}, 200, nil)
	if d := f.issue(done.Key); d.SprintID == nil || *d.SprintID != old.ID {
		t.Fatalf("closed sprint history lost: %v", d.SprintID)
	}
	d := f.issue(running.Key)
	if d.SprintID != nil || !hasActivity(d, "sprint", "Open", "") {
		t.Fatalf("epic stayed in an open sprint: %v", d.SprintID)
	}

	// The issue list (board, backlog, roadmap) leaves out closed sprints, but never epics: the
	// roadmap would lose the epic that kept its closed sprint as history.
	other := f.createIssue(f.member, map[string]any{"title": "task"})
	if _, err := f.app.db.Exec(`UPDATE issues SET sprint_id = ? WHERE id = ?`, old.ID, other.ID); err != nil { // a task of the closed sprint
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, is := range f.listIssues("") {
		listed[is.Key] = true
	}
	if !listed[done.Key] || !listed[running.Key] || listed[other.Key] {
		t.Fatalf("list: %v", listed)
	}
}

func TestBulkEpicChangesAreRecorded(t *testing.T) {
	f := newFixture(t)
	story := f.projectTypes("WEB")[2]
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": story.ID})
	a := f.createIssue(f.member, map[string]any{"title": "a"})
	f.member.must("POST", "/api/issues/"+epic.Key+"/links", map[string]any{"target_key": a.Key, "type": "relates"}, 201, nil)

	// Adopted from a link …
	f.owner.must("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": true, "adopt_links": true}, 200, nil)
	if d := f.issue(a.Key); d.EpicID == nil || !hasActivity(d, "epic", "", epic.Key) {
		t.Fatalf("adoption not recorded: %+v", d.Activities)
	}
	// … released when the type stops being the epic type, which also removes the epic's dates …
	f.member.must("PATCH", "/api/issues/"+epic.Key, map[string]any{"start_date": "2027-01-01", "target_date": "2027-02-01"}, 200, nil)
	f.owner.must("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": false}, 200, nil)
	if d := f.issue(a.Key); d.EpicID != nil || !hasActivity(d, "epic", epic.Key, "") {
		t.Fatalf("release not recorded: %+v", d.Activities)
	}
	if d := f.issue(epic.Key); d.StartDate != nil || !hasActivity(d, "start_date", "2027-01-01", "") || !hasActivity(d, "target_date", "2027-02-01", "") {
		t.Fatalf("dates removal not recorded: %+v", d.Activities)
	}
	// … and when the epic itself is deleted.
	f.owner.must("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": true}, 200, nil)
	b := f.createIssue(f.member, map[string]any{"title": "b", "epic_id": epic.ID})
	f.member.must("DELETE", "/api/issues/"+epic.Key, nil, 200, nil)
	if d := f.issue(b.Key); d.EpicID != nil || !hasActivity(d, "epic", epic.Key, "") {
		t.Fatalf("delete not recorded: %+v", d.Activities)
	}
}

func TestAdoptEpicLinksStaysInTheProject(t *testing.T) {
	f := newFixture(t)
	story := f.projectTypes("WEB")[2]
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": story.ID})
	// A link to another project's issue (possible through the store only; the API refuses
	// cross-project links) must not pull that issue into the epic.
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	var ops domain.IssueSummary
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "foreign"}, 201, &ops)
	if _, err := f.app.db.Exec(`INSERT INTO issue_links (source_id, target_id, type, created_by, created_at) VALUES (?, ?, 'relates', ?, '2026-01-01T00:00:00Z')`, epic.ID, ops.ID, f.uid["admin"]); err != nil {
		t.Fatal(err)
	}
	f.owner.must("PATCH", "/api/issue-types/"+itoa(story.ID), map[string]any{"is_epic": true, "adopt_links": true}, 200, nil)
	var d domain.IssueDetail
	f.admin.must("GET", "/api/issues/"+ops.Key, nil, 200, &d)
	if d.EpicID != nil {
		t.Fatal("an issue of another project joined the epic")
	}
}

func TestSearchByEpic(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	epic := f.createIssue(f.member, map[string]any{"title": "Checkout relaunch", "type_id": et.ID})
	other := f.createIssue(f.member, map[string]any{"title": "Checkout search", "type_id": et.ID})
	a := f.createIssue(f.member, map[string]any{"title": "Checkout button", "epic_id": epic.ID})
	sub := f.createIssue(f.member, map[string]any{"title": "Checkout button colour", "parent_id": a.ID})
	f.createIssue(f.member, map[string]any{"title": "Checkout footer", "epic_id": other.ID})
	free := f.createIssue(f.member, map[string]any{"title": "Checkout copy"})

	search := func(query string) []string {
		t.Helper()
		var hits []domain.IssueSummary
		f.member.must("GET", "/api/search?q=checkout"+query, nil, 200, &hits)
		return keysOf(hits)
	}
	same := func(got []string, want ...string) bool {
		if len(got) != len(want) {
			return false
		}
		set := map[string]bool{}
		for _, k := range got {
			set[k] = true
		}
		for _, k := range want {
			if !set[k] {
				return false
			}
		}
		return true
	}
	if got := search(""); len(got) != 6 {
		t.Fatalf("unfiltered: %v", got)
	}
	// One epic: its issues and their subtasks, not the epic itself.
	if got := search("&epic=" + epic.Key); !same(got, a.Key, sub.Key) {
		t.Fatalf("epic %s: %v", epic.Key, got)
	}
	if got := search("&epic=" + strings.ToLower(epic.Key) + "&project=WEB"); !same(got, a.Key, sub.Key) {
		t.Fatalf("lower-case key: %v", got)
	}
	// Without epic: no epics, no members, no subtasks of members.
	if got := search("&epic=none"); !same(got, free.Key) {
		t.Fatalf("epic=none: %v", got)
	}
	if got := search("&limit=2"); len(got) != 2 {
		t.Fatalf("limit: %v", got)
	}
	for _, q := range []string{"&limit=0", "&limit=101", "&limit=x"} {
		if code, _ := f.member.do("GET", "/api/search?q=checkout"+q, nil); code != 400 {
			t.Fatalf("%s: %d", q, code)
		}
	}
	if code, data := f.member.do("GET", "/api/search?q=checkout&epic="+a.Key, nil); code != 400 || errCode(data) != "invalid_epic" {
		t.Fatalf("plain issue as epic: %d %s", code, data)
	}
	if code, _ := f.member.do("GET", "/api/search?q=checkout&epic=WEB-99999", nil); code != 404 {
		t.Fatalf("unknown epic: %d", code)
	}
	// An epic of a project the caller can't see is not found.
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	var opsType domain.IssueType
	f.admin.must("POST", "/api/projects/OPS/issue-types", map[string]any{"name": "Epic", "is_epic": true}, 201, &opsType)
	var opsEpic domain.IssueSummary
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "Checkout ops", "type_id": opsType.ID}, 201, &opsEpic)
	if code, _ := f.member.do("GET", "/api/search?q=checkout&epic="+opsEpic.Key, nil); code != 404 {
		t.Fatalf("foreign epic: %d", code)
	}
}

func TestSearchHitsCarryWhatTheListShows(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	bug := f.projectTypes("WEB")[1]
	epic := f.createIssue(f.member, map[string]any{"title": "Payments", "type_id": et.ID})
	a := f.createIssue(f.member, map[string]any{"title": "Refund button", "type_id": bug.ID, "epic_id": epic.ID,
		"assignee_id": f.uid["mia"], "lane_id": f.lanes[1].ID})
	f.createIssue(f.member, map[string]any{"title": "Refund mail", "parent_id": a.ID, "lane_id": f.doneLane()})
	f.createIssue(f.member, map[string]any{"title": "Copy", "description": "Some text first.\n\nThe   refund\nwording must change, see the ticket from support."})

	var hits []domain.SearchHit
	f.member.must("GET", "/api/search?q=refund", nil, 200, &hits)
	by := map[string]domain.SearchHit{}
	for _, h := range hits {
		by[h.Title] = h
	}
	if len(hits) != 3 {
		t.Fatalf("hits = %v", keysOf(f.issuesOf(hits)))
	}
	b := by["Refund button"]
	if b.ProjectName == "" || b.Status != f.lanes[1].Name || b.StatusTone != "active" || b.TypeName == nil || *b.TypeName != bug.Name ||
		b.TypeIcon == nil || b.IsEpic || b.AssigneeName == nil || *b.AssigneeName == "" || b.EpicTitle == nil || *b.EpicTitle != "Payments" || b.Snippet != "" {
		t.Fatalf("issue hit = %+v", b)
	}
	if s := by["Refund mail"]; s.StatusTone != "done" || s.EpicTitle == nil || *s.EpicTitle != "Payments" || s.AssigneeName != nil {
		t.Fatalf("subtask hit = %+v", s)
	}
	if c := by["Copy"]; c.Snippet != "Some text first. The refund wording must change, see the ticket from support." || c.StatusTone != "todo" {
		t.Fatalf("description hit = %+v", c)
	}
	var ep []domain.SearchHit
	f.member.must("GET", "/api/search?q=payments", nil, 200, &ep)
	if len(ep) != 1 || !ep[0].IsEpic || ep[0].EpicTitle != nil {
		t.Fatalf("epic hit = %+v", ep)
	}

	// Case is ignored for umlauts too ("über" finds "Über"), in titles and descriptions; a description hit
	// carries the snippet as plain text (Markdown markers removed).
	title := f.createIssue(f.member, map[string]any{"title": "Über den Checkout"})
	desc := f.createIssue(f.member, map[string]any{"title": "Zahlungen", "description": "## Notes\n\n- **ÜBER** alles reden"})
	var uml []domain.SearchHit
	f.member.must("GET", "/api/search?q=%C3%BCber", nil, 200, &uml) // "über"
	byKey := map[string]domain.SearchHit{}
	for _, h := range uml {
		byKey[h.Key] = h
	}
	if len(uml) != 2 || byKey[title.Key].Snippet != "" || byKey[desc.Key].Snippet != "Notes ÜBER alles reden" {
		t.Fatalf("umlaut hits = %+v", uml)
	}
	// Matches start a word: "über" doesn't find "gegenüber", "the" doesn't find "whether".
	f.createIssue(f.member, map[string]any{"title": "Gegenüber", "description": "whether or not"})
	var none []domain.SearchHit
	f.member.must("GET", "/api/search?q=the", nil, 200, &none)
	for _, h := range none {
		if h.Title == "Gegenüber" {
			t.Fatalf("match inside a word: %+v", h)
		}
	}
	f.member.must("GET", "/api/search?q=%C3%BCber", nil, 200, &uml)
	if len(uml) != 2 {
		t.Fatalf("über inside gegenüber matched: %+v", uml)
	}
	// One character is too short, also when it takes two bytes.
	var short []domain.SearchHit
	f.member.must("GET", "/api/search?q=%C3%A4", nil, 200, &short)
	if len(short) != 0 {
		t.Fatalf("one-rune query = %+v", short)
	}
}

func (f *fixture) issuesOf(hits []domain.SearchHit) []domain.IssueSummary {
	out := make([]domain.IssueSummary, len(hits))
	for i, h := range hits {
		out[i] = h.IssueSummary
	}
	return out
}
