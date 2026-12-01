package app

import (
	"kanban/internal/domain"
	"reflect"
	"strings"
	"testing"
)

func TestIssueCreate(t *testing.T) {
	f := newFixture(t)

	a := f.createIssue(f.member, map[string]any{"title": "  First  "})
	if a.Key != "WEB-1" || a.Number != 1 || a.Title != "First" || a.LaneID != f.lanes[0].ID || a.Priority != "medium" {
		t.Fatalf("defaults: %+v", a)
	}
	if a.ReporterID == nil || *a.ReporterID != f.uid["mia"] {
		t.Fatalf("reporter = %v", a.ReporterID)
	}
	b := f.createIssue(f.member, map[string]any{"title": "Second", "priority": "high", "lane_id": f.lanes[1].ID, "assignee_id": f.uid["ollie"]})
	if b.Number != 2 || b.Rank <= a.Rank || b.LaneID != f.lanes[1].ID {
		t.Fatalf("second: %+v (first rank %v)", b, a.Rank)
	}
	top := f.createIssue(f.member, map[string]any{"title": "Top", "position": "top"})
	if top.Rank >= a.Rank {
		t.Fatalf("position=top rank %v not below %v", top.Rank, a.Rank)
	}

	// Creator and assignee watch the new issue; creation is logged.
	d := f.issue(b.Key)
	if !containsID(d.WatcherIDs, f.uid["mia"]) || !containsID(d.WatcherIDs, f.uid["ollie"]) {
		t.Fatalf("watchers = %v", d.WatcherIDs)
	}
	if len(d.Activities) != 1 || d.Activities[0].Action != "created" {
		t.Fatalf("activities = %+v", d.Activities)
	}

	// Validation.
	var otherLane projectData
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	f.admin.must("GET", "/api/projects/OPS", nil, 200, &otherLane)
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"empty title", map[string]any{"title": " "}},
		{"bad priority", map[string]any{"title": "x", "priority": "urgent"}},
		{"foreign lane", map[string]any{"title": "x", "lane_id": otherLane.Lanes[0].ID}},
		{"non-member assignee", map[string]any{"title": "x", "assignee_id": f.uid["otto"]}},
		{"unknown assignee", map[string]any{"title": "x", "assignee_id": 9999}},
		{"unknown sprint", map[string]any{"title": "x", "sprint_id": 9999}},
		{"unknown parent", map[string]any{"title": "x", "parent_id": 9999}},
	} {
		if code, data := f.member.do("POST", "/api/projects/WEB/issues", tc.body); code != 400 {
			t.Errorf("%s: %d %s", tc.name, code, data)
		}
	}
	// Numbers are not consumed by failed creates.
	c := f.createIssue(f.member, map[string]any{"title": "Fourth"})
	if c.Key != "WEB-4" {
		t.Fatalf("next key = %s", c.Key)
	}
}

func containsID(ids []int64, id int64) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func TestIssueKeyLookup(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "x"})
	f.member.must("GET", "/api/issues/web-1", nil, 200, nil)
	for _, k := range []string{"WEB-2", "WEB", "WEB-x", "OPS-1", "W-1", "WEB--1"} {
		if code, _ := f.member.do("GET", "/api/issues/"+k, nil); code != 404 {
			t.Errorf("GET %s: %d", k, code)
		}
	}
}

func TestIssueUpdateAndActivity(t *testing.T) {
	f := newFixture(t)
	is := f.createIssue(f.member, map[string]any{"title": "Old"})

	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{
		"title": "New", "description": "**md**", "priority": "highest",
		"lane_id": f.lanes[1].ID, "assignee_id": f.uid["ollie"],
	}, 200, &d)
	if d.Title != "New" || d.Description != "**md**" || d.Priority != "highest" || d.LaneID != f.lanes[1].ID || d.AssigneeID == nil {
		t.Fatalf("updated = %+v", d.IssueSummary)
	}
	byField := map[string]domain.Activity{}
	for _, a := range d.Activities {
		if a.Action == "updated" {
			byField[a.Field] = a
		}
	}
	want := map[string][2]string{
		"title":    {"Old", "New"},
		"priority": {"medium", "highest"},
		"lane":     {f.lanes[0].Name, f.lanes[1].Name},
		"assignee": {"", "Ollie"},
	}
	for field, ov := range want {
		a, ok := byField[field]
		if !ok || a.OldValue != ov[0] || a.NewValue != ov[1] {
			t.Errorf("activity %s = %+v, want %v", field, a, ov)
		}
	}
	if _, ok := byField["description"]; !ok {
		t.Error("no description activity")
	}
	if !containsID(d.WatcherIDs, f.uid["ollie"]) {
		t.Error("new assignee not watching")
	}

	// No-op update logs nothing new.
	n := len(d.Activities)
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"title": "New", "priority": "highest"}, 200, &d)
	if len(d.Activities) != n {
		t.Fatalf("no-op update added activities: %d → %d", n, len(d.Activities))
	}

	// Unassign.
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"assignee_id": nil}, 200, &d)
	if d.AssigneeID != nil {
		t.Fatal("not unassigned")
	}

	for _, body := range []map[string]any{
		{"title": ""}, {"priority": "x"}, {"lane_id": 99999}, {"assignee_id": f.uid["otto"]}, {"sprint_id": 99999}, {"assignee_id": "abc"},
	} {
		if code, data := f.member.do("PATCH", "/api/issues/"+is.Key, body); code != 400 {
			t.Errorf("patch %v: %d %s", body, code, data)
		}
	}
}

func TestSubtasks(t *testing.T) {
	f := newFixture(t)
	parent := f.createIssue(f.member, map[string]any{"title": "Parent"})
	var sp domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &sp)
	f.member.must("PATCH", "/api/issues/"+parent.Key, map[string]any{"sprint_id": sp.ID}, 200, nil)

	// A new subtask inherits the parent's sprint, even if another sprint is requested.
	sub := f.createIssue(f.member, map[string]any{"title": "Sub", "parent_id": parent.ID, "sprint_id": nil})
	if sub.ParentID == nil || *sub.ParentID != parent.ID || sub.SprintID == nil || *sub.SprintID != sp.ID || sub.ParentKey == nil || *sub.ParentKey != parent.Key {
		t.Fatalf("subtask = %+v", sub)
	}
	pd := f.issue(parent.Key)
	if len(pd.Subtasks) != 1 || pd.SubtaskCount != 1 || pd.SubtaskDone != 0 {
		t.Fatalf("parent subtasks = %+v", pd.Subtasks)
	}
	if pd.Activities[0].Action != "subtask_added" || pd.Activities[0].NewValue != sub.Key {
		t.Fatalf("parent activity = %+v", pd.Activities[0])
	}

	// Done subtasks are counted.
	f.member.must("PATCH", "/api/issues/"+sub.Key, map[string]any{"lane_id": f.lanes[3].ID}, 200, nil)
	if pd = f.issue(parent.Key); pd.SubtaskDone != 1 {
		t.Fatalf("subtask_done = %d", pd.SubtaskDone)
	}

	// No nesting, in either direction.
	code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "Nested", "parent_id": sub.ID})
	if code != 400 || errCode(data) != "nested_subtask" {
		t.Fatalf("subtask of subtask: %d %s", code, data)
	}
	other := f.createIssue(f.member, map[string]any{"title": "Other"})
	code, data = f.member.do("PATCH", "/api/issues/"+parent.Key, map[string]any{"parent_id": other.ID})
	if code != 400 || errCode(data) != "nested_subtask" {
		t.Fatalf("issue with children becomes subtask: %d %s", code, data)
	}
	if code, _ := f.member.do("PATCH", "/api/issues/"+other.Key, map[string]any{"parent_id": other.ID}); code != 400 {
		t.Fatalf("own parent: %d", code)
	}

	// Moving the parent to another sprint moves its subtasks; subtasks cannot move sprint on their own.
	var sp2 domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S2"}, 201, &sp2)
	f.member.must("POST", "/api/issues/"+parent.Key+"/move", map[string]any{"sprint_id": sp2.ID}, 200, nil)
	if s := f.issue(sub.Key); s.SprintID == nil || *s.SprintID != sp2.ID {
		t.Fatalf("subtask sprint after parent move = %v", s.SprintID)
	}
	f.member.must("PATCH", "/api/issues/"+parent.Key, map[string]any{"sprint_id": nil}, 200, nil)
	if s := f.issue(sub.Key); s.SprintID != nil {
		t.Fatalf("subtask sprint after parent patch = %v", s.SprintID)
	}
	code, data = f.member.do("POST", "/api/issues/"+sub.Key+"/move", map[string]any{"sprint_id": sp.ID})
	if code != 400 || errCode(data) != "subtask_sprint" {
		t.Fatalf("move subtask sprint: %d %s", code, data)
	}

	// Re-parenting an existing issue adopts the new parent's sprint.
	f.member.must("PATCH", "/api/issues/"+parent.Key, map[string]any{"sprint_id": sp.ID}, 200, nil)
	var od domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+other.Key, map[string]any{"parent_id": parent.ID}, 200, &od)
	if od.SprintID == nil || *od.SprintID != sp.ID {
		t.Fatalf("re-parented sprint = %v", od.SprintID)
	}

	// Deleting the parent deletes subtasks.
	f.member.must("DELETE", "/api/issues/"+parent.Key, nil, 200, nil)
	for _, k := range []string{parent.Key, sub.Key, other.Key} {
		if code, _ := f.member.do("GET", "/api/issues/"+k, nil); code != 404 {
			t.Errorf("%s after parent delete: %d", k, code)
		}
	}
}

func TestDeleteSubtaskLogsOnParent(t *testing.T) {
	f := newFixture(t)
	parent := f.createIssue(f.member, map[string]any{"title": "Parent"})
	sub := f.createIssue(f.member, map[string]any{"title": "Sub", "parent_id": parent.ID})
	f.member.must("DELETE", "/api/issues/"+sub.Key, nil, 200, nil)
	pd := f.issue(parent.Key)
	if pd.SubtaskCount != 0 || pd.Activities[0].Action != "subtask_deleted" || pd.Activities[0].OldValue != sub.Key {
		t.Fatalf("parent after subtask delete: count %d, activity %+v", pd.SubtaskCount, pd.Activities[0])
	}
}

func order(f *fixture) []string {
	return keysOf(f.listIssues(""))
}

func TestMoveRanking(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	b := f.createIssue(f.member, map[string]any{"title": "B"})
	c := f.createIssue(f.member, map[string]any{"title": "C"})
	if got := order(f); !reflect.DeepEqual(got, []string{a.Key, b.Key, c.Key}) {
		t.Fatalf("initial order %v", got)
	}

	cases := []struct {
		name string
		move string
		body map[string]any
		want []string
	}{
		{"between A and B", c.Key, map[string]any{"prev_id": a.ID, "next_id": b.ID}, []string{a.Key, c.Key, b.Key}},
		{"to top", b.Key, map[string]any{"next_id": a.ID}, []string{b.Key, a.Key, c.Key}},
		{"after prev only", b.Key, map[string]any{"prev_id": a.ID}, []string{a.Key, b.Key, c.Key}},
		{"to bottom", a.Key, map[string]any{"prev_id": c.ID}, []string{b.Key, c.Key, a.Key}},
		{"no neighbours keeps rank", c.Key, map[string]any{"lane_id": f.lanes[2].ID}, []string{b.Key, c.Key, a.Key}},
	}
	for _, tc := range cases {
		var res domain.IssueSummary
		f.member.must("POST", "/api/issues/"+tc.move+"/move", tc.body, 200, &res)
		if got := order(f); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: order %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := f.issue(c.Key); got.LaneID != f.lanes[2].ID {
		t.Fatalf("lane change via move: %d", got.LaneID)
	}

	// Neighbours from another project are rejected.
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	var foreign domain.IssueSummary
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "foreign"}, 201, &foreign)
	if code, _ := f.member.do("POST", "/api/issues/"+a.Key+"/move", map[string]any{"prev_id": foreign.ID}); code != 400 {
		t.Fatalf("foreign neighbour: %d", code)
	}
}

func TestMoveRebalancesCollidingRanks(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	b := f.createIssue(f.member, map[string]any{"title": "B"})
	c := f.createIssue(f.member, map[string]any{"title": "C"})
	// Squeeze A and B together so no midpoint fits.
	if _, err := f.app.db.Exec(`UPDATE issues SET rank = 5 WHERE id = ?`, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.db.Exec(`UPDATE issues SET rank = 5.0000000001 WHERE id = ?`, b.ID); err != nil {
		t.Fatal(err)
	}
	f.member.must("POST", "/api/issues/"+c.Key+"/move", map[string]any{"prev_id": a.ID, "next_id": b.ID}, 200, nil)
	issues := f.listIssues("")
	if got := keysOf(issues); !reflect.DeepEqual(got, []string{a.Key, c.Key, b.Key}) {
		t.Fatalf("regression: rebalance (issues.go) evaluates its correlated ROW_NUMBER subquery against the partially updated table, "+
			"so when an early row's new rank jumps past later rows the order is corrupted (all ranks collapse); order %v", got)
	}
	for i := 1; i < len(issues); i++ {
		if issues[i].Rank-issues[i-1].Rank < 1 {
			t.Fatalf("ranks not rebalanced: %v / %v", issues[i-1].Rank, issues[i].Rank)
		}
	}
}

// Repeatedly inserting at the same spot must keep a strict order (exercises rebalance).
func TestMoveManyIntoSameGap(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	b := f.createIssue(f.member, map[string]any{"title": "B"})
	want := []string{a.Key}
	var moved []domain.IssueSummary
	for i := 0; i < 60; i++ {
		x := f.createIssue(f.member, map[string]any{"title": "X"})
		// Always insert directly before B.
		prev := a.ID
		if len(moved) > 0 {
			prev = moved[len(moved)-1].ID
		}
		f.member.must("POST", "/api/issues/"+x.Key+"/move", map[string]any{"prev_id": prev, "next_id": b.ID}, 200, nil)
		moved = append(moved, x)
	}
	for _, m := range moved {
		want = append(want, m.Key)
	}
	want = append(want, b.Key)
	if got := order(f); !reflect.DeepEqual(got, want) {
		t.Fatalf("order after 60 inserts:\n got %v\nwant %v", got, want)
	}
}

func TestListIssuesHidesClosedSprints(t *testing.T) {
	f := newFixture(t)
	var sp domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{}, 201, &sp)
	done := f.createIssue(f.member, map[string]any{"title": "Done", "sprint_id": sp.ID, "lane_id": f.lanes[3].ID})
	f.createIssue(f.member, map[string]any{"title": "Backlog"})
	f.member.must("POST", "/api/sprints/"+itoa(sp.ID)+"/start", map[string]any{}, 200, nil)
	f.member.must("POST", "/api/sprints/"+itoa(sp.ID)+"/complete", map[string]any{}, 200, nil)

	if got := keysOf(f.listIssues("")); len(got) != 1 || got[0] == done.Key {
		t.Fatalf("default list = %v", got)
	}
	if got := f.listIssues("?include_closed=1"); len(got) != 2 {
		t.Fatalf("include_closed list = %v", keysOf(got))
	}
	// Closed-sprint issues are still reachable directly.
	f.member.must("GET", "/api/issues/"+done.Key, nil, 200, nil)
}

func TestWatch(t *testing.T) {
	f := newFixture(t)
	is := f.createIssue(f.member, map[string]any{"title": "x"})
	f.viewer.must("POST", "/api/issues/"+is.Key+"/watch", map[string]any{}, 200, nil)
	f.viewer.must("POST", "/api/issues/"+is.Key+"/watch", map[string]any{}, 200, nil) // idempotent
	if d := f.issue(is.Key); !containsID(d.WatcherIDs, f.uid["vic"]) || len(d.WatcherIDs) != 2 {
		t.Fatalf("watchers = %v", d.WatcherIDs)
	}
	f.viewer.must("DELETE", "/api/issues/"+is.Key+"/watch", nil, 200, nil)
	if d := f.issue(is.Key); containsID(d.WatcherIDs, f.uid["vic"]) {
		t.Fatal("still watching")
	}
}

func TestSearch(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "Fix login page"})
	f.createIssue(f.member, map[string]any{"title": "Other", "description": "the LOGIN form breaks"})
	f.createIssue(f.member, map[string]any{"title": "100% coverage"})
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "Secret login"}, 201, nil)

	search := func(c *client, q string) []string {
		var res []domain.IssueSummary
		c.must("GET", "/api/search?q="+q, nil, 200, &res)
		return keysOf(res)
	}
	if got := search(f.member, "login"); len(got) != 2 {
		t.Fatalf("member search login = %v", got)
	}
	if got := search(f.admin, "login"); len(got) != 3 {
		t.Fatalf("admin search login = %v", got)
	}
	if got := search(f.outsider, "login"); len(got) != 0 {
		t.Fatalf("outsider search = %v", got)
	}
	if got := search(f.admin, "login&project=ops"); len(got) != 1 || !strings.HasPrefix(got[0], "OPS-") {
		t.Fatalf("project filter = %v", got)
	}
	// Exact key match comes first; key match is case-insensitive.
	if got := search(f.member, "web-2"); len(got) == 0 || got[0] != "WEB-2" {
		t.Fatalf("key search = %v", got)
	}
	// % and _ are plain characters; matches start a word ("0%" is inside "100%").
	if got := search(f.member, "100%25"); len(got) != 1 || got[0] != "WEB-3" {
		t.Fatalf("percent search = %v", got)
	}
	if got := search(f.member, "0%25"); len(got) != 0 {
		t.Fatalf("match inside a word = %v", got)
	}
	if got := search(f.member, "__"); len(got) != 0 {
		t.Fatalf("underscore wildcard not escaped: %v", got)
	}
	if got := search(f.member, "x"); len(got) != 0 {
		t.Fatalf("1-char query should return nothing, got %v", got)
	}
}
