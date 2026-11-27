package app

import (
	"kanban/internal/domain"
	"testing"
)

func TestEstimates(t *testing.T) {
	f := newFixture(t)

	var p domain.Project
	f.owner.must("GET", "/api/projects/WEB", nil, 200, &struct {
		Project *domain.Project `json:"project"`
	}{&p})
	if p.Estimation != "points" {
		t.Fatalf("default estimation = %q", p.Estimation)
	}
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"estimation": "hours"}, 200, &p)
	if p.Estimation != "hours" {
		t.Fatalf("estimation after patch = %q", p.Estimation)
	}
	if code, _ := f.owner.do("PATCH", "/api/projects/WEB", map[string]any{"estimation": "tshirt"}); code != 400 {
		t.Fatalf("invalid estimation: %d", code)
	}
	if code, _ := f.member.do("PATCH", "/api/projects/WEB", map[string]any{"estimation": "none"}); code != 403 {
		t.Fatalf("member changes estimation: %d", code)
	}

	is := f.createIssue(f.member, map[string]any{"title": "x", "estimate": 5})
	if is.Estimate == nil || *is.Estimate != 5 {
		t.Fatalf("created estimate = %v", is.Estimate)
	}
	noEst := f.createIssue(f.member, map[string]any{"title": "y"})
	if noEst.Estimate != nil {
		t.Fatalf("default estimate = %v", *noEst.Estimate)
	}

	// Rounded to 2 decimals, change is logged.
	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"estimate": 2.345678}, 200, &d)
	if d.Estimate == nil || *d.Estimate != 2.35 {
		t.Fatalf("rounded estimate = %v", d.Estimate)
	}
	var act *domain.Activity
	for i := range d.Activities {
		if d.Activities[i].Field == "estimate" {
			act = &d.Activities[i]
			break
		}
	}
	if act == nil || act.OldValue != "5" || act.NewValue != "2.35" {
		t.Fatalf("estimate activity = %+v", act)
	}

	// null clears.
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"estimate": nil}, 200, &d)
	if d.Estimate != nil {
		t.Fatalf("estimate not cleared: %v", *d.Estimate)
	}

	for _, bad := range []any{-1, 10000, "five"} {
		code, data := f.member.do("PATCH", "/api/issues/"+is.Key, map[string]any{"estimate": bad})
		if code != 400 {
			t.Errorf("estimate %v: %d %s", bad, code, data)
		}
	}
	code, data := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "z", "estimate": -3})
	if code != 400 || errCode(data) != "invalid_estimate" {
		t.Fatalf("create with negative estimate: %d %s", code, data)
	}
	// Boundaries are allowed.
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"estimate": 0}, 200, &d)
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"estimate": 9999}, 200, &d)
}

func TestMCPEstimates(t *testing.T) {
	f := newFixture(t)
	m := f.mcpFor(f.member)

	var proj struct {
		EstimationUnit string `json:"estimation_unit"`
	}
	m.ok("get_project", map[string]any{"project_key": "WEB"}, &proj)
	if proj.EstimationUnit != "points" {
		t.Fatalf("estimation_unit = %q", proj.EstimationUnit)
	}

	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "a", "estimate": 3}, nil)
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "b", "estimate": 5.5}, nil)
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "c"}, nil)

	var l struct {
		EstimateSum    float64 `json:"estimate_sum"`
		EstimationUnit string  `json:"estimation_unit"`
		Issues         []struct {
			Key      string   `json:"key"`
			Estimate *float64 `json:"estimate"`
		} `json:"issues"`
	}
	m.ok("list_issues", map[string]any{"project_key": "WEB"}, &l)
	if l.EstimateSum != 8.5 || l.EstimationUnit != "points" || l.Issues[0].Estimate == nil || *l.Issues[0].Estimate != 3 || l.Issues[2].Estimate != nil {
		t.Fatalf("list_issues = %+v", l)
	}

	m.ok("update_issue", map[string]any{"issue_key": "WEB-1", "estimate": 8}, nil)
	if d := f.issue("WEB-1"); d.Estimate == nil || *d.Estimate != 8 {
		t.Fatalf("estimate after update = %v", d.Estimate)
	}
	m.ok("update_issue", map[string]any{"issue_key": "WEB-1", "estimate": nil}, nil)
	if d := f.issue("WEB-1"); d.Estimate != nil {
		t.Fatalf("estimate not cleared: %v", *d.Estimate)
	}
	m.fails("update_issue", map[string]any{"issue_key": "WEB-1", "estimate": "lots"}, "estimate")
	m.fails("update_issue", map[string]any{"issue_key": "WEB-1", "estimate": -1}, "estimate")
}
