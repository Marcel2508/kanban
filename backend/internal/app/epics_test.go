package app

import (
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
}

func TestEpicsStayOutOfSprintsAndHierarchies(t *testing.T) {
	f := newFixture(t)
	et := f.epicType()
	types := f.projectTypes("WEB")
	task := types[0]
	var sp domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &sp)

	// A sprint default (backlog quick add) is dropped for epics; a parent is refused.
	epic := f.createIssue(f.member, map[string]any{"title": "E", "type_id": et.ID, "sprint_id": sp.ID})
	if epic.SprintID != nil {
		t.Fatal("new epic got a sprint")
	}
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

	// An epic that becomes a task releases its issues.
	member := f.createIssue(f.member, map[string]any{"title": "member", "epic_id": other.ID})
	f.member.must("PATCH", "/api/issues/"+other.Key, map[string]any{"type_id": task.ID}, 200, nil)
	if d := f.issue(member.Key); d.EpicID != nil || !hasActivity(d, "epic", other.Key, "") {
		t.Fatalf("issue kept a former epic: %v", d.EpicID)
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
