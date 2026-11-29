package app

import (
	"testing"

	"kanban/internal/domain"
)

func TestCloneIssue(t *testing.T) {
	f := newFixture(t)
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"use_sprints": true}, 200, nil)
	var sp domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &sp)
	var v domain.Version
	f.member.must("POST", "/api/projects/WEB/versions", map[string]any{"name": "1.0"}, 201, &v)

	src := f.createIssue(f.member, map[string]any{
		"title": "Checkout", "description": "Pay **now**", "priority": "high", "estimate": 5,
		"version_id": v.ID, "sprint_id": sp.ID, "assignee_id": f.uid["admin"], "lane_id": f.lanes[1].ID,
	})
	sub1 := f.createIssue(f.member, map[string]any{"title": "Sandbox", "parent_id": src.ID, "estimate": 1})
	sub2 := f.createIssue(f.member, map[string]any{"title": "Webhook", "parent_id": src.ID})
	f.member.must("POST", "/api/issues/"+src.Key+"/comments", map[string]any{"body": "hello"}, 201, nil)

	// Without subtasks.
	var c domain.IssueSummary
	f.member.must("POST", "/api/issues/"+src.Key+"/clone", nil, 201, &c)
	d := f.issue(c.Key)
	if d.Title != "Checkout" || d.Description != "Pay **now**" || d.Priority != "high" || d.Estimate == nil || *d.Estimate != 5 ||
		d.VersionID == nil || *d.VersionID != v.ID || d.SprintID == nil || *d.SprintID != sp.ID {
		t.Fatalf("copied fields wrong: %+v", d.IssueSummary)
	}
	if d.LaneID != f.lanes[0].ID || d.AssigneeID != nil || d.ReporterID == nil || *d.ReporterID != f.uid["mia"] || d.ParentID != nil {
		t.Fatalf("reset fields wrong: %+v", d.IssueSummary)
	}
	if len(d.Comments) != 0 || len(d.Subtasks) != 0 {
		t.Fatalf("comments/subtasks copied: %d %d", len(d.Comments), len(d.Subtasks))
	}
	if len(d.Activities) != 1 || d.Activities[0].Action != "cloned" || d.Activities[0].OldValue != src.Key {
		t.Fatalf("activities = %+v", d.Activities)
	}
	if len(d.WatcherIDs) != 1 || d.WatcherIDs[0] != f.uid["mia"] {
		t.Fatalf("watchers = %v", d.WatcherIDs)
	}
	linked := false
	for _, l := range f.links() {
		if l.Type == "relates" && l.SourceID == c.ID && l.TargetID == src.ID {
			linked = true
		}
	}
	if !linked {
		t.Fatal("clone is not linked to the original")
	}

	// With subtasks: copies come along under the new issue, in order, unassigned, first lane.
	var c2 domain.IssueSummary
	f.member.must("POST", "/api/issues/"+src.Key+"/clone", map[string]any{"subtasks": true}, 201, &c2)
	d2 := f.issue(c2.Key)
	if len(d2.Subtasks) != 2 || d2.Subtasks[0].Title != "Sandbox" || d2.Subtasks[1].Title != "Webhook" {
		t.Fatalf("subtasks = %+v", d2.Subtasks)
	}
	for _, s := range d2.Subtasks {
		if s.ID == sub1.ID || s.ID == sub2.ID || s.SprintID == nil || *s.SprintID != sp.ID || s.LaneID != f.lanes[0].ID {
			t.Fatalf("subtask copy wrong: %+v", s)
		}
	}
	if len(f.issue(src.Key).Subtasks) != 2 {
		t.Fatal("original lost its subtasks")
	}

	// Cloning a subtask makes a sibling; subtasks:true is ignored there.
	var c3 domain.IssueSummary
	f.member.must("POST", "/api/issues/"+sub1.Key+"/clone", map[string]any{"subtasks": true}, 201, &c3)
	if c3.ParentID == nil || *c3.ParentID != src.ID {
		t.Fatalf("subtask clone parent = %v", c3.ParentID)
	}
	if got := len(f.issue(src.Key).Subtasks); got != 3 {
		t.Fatalf("parent subtasks = %d, want 3", got)
	}

	// Permissions.
	f.viewer.must("POST", "/api/issues/"+src.Key+"/clone", nil, 403, nil)
	f.outsider.must("POST", "/api/issues/"+src.Key+"/clone", nil, 404, nil)
}

func TestCloneIssueFromClosedSprintGoesToBacklog(t *testing.T) {
	f := newFixture(t)
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"use_sprints": true}, 200, nil)
	var sp domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &sp)
	done := f.lanes[len(f.lanes)-1].ID
	is := f.createIssue(f.member, map[string]any{"title": "Shipped", "sprint_id": sp.ID, "lane_id": done})
	f.member.must("POST", "/api/sprints/"+itoa(sp.ID)+"/start", map[string]any{}, 200, nil)
	f.member.must("POST", "/api/sprints/"+itoa(sp.ID)+"/complete", map[string]any{}, 200, nil)

	var c domain.IssueSummary
	f.member.must("POST", "/api/issues/"+is.Key+"/clone", nil, 201, &c)
	if c.SprintID != nil {
		t.Fatalf("clone landed in closed sprint %d", *c.SprintID)
	}
}

// A subtask's copy shares its parent's sprint (subtasks follow their parent), also when that
// sprint is closed — like a subtask created under that parent.
func TestCloneSubtaskFollowsParentSprint(t *testing.T) {
	f := newFixture(t)
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"use_sprints": true}, 200, nil)
	var sp domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &sp)
	parent := f.createIssue(f.member, map[string]any{"title": "Parent", "sprint_id": sp.ID, "lane_id": f.lanes[len(f.lanes)-1].ID})
	sub := f.createIssue(f.member, map[string]any{"title": "Sub", "parent_id": parent.ID})
	f.member.must("POST", "/api/sprints/"+itoa(sp.ID)+"/start", map[string]any{}, 200, nil)
	f.member.must("POST", "/api/sprints/"+itoa(sp.ID)+"/complete", map[string]any{}, 200, nil)

	var c domain.IssueSummary
	f.member.must("POST", "/api/issues/"+sub.Key+"/clone", nil, 201, &c)
	ps := f.issue(parent.Key).SprintID
	if c.ParentID == nil || *c.ParentID != parent.ID || !eqID(c.SprintID, ps) {
		t.Fatalf("subtask clone: parent %v sprint %v, parent's sprint %v", c.ParentID, c.SprintID, ps)
	}
}

func eqID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func TestMCPCloneIssue(t *testing.T) {
	f := newFixture(t)
	m := f.mcpFor(f.member)
	src := f.createIssue(f.member, map[string]any{"title": "Agent issue", "priority": "high", "assignee_id": f.uid["mia"], "lane_id": f.lanes[1].ID})
	f.createIssue(f.member, map[string]any{"title": "Child", "parent_id": src.ID})

	var cr struct {
		Created struct {
			Key, Status, Priority string
			Assignee, Parent      *string
		}
	}
	m.ok("clone_issue", map[string]any{"issue_key": "web-1", "subtasks": true}, &cr)
	if cr.Created.Key != "WEB-3" || cr.Created.Status != "To Do" || cr.Created.Assignee != nil || cr.Created.Priority != "high" || cr.Created.Parent != nil {
		t.Fatalf("clone = %+v", cr.Created)
	}
	if subs := f.issue("WEB-3").Subtasks; len(subs) != 1 || subs[0].Title != "Child" || subs[0].Key != "WEB-4" {
		t.Fatalf("cloned subtasks = %+v", subs)
	}
	m.fails("clone_issue", map[string]any{"issue_key": "WEB-999"}, "not found")
	f.mcpFor(f.viewer).fails("clone_issue", map[string]any{"issue_key": "WEB-1"}, "forbidden")
}
