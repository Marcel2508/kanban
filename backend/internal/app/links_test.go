package app

import (
	"kanban/internal/domain"
	"strings"
	"testing"
)

func (f *fixture) links() []domain.IssueLink {
	f.t.Helper()
	var out []domain.IssueLink
	f.admin.must("GET", "/api/projects/WEB/links", nil, 200, &out)
	return out
}

func TestLinksCreateListDelete(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	b := f.createIssue(f.member, map[string]any{"title": "B"})
	c := f.createIssue(f.member, map[string]any{"title": "C"})

	// A blocks B
	var l domain.IssueLink
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": b.Key, "type": "blocks"}, 201, &l)
	if l.SourceKey != a.Key || l.TargetKey != b.Key || l.Type != "blocks" {
		t.Fatalf("link = %+v", l)
	}
	// inverse from the UI: C is blocked by A → stored as A blocks C
	f.member.must("POST", "/api/issues/"+c.Key+"/links", map[string]any{"target_key": a.Key, "type": "blocked_by"}, 201, &l)
	if l.SourceKey != a.Key || l.TargetKey != c.Key || l.Type != "blocks" {
		t.Fatalf("inverse link = %+v", l)
	}
	// direction=incoming does the same
	f.member.must("POST", "/api/issues/"+c.Key+"/links", map[string]any{"target_key": b.Key, "type": "duplicates", "direction": "incoming"}, 201, &l)
	if l.SourceKey != b.Key || l.TargetKey != c.Key || l.Type != "duplicates" {
		t.Fatalf("incoming link = %+v", l)
	}
	// relates is symmetric: reverse counts as duplicate
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": c.Key, "type": "relates"}, 201, nil)
	code, data := f.member.do("POST", "/api/issues/"+c.Key+"/links", map[string]any{"target_key": a.Key, "type": "relates"})
	if code != 409 || errCode(data) != "link_exists" {
		t.Fatalf("reverse relates: %d %s", code, data)
	}
	code, data = f.member.do("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": b.Key, "type": "blocks"})
	if code != 409 || errCode(data) != "link_exists" {
		t.Fatalf("duplicate: %d %s", code, data)
	}

	if got := len(f.links()); got != 4 {
		t.Fatalf("links = %d, want 4", got)
	}
	// activities on both sides
	hasAct := func(key, action, field, val string) bool {
		for _, ac := range f.issue(key).Activities {
			if ac.Action == action && ac.Field == field && (ac.NewValue == val || ac.OldValue == val) {
				return true
			}
		}
		return false
	}
	if !hasAct(a.Key, "link_added", "blocks", b.Key) || !hasAct(b.Key, "link_added", "blocked_by", a.Key) {
		t.Fatal("missing link_added activities")
	}

	// delete
	links := f.links()
	f.member.must("DELETE", "/api/links/"+itoa(links[0].ID), nil, 200, nil)
	if got := len(f.links()); got != 3 {
		t.Fatalf("after delete = %d", got)
	}
	if !hasAct(b.Key, "link_removed", "blocked_by", a.Key) {
		t.Fatal("missing link_removed activity")
	}
	f.member.must("DELETE", "/api/links/"+itoa(links[0].ID), nil, 404, nil)

	// cascade on issue delete
	f.member.must("DELETE", "/api/issues/"+a.Key, nil, 200, nil)
	for _, l := range f.links() {
		if l.SourceID == a.ID || l.TargetID == a.ID {
			t.Fatalf("link survived issue delete: %+v", l)
		}
	}
}

func TestLinksValidation(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	var ops domain.IssueSummary
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "other"}, 201, &ops)

	for _, c := range []struct {
		name string
		body map[string]any
		want int
	}{
		{"self", map[string]any{"target_key": a.Key, "type": "blocks"}, 400},
		{"bad type", map[string]any{"target_key": "WEB-999", "type": "parent"}, 400},
		{"missing target", map[string]any{"target_key": "WEB-999", "type": "relates"}, 400},
		{"garbage target", map[string]any{"target_key": "../me", "type": "relates"}, 400},
		{"other project", map[string]any{"target_key": ops.Key, "type": "relates"}, 400},
	} {
		code, data := f.admin.do("POST", "/api/issues/"+a.Key+"/links", c.body)
		if code != c.want {
			t.Errorf("%s: %d %s", c.name, code, data)
		}
	}
	if n := len(f.links()); n != 0 {
		t.Fatalf("links created: %d", n)
	}
}

func TestLinksPermissions(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	b := f.createIssue(f.member, map[string]any{"title": "B"})
	body := map[string]any{"target_key": b.Key, "type": "relates"}

	f.viewer.must("POST", "/api/issues/"+a.Key+"/links", body, 403, nil)
	f.outsider.must("POST", "/api/issues/"+a.Key+"/links", body, 404, nil)
	f.outsider.must("GET", "/api/projects/WEB/links", nil, 404, nil)
	f.viewer.must("GET", "/api/projects/WEB/links", nil, 200, nil)

	var l domain.IssueLink
	f.member.must("POST", "/api/issues/"+a.Key+"/links", body, 201, &l)
	f.viewer.must("DELETE", "/api/links/"+itoa(l.ID), nil, 403, nil)
	f.outsider.must("DELETE", "/api/links/"+itoa(l.ID), nil, 404, nil)
	f.owner.must("DELETE", "/api/links/"+itoa(l.ID), nil, 200, nil)
}

func TestLinksMCPAndBlocked(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "Blocker"})
	b := f.createIssue(f.member, map[string]any{"title": "Waiting"})
	c := f.createIssue(f.member, map[string]any{"title": "Free"})
	m := f.mcpFor(f.member)

	m.ok("link_issues", map[string]any{"issue_key": b.Key, "type": "blocked_by", "other_key": a.Key}, nil)
	m.ok("link_issues", map[string]any{"issue_key": c.Key, "type": "relates", "other_key": a.Key}, nil)
	m.fails("link_issues", map[string]any{"issue_key": b.Key, "type": "blocked_by", "other_key": a.Key}, "already linked")
	m.fails("link_issues", map[string]any{"issue_key": b.Key, "type": "nonsense", "other_key": a.Key}, "type must be")

	var got struct {
		Issue struct {
			BlockedBy []string `json:"blocked_by"`
		} `json:"issue"`
		Links []struct{ Type, Key, Status string } `json:"links"`
	}
	m.ok("get_issue", map[string]any{"issue_key": b.Key}, &got)
	if len(got.Issue.BlockedBy) != 1 || got.Issue.BlockedBy[0] != a.Key {
		t.Fatalf("blocked_by = %v", got.Issue.BlockedBy)
	}
	if len(got.Links) != 1 || got.Links[0].Type != "blocked_by" || got.Links[0].Key != a.Key {
		t.Fatalf("links = %+v", got.Links)
	}
	m.ok("get_issue", map[string]any{"issue_key": a.Key}, &got)
	types := []string{}
	for _, l := range got.Links {
		types = append(types, l.Type+":"+l.Key)
	}
	if strings.Join(types, ",") != "blocks:"+b.Key+",relates:"+c.Key {
		t.Fatalf("A links = %v", types)
	}

	var list struct {
		Issues []struct {
			Key       string   `json:"key"`
			BlockedBy []string `json:"blocked_by"`
		} `json:"issues"`
	}
	m.ok("list_issues", map[string]any{"project_key": "WEB", "blocked": true}, &list)
	if len(list.Issues) != 1 || list.Issues[0].Key != b.Key {
		t.Fatalf("blocked list = %+v", list.Issues)
	}
	m.ok("list_issues", map[string]any{"project_key": "WEB", "blocked": false}, &list)
	if len(list.Issues) != 2 {
		t.Fatalf("unblocked list = %+v", list.Issues)
	}

	// blocker done → no longer blocked
	f.member.must("PATCH", "/api/issues/"+a.Key, map[string]any{"lane_id": f.lanes[len(f.lanes)-1].ID}, 200, nil)
	m.ok("list_issues", map[string]any{"project_key": "WEB", "blocked": true}, &list)
	if len(list.Issues) != 0 {
		t.Fatalf("done blocker still blocks: %+v", list.Issues)
	}

	// unlink
	m.fails("unlink_issues", map[string]any{"issue_key": b.Key, "other_key": c.Key}, "no matching link")
	m.ok("unlink_issues", map[string]any{"issue_key": a.Key, "other_key": b.Key, "type": "blocks"}, nil)
	m.ok("unlink_issues", map[string]any{"issue_key": a.Key, "other_key": c.Key}, nil)
	if n := len(f.links()); n != 0 {
		t.Fatalf("links left: %d", n)
	}

	// viewer cannot link via MCP
	v := f.mcpFor(f.viewer)
	v.fails("link_issues", map[string]any{"issue_key": a.Key, "type": "relates", "other_key": b.Key}, "forbidden")
}
