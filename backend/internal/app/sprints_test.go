package app

import (
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"strings"
	"testing"
	"time"
)

func TestSprintLifecycle(t *testing.T) {
	f := newFixture(t)
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"use_sprints": true}, 200, nil)

	var s1, s2 domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": ""}, 201, &s1)
	if s1.Name != "WEB Sprint 1" || s1.State != "planned" {
		t.Fatalf("auto-named sprint = %+v", s1)
	}
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "Second", "goal": " g ", "start_date": "2030-01-01", "end_date": "2030-01-14"}, 201, &s2)
	if s2.Goal != "g" || s2.StartDate == nil || *s2.StartDate != "2030-01-01" {
		t.Fatalf("sprint 2 = %+v", s2)
	}
	if code, _ := f.member.do("POST", "/api/projects/WEB/sprints", map[string]any{"start_date": "01.01.2030"}); code != 400 {
		t.Fatalf("bad date: %d", code)
	}

	// Partial update: only goal changes.
	var upd domain.Sprint
	f.member.must("PATCH", "/api/sprints/"+itoa(s2.ID), map[string]any{"goal": "new goal"}, 200, &upd)
	if upd.Goal != "new goal" || upd.Name != "Second" || upd.StartDate == nil {
		t.Fatalf("partial update = %+v", upd)
	}
	f.member.must("PATCH", "/api/sprints/"+itoa(s2.ID), map[string]any{"end_date": nil}, 200, &upd)
	if upd.EndDate != nil {
		t.Fatalf("end_date not cleared: %v", *upd.EndDate)
	}
	if code, _ := f.member.do("PATCH", "/api/sprints/"+itoa(s2.ID), map[string]any{"name": ""}); code != 400 {
		t.Fatalf("empty sprint name: %d", code)
	}

	open1 := f.createIssue(f.member, map[string]any{"title": "open", "sprint_id": s1.ID})
	done1 := f.createIssue(f.member, map[string]any{"title": "done", "sprint_id": s1.ID, "lane_id": f.lanes[3].ID})
	sub := f.createIssue(f.member, map[string]any{"title": "sub", "parent_id": open1.ID})

	// Start: default dates; only one active sprint at a time.
	var started domain.Sprint
	f.member.must("POST", "/api/sprints/"+itoa(s1.ID)+"/start", map[string]any{}, 200, &started)
	today := time.Now().Format("2006-01-02")
	if started.State != "active" || started.StartDate == nil || *started.StartDate != today || started.EndDate == nil {
		t.Fatalf("started = %+v", started)
	}
	code, data := f.member.do("POST", "/api/sprints/"+itoa(s2.ID)+"/start", map[string]any{})
	if code != 409 || errCode(data) != "sprint_active" {
		t.Fatalf("second start: %d %s", code, data)
	}
	if code, _ := f.member.do("POST", "/api/sprints/"+itoa(s1.ID)+"/start", map[string]any{}); code != 400 {
		t.Fatalf("start active sprint: %d", code)
	}
	if code, _ := f.member.do("POST", "/api/sprints/"+itoa(s2.ID)+"/complete", map[string]any{}); code != 400 {
		t.Fatalf("complete planned sprint: %d", code)
	}

	// Complete into a non-planned sprint is rejected.
	if code, _ := f.member.do("POST", "/api/sprints/"+itoa(s1.ID)+"/complete", map[string]any{"move_to": s1.ID}); code != 400 {
		t.Fatalf("complete into itself: %d", code)
	}
	// Complete: open issues (and their subtasks) carry over to s2, done ones stay with the closed sprint.
	f.member.must("POST", "/api/sprints/"+itoa(s1.ID)+"/complete", map[string]any{"move_to": s2.ID}, 200, nil)
	if d := f.issue(open1.Key); d.SprintID == nil || *d.SprintID != s2.ID {
		t.Fatalf("open issue sprint after complete = %v", d.SprintID)
	}
	if d := f.issue(sub.Key); d.SprintID == nil || *d.SprintID != s2.ID {
		t.Fatalf("subtask sprint after complete = %v", d.SprintID)
	}
	if d := f.issue(done1.Key); d.SprintID == nil || *d.SprintID != s1.ID {
		t.Fatalf("done issue sprint after complete = %v", d.SprintID)
	}
	var pd projectData
	f.member.must("GET", "/api/projects/WEB", nil, 200, &pd)
	states := map[int64]string{}
	for _, s := range pd.Sprints {
		states[s.ID] = s.State
	}
	if states[s1.ID] != "closed" || states[s2.ID] != "planned" {
		t.Fatalf("states = %v", states)
	}

	// Closed sprints cannot take issues or be deleted.
	if code, _ := f.member.do("PATCH", "/api/issues/"+open1.Key, map[string]any{"sprint_id": s1.ID}); code != 400 {
		t.Fatalf("assign to closed sprint: %d", code)
	}
	if code, _ := f.member.do("DELETE", "/api/sprints/"+itoa(s1.ID), nil); code != 400 {
		t.Fatalf("delete closed sprint: %d", code)
	}

	// Deleting a planned sprint returns its issues to the backlog.
	f.member.must("DELETE", "/api/sprints/"+itoa(s2.ID), nil, 200, nil)
	if d := f.issue(open1.Key); d.SprintID != nil {
		t.Fatalf("issue sprint after sprint delete = %v", d.SprintID)
	}
}

func TestCompleteSprintToBacklog(t *testing.T) {
	f := newFixture(t)
	var s domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{}, 201, &s)
	is := f.createIssue(f.member, map[string]any{"title": "x", "sprint_id": s.ID, "lane_id": f.lanes[1].ID})
	f.member.must("POST", "/api/sprints/"+itoa(s.ID)+"/start", map[string]any{"start_date": "2030-02-01", "end_date": "2030-02-10"}, 200, nil)
	var pd projectData
	f.member.must("GET", "/api/projects/WEB", nil, 200, &pd)
	if *pd.Sprints[0].StartDate != "2030-02-01" || *pd.Sprints[0].EndDate != "2030-02-10" {
		t.Fatalf("explicit dates ignored: %+v", pd.Sprints[0])
	}
	f.member.must("POST", "/api/sprints/"+itoa(s.ID)+"/complete", map[string]any{"move_to": nil}, 200, nil)
	if d := f.issue(is.Key); d.SprintID != nil || d.LaneID != f.lanes[1].ID {
		t.Fatalf("after complete: sprint %v lane %d", d.SprintID, d.LaneID)
	}
}

func TestStartSprintRejectsEndBeforeStart(t *testing.T) {
	f := newFixture(t)
	var s domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{}, 201, &s)
	// The UI translates the code (err.invalid_dates) instead of showing the English message.
	code, data := f.member.do("POST", "/api/sprints/"+itoa(s.ID)+"/start", map[string]any{"start_date": "2030-02-10", "end_date": "2030-02-01"})
	if code != 400 || errCode(data) != "invalid_dates" {
		t.Fatalf("end before start: %d %s", code, data)
	}
}

// Start and complete take an optional body; it is read only up to the JSON body limit (a member
// must not make the server buffer an arbitrarily large request). A body over the limit counts as
// no body: the sprint starts with its default dates.
func TestStartSprintBodyIsBounded(t *testing.T) {
	f := newFixture(t)
	var s domain.Sprint
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{}, 201, &s)
	pad := strings.Repeat("x", httpx.MaxJSONBody)
	var started domain.Sprint
	f.member.must("POST", "/api/sprints/"+itoa(s.ID)+"/start", map[string]any{"start_date": "2030-02-01", "end_date": "2030-02-10", "pad": pad}, 200, &started)
	if started.StartDate != nil && *started.StartDate == "2030-02-01" {
		t.Fatalf("a body over %d bytes was read completely", httpx.MaxJSONBody)
	}
}

func TestSprintForeignProject(t *testing.T) {
	f := newFixture(t)
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	var foreign domain.Sprint
	f.admin.must("POST", "/api/projects/OPS/sprints", map[string]any{}, 201, &foreign)
	is := f.createIssue(f.member, map[string]any{"title": "x"})
	if code, _ := f.member.do("PATCH", "/api/issues/"+is.Key, map[string]any{"sprint_id": foreign.ID}); code != 400 {
		t.Fatalf("foreign sprint on issue: %d", code)
	}
	if code, _ := f.member.do("PATCH", "/api/sprints/"+itoa(foreign.ID), map[string]any{"goal": "x"}); code != 404 {
		t.Fatalf("member edits foreign sprint: %d", code)
	}
}
