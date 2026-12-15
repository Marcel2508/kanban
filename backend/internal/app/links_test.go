package app

import (
	"kanban/internal/domain"
	"kanban/internal/realtime"
	"strings"
	"testing"
	"time"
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
		{"project without access", map[string]any{"target_key": ops.Key, "type": "relates"}, 400},
	} {
		code, data := f.member.do("POST", "/api/issues/"+a.Key+"/links", c.body)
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

func TestLinksAcrossProjects(t *testing.T) {
	f := newFixture(t)
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	f.admin.must("PUT", "/api/projects/OPS/members/"+itoa(f.uid["mia"]), map[string]any{"role": "viewer"}, 200, nil)
	web := f.createIssue(f.member, map[string]any{"title": "Website bug"})
	var ops domain.IssueSummary
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "Server upgrade"}, 201, &ops)

	// mia edits WEB and reads OPS: she may link from WEB, not from OPS
	var l domain.IssueLink
	f.member.must("POST", "/api/issues/"+web.Key+"/links", map[string]any{"target_key": ops.Key, "type": "blocked_by"}, 201, &l)
	if l.SourceKey != ops.Key || l.TargetKey != web.Key || l.Foreign == nil || l.Foreign.Key != ops.Key || l.Foreign.ProjectKey != "OPS" ||
		l.Foreign.Title != "Server upgrade" || l.Foreign.Status != "To Do" || l.Foreign.StatusTone != "todo" || l.Foreign.Done {
		t.Fatalf("created link = %+v foreign %+v", l, l.Foreign)
	}
	f.member.must("POST", "/api/issues/"+ops.Key+"/links", map[string]any{"target_key": web.Key, "type": "relates"}, 403, nil)

	// both projects list it, each with the other project's end as foreign
	var webLinks, opsLinks []domain.IssueLink
	f.member.must("GET", "/api/projects/WEB/links", nil, 200, &webLinks)
	f.member.must("GET", "/api/projects/OPS/links", nil, 200, &opsLinks)
	if len(webLinks) != 1 || webLinks[0].Foreign == nil || webLinks[0].Foreign.Key != ops.Key {
		t.Fatalf("WEB links = %+v", webLinks)
	}
	if len(opsLinks) != 1 || opsLinks[0].Foreign == nil || opsLinks[0].Foreign.Key != web.Key || opsLinks[0].Foreign.ProjectName == "" {
		t.Fatalf("OPS links = %+v", opsLinks)
	}
	// both histories record it
	found := false
	for _, a := range f.issue(ops.Key).Activities {
		found = found || (a.Action == "link_added" && a.Field == "blocks" && a.NewValue == web.Key)
	}
	if !found {
		t.Fatal("OPS history lacks the link")
	}

	// vic (WEB viewer, no OPS access) sees only the key: no id, title, status or project
	hidden := func() domain.IssueLink {
		t.Helper()
		var ls []domain.IssueLink
		f.viewer.must("GET", "/api/projects/WEB/links", nil, 200, &ls)
		if len(ls) != 1 || ls[0].Foreign == nil || !ls[0].Foreign.Hidden || ls[0].SourceKey != ops.Key || ls[0].SourceID != 0 ||
			ls[0].TargetKey != web.Key || ls[0].Foreign.Key != ops.Key || ls[0].Foreign.Title != "" || ls[0].Foreign.Status != "" || ls[0].Foreign.ProjectName != "" {
			t.Fatalf("hidden link for vic = %+v foreign %+v", ls, ls[0].Foreign)
		}
		return ls[0]
	}
	if hidden().Foreign.Done {
		t.Fatal("hidden blocker reported done")
	}
	if _, body := f.viewer.do("GET", "/api/issues/"+web.Key, nil); strings.Contains(string(body), "Server upgrade") {
		t.Fatalf("issue detail leaks the hidden issue's title: %s", body)
	}
	// vic can neither link to OPS nor remove the link (viewer); ollie (WEB owner) cannot link to OPS
	f.viewer.must("POST", "/api/issues/"+web.Key+"/links", map[string]any{"target_key": ops.Key, "type": "relates"}, 403, nil)
	f.viewer.must("DELETE", "/api/links/"+itoa(l.ID), nil, 403, nil)
	f.owner.must("POST", "/api/issues/"+web.Key+"/links", map[string]any{"target_key": ops.Key, "type": "relates"}, 400, nil)
	f.outsider.must("DELETE", "/api/links/"+itoa(l.ID), nil, 404, nil)

	// done in OPS → shows as done
	var opsLanes struct {
		Lanes []domain.Lane `json:"lanes"`
	}
	f.admin.must("GET", "/api/projects/OPS", nil, 200, &opsLanes)
	f.admin.must("POST", "/api/issues/"+ops.Key+"/move", map[string]any{"lane_id": opsLanes.Lanes[len(opsLanes.Lanes)-1].ID}, 200, nil)
	f.member.must("GET", "/api/projects/WEB/links", nil, 200, &webLinks)
	if !webLinks[0].Foreign.Done || webLinks[0].Foreign.StatusTone != "done" {
		t.Fatalf("after done: %+v", webLinks[0].Foreign)
	}
	if !hidden().Foreign.Done {
		t.Fatal("hidden blocker not reported done")
	}

	// the export of one project leaves links to other projects out
	b, err := f.app.imports.Export("WEB", "", "")
	if err != nil || len(b.Links) != 0 {
		t.Fatalf("export links = %+v, %v", b.Links, err)
	}

	// ollie may remove it (edit rights in WEB, though he cannot see OPS), and it is gone on both sides
	f.owner.must("DELETE", "/api/links/"+itoa(l.ID), nil, 200, nil)
	f.member.must("GET", "/api/projects/OPS/links", nil, 200, &opsLinks)
	if len(opsLinks) != 0 {
		t.Fatalf("OPS links after delete = %+v", opsLinks)
	}
}

// Cross-project details: a hidden target end, removal from either side, duplicates in reverse,
// the export, live events to both boards and MCP for a reader without access.
func TestLinksAcrossProjectsSides(t *testing.T) {
	f := newFixture(t)
	var ops struct {
		Project domain.Project `json:"project"`
	}
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	f.admin.must("GET", "/api/projects/OPS", nil, 200, &ops)
	var web struct {
		Project domain.Project `json:"project"`
	}
	f.admin.must("GET", "/api/projects/WEB", nil, 200, &web)
	f.admin.must("PUT", "/api/projects/OPS/members/"+itoa(f.uid["mia"]), map[string]any{"role": "viewer"}, 200, nil)
	f.admin.must("PUT", "/api/projects/OPS/members/"+itoa(f.uid["otto"]), map[string]any{"role": "member"}, 200, nil)
	a := f.createIssue(f.member, map[string]any{"title": "Website task"})
	a2 := f.createIssue(f.member, map[string]any{"title": "Website task 2"})
	var o domain.IssueSummary
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "Ops task"}, 201, &o)

	webCh, opsCh := f.app.hub.Subscribe(web.Project.ID), f.app.hub.Subscribe(ops.Project.ID)
	defer f.app.hub.Unsubscribe(web.Project.ID, webCh)
	defer f.app.hub.Unsubscribe(ops.Project.ID, opsCh)
	gotEvent := func(ch chan realtime.Event, key string) {
		t.Helper()
		timeout := time.After(3 * time.Second)
		for {
			select {
			case e := <-ch:
				if e.Type == realtime.TypeIssue && e.IssueKey == key {
					return
				}
			case <-timeout:
				t.Fatalf("no issue event for %q", key)
			}
		}
	}

	// WEB-a blocks OPS-o: the hidden end for vic is the target
	var l domain.IssueLink
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": o.Key, "type": "blocks"}, 201, &l)
	gotEvent(webCh, a.Key)
	gotEvent(opsCh, o.Key)
	var ls []domain.IssueLink
	f.viewer.must("GET", "/api/projects/WEB/links", nil, 200, &ls)
	if len(ls) != 1 || ls[0].TargetID != 0 || ls[0].SourceID != a.ID || ls[0].TargetKey != o.Key ||
		ls[0].Foreign == nil || !ls[0].Foreign.Hidden || ls[0].Foreign.Key != o.Key || ls[0].Foreign.Title != "" {
		t.Fatalf("hidden target = %+v %+v", ls, ls[0].Foreign)
	}
	_, body := f.viewer.do("GET", "/api/projects/WEB/links", nil)
	if strings.Contains(string(body), `"title"`) || strings.Contains(string(body), "Ops task") {
		t.Fatalf("hidden end leaks fields: %s", body)
	}

	// a change of the OPS issue refreshes WEB's board too (no key: WEB only refetches its lists)
	f.admin.must("PATCH", "/api/issues/"+o.Key, map[string]any{"title": "Ops task (renamed)"}, 200, nil)
	gotEvent(webCh, "")

	// reverse relates across projects is a duplicate
	f.admin.must("POST", "/api/issues/"+a2.Key+"/links", map[string]any{"target_key": o.Key, "type": "relates"}, 201, nil)
	if code, data := f.admin.do("POST", "/api/issues/"+o.Key+"/links", map[string]any{"target_key": a2.Key, "type": "relates"}); code != 409 || errCode(data) != "link_exists" {
		t.Fatalf("reverse relates: %d %s", code, data)
	}

	// the export keeps WEB's own links only
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": a2.Key, "type": "relates"}, 201, nil)
	b, err := f.app.imports.Export("WEB", "", "")
	if err != nil || len(b.Links) != 1 {
		t.Fatalf("export links = %+v, %v", b.Links, err)
	}

	// MCP as vic: the hidden end with key and done, and the blocked filter counts it
	f.admin.must("POST", "/api/issues/"+o.Key+"/links", map[string]any{"target_key": a2.Key, "type": "blocks"}, 201, nil)
	var got struct {
		Issue struct {
			BlockedBy []string `json:"blocked_by"`
		} `json:"issue"`
		Links []map[string]any `json:"links"`
	}
	m := f.mcpFor(f.viewer)
	m.ok("get_issue", map[string]any{"issue_key": a2.Key}, &got)
	if len(got.Issue.BlockedBy) != 1 || got.Issue.BlockedBy[0] != o.Key {
		t.Fatalf("blocked_by = %v", got.Issue.BlockedBy)
	}
	hidden := 0
	for _, x := range got.Links {
		if x["hidden"] == true {
			hidden++
			if x["key"] != o.Key || x["title"] != nil {
				t.Fatalf("hidden MCP link = %v", x)
			}
		}
	}
	if hidden != 2 {
		t.Fatalf("links = %v", got.Links)
	}
	var list struct {
		Issues []struct{ Key string } `json:"issues"`
	}
	m.ok("list_issues", map[string]any{"project_key": "WEB", "blocked": true}, &list)
	if len(list.Issues) != 1 || list.Issues[0].Key != a2.Key {
		t.Fatalf("blocked list = %+v", list.Issues)
	}

	// removal: vic (WEB viewer) no; otto (OPS member, no WEB access) yes, recorded on both sides
	f.viewer.must("DELETE", "/api/links/"+itoa(l.ID), nil, 403, nil)
	f.outsider.must("DELETE", "/api/links/"+itoa(l.ID), nil, 200, nil)
	removed := func(key, val string) bool {
		for _, ac := range f.issue(key).Activities {
			if ac.Action == "link_removed" && ac.OldValue == val {
				return true
			}
		}
		return false
	}
	if !removed(a.Key, o.Key) || !removed(o.Key, a.Key) {
		t.Fatal("link_removed missing on one side")
	}

	// deleting the OPS issue refreshes WEB's board, whose links to it are gone
	f.admin.must("DELETE", "/api/issues/"+o.Key, nil, 200, nil)
	gotEvent(webCh, "")
	ls = nil
	f.member.must("GET", "/api/projects/WEB/links", nil, 200, &ls)
	if len(ls) != 1 || ls[0].Foreign != nil {
		t.Fatalf("WEB links after delete = %+v", ls)
	}
}

func TestLinksChangeType(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	b := f.createIssue(f.member, map[string]any{"title": "B"})
	c := f.createIssue(f.member, map[string]any{"title": "C"})
	var l domain.IssueLink
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": b.Key, "type": "relates"}, 201, &l)

	// from B's side: "B is blocked by A" → stored A blocks B, the same link
	var got domain.IssueLink
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": b.Key, "type": "blocked_by"}, 200, &got)
	if got.ID != l.ID || got.SourceKey != a.Key || got.TargetKey != b.Key || got.Type != "blocks" {
		t.Fatalf("changed link = %+v", got)
	}
	if links := f.links(); len(links) != 1 || links[0].Type != "blocks" || links[0].SourceID != a.ID {
		t.Fatalf("links = %+v", links)
	}
	// one history entry per side, each from its own point of view
	changed := func(key string) []domain.Activity {
		var out []domain.Activity
		for _, ac := range f.issue(key).Activities {
			if ac.Action == "link_changed" {
				out = append(out, ac)
			}
		}
		return out
	}
	if ac := changed(b.Key); len(ac) != 1 || ac[0].Field != "blocked_by" || ac[0].OldValue != "relates" || ac[0].NewValue != a.Key {
		t.Fatalf("B history = %+v", ac)
	}
	if ac := changed(a.Key); len(ac) != 1 || ac[0].Field != "blocks" || ac[0].OldValue != "relates" || ac[0].NewValue != b.Key {
		t.Fatalf("A history = %+v", ac)
	}

	// turned around from A's side: A is blocked by B
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": a.Key, "type": "blocked_by"}, 200, &got)
	if got.SourceKey != b.Key || got.TargetKey != a.Key || got.Type != "blocks" {
		t.Fatalf("reversed = %+v", got)
	}
	if ac := changed(a.Key); len(ac) != 2 || ac[0].Field != "blocked_by" || ac[0].OldValue != "blocks" {
		t.Fatalf("A history after reversing = %+v", ac) // newest first
	}
	// the same type again changes nothing (no history entry)
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": a.Key, "type": "blocked_by"}, 200, nil)
	if n := len(changed(a.Key)); n != 2 {
		t.Fatalf("no-op wrote history: %d entries", n)
	}

	// a link that would exist twice is refused
	var l2 domain.IssueLink
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": b.Key, "type": "relates"}, 201, &l2)
	code, data := f.member.do("PATCH", "/api/links/"+itoa(l2.ID), map[string]any{"issue_key": a.Key, "type": "blocked_by"})
	if code != 409 || errCode(data) != "link_exists" {
		t.Fatalf("duplicate: %d %s", code, data)
	}

	// validation and rights
	for _, tc := range []struct {
		name string
		c    *client
		body map[string]any
		want int
	}{
		{"not one of its issues", f.member, map[string]any{"issue_key": c.Key, "type": "relates"}, 400},
		{"bad type", f.member, map[string]any{"issue_key": a.Key, "type": "parent"}, 400},
		{"viewer", f.viewer, map[string]any{"issue_key": a.Key, "type": "duplicates"}, 403},
		{"outsider", f.outsider, map[string]any{"issue_key": a.Key, "type": "duplicates"}, 404},
	} {
		if code, data := tc.c.do("PATCH", "/api/links/"+itoa(l.ID), tc.body); code != tc.want {
			t.Errorf("%s: %d %s", tc.name, code, data)
		}
	}
	f.member.must("PATCH", "/api/links/999999", map[string]any{"issue_key": a.Key, "type": "relates"}, 404, nil)
	for name, body := range map[string]any{"no body": nil, "no issue_key": map[string]any{"type": "relates"}, "not an object": []int{1}} {
		if code, data := f.member.do("PATCH", "/api/links/"+itoa(l.ID), body); code != 400 {
			t.Errorf("%s: %d %s", name, code, data)
		}
	}
}

// The aliases of the other side (duplicated_by …) store the link the right way round, and only a real
// change touches both issues.
func TestLinksChangeTypeAliasesAndUpdatedAt(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	b := f.createIssue(f.member, map[string]any{"title": "B"})
	var l domain.IssueLink
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": b.Key, "type": "relates"}, 201, &l)
	const old = "2000-01-01T00:00:00Z"
	age := func() {
		t.Helper()
		if _, err := f.app.db.Exec(`UPDATE issues SET updated_at = ? WHERE id IN (?, ?)`, old, a.ID, b.ID); err != nil {
			t.Fatal(err)
		}
	}
	touched := func() (bool, bool) { return f.issue(a.Key).UpdatedAt != old, f.issue(b.Key).UpdatedAt != old }

	age()
	var got domain.IssueLink
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": a.Key, "type": "duplicated_by"}, 200, &got)
	if got.Type != "duplicates" || got.SourceKey != b.Key || got.TargetKey != a.Key {
		t.Fatalf("duplicated_by = %+v", got)
	}
	if ta, tb := touched(); !ta || !tb {
		t.Fatalf("updated_at after a change: A %v, B %v", ta, tb)
	}
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": b.Key, "type": "is_blocked_by"}, 200, &got)
	if got.Type != "blocks" || got.SourceKey != a.Key || got.TargetKey != b.Key {
		t.Fatalf("is_blocked_by = %+v", got)
	}

	age()
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": a.Key, "type": "blocks"}, 200, nil)
	if ta, tb := touched(); ta || tb {
		t.Fatalf("updated_at after no change: A %v, B %v", ta, tb)
	}

	// removing it afterwards records the stored direction: A blocks B
	f.member.must("DELETE", "/api/links/"+itoa(l.ID), nil, 200, nil)
	removed := func(key string) string {
		for _, ac := range f.issue(key).Activities {
			if ac.Action == "link_removed" {
				return ac.Field
			}
		}
		return ""
	}
	if ra, rb := removed(a.Key), removed(b.Key); ra != "blocks" || rb != "blocked_by" {
		t.Fatalf("link_removed: A %q, B %q", ra, rb)
	}
}

func TestLinksChangeTypeAcrossProjects(t *testing.T) {
	f := newFixture(t)
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	web := f.createIssue(f.member, map[string]any{"title": "Website bug"})
	var ops domain.IssueSummary
	f.admin.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "Server upgrade"}, 201, &ops)
	var l domain.IssueLink
	f.admin.must("POST", "/api/issues/"+web.Key+"/links", map[string]any{"target_key": ops.Key, "type": "relates"}, 201, &l)

	// mia edits WEB but cannot see OPS: the link to the hidden issue stays as it is
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": web.Key, "type": "blocked_by"}, 403, nil)
	// as an OPS viewer she reads the other end: she may change it from WEB, not from OPS
	f.admin.must("PUT", "/api/projects/OPS/members/"+itoa(f.uid["mia"]), map[string]any{"role": "viewer"}, 200, nil)
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": ops.Key, "type": "blocks"}, 403, nil)

	var webProject, opsProject struct {
		Project domain.Project `json:"project"`
	}
	f.admin.must("GET", "/api/projects/WEB", nil, 200, &webProject)
	f.admin.must("GET", "/api/projects/OPS", nil, 200, &opsProject)
	webCh, opsCh := f.app.hub.Subscribe(webProject.Project.ID), f.app.hub.Subscribe(opsProject.Project.ID)
	defer f.app.hub.Unsubscribe(webProject.Project.ID, webCh)
	defer f.app.hub.Unsubscribe(opsProject.Project.ID, opsCh)

	var got domain.IssueLink
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": web.Key, "type": "blocked_by"}, 200, &got)
	if got.SourceKey != ops.Key || got.TargetKey != web.Key || got.Type != "blocks" ||
		got.Foreign == nil || got.Foreign.Key != ops.Key || got.Foreign.Title != "Server upgrade" || got.Foreign.Hidden {
		t.Fatalf("changed = %+v foreign %+v", got, got.Foreign)
	}
	for _, c := range []struct {
		ch  chan realtime.Event
		key string
	}{{webCh, web.Key}, {opsCh, ops.Key}} {
		timeout := time.After(3 * time.Second)
	wait:
		for {
			select {
			case e := <-c.ch:
				if e.Type == realtime.TypeIssue && e.IssueKey == c.key {
					break wait
				}
			case <-timeout:
				t.Fatalf("no issue event for %q", c.key)
			}
		}
	}
	var opsHistory []domain.Activity
	for _, ac := range f.issue(ops.Key).Activities {
		if ac.Action == "link_changed" {
			opsHistory = append(opsHistory, ac)
		}
	}
	if len(opsHistory) != 1 || opsHistory[0].Field != "blocks" || opsHistory[0].OldValue != "relates" || opsHistory[0].NewValue != web.Key {
		t.Fatalf("OPS history = %+v", opsHistory)
	}
}

func TestLinksChangeTypeInMCPHistory(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	b := f.createIssue(f.member, map[string]any{"title": "B"})
	var l domain.IssueLink
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": b.Key, "type": "relates"}, 201, &l)
	var got domain.IssueLink
	f.member.must("PATCH", "/api/links/"+itoa(l.ID), map[string]any{"issue_key": a.Key, "type": "blocks"}, 200, &got)
	if got.CreatedAt != l.CreatedAt || got.Type != "blocks" {
		t.Fatalf("answer = %+v", got)
	}
	var gi struct {
		History []string `json:"recent_history"`
	}
	f.mcpFor(f.member).ok("get_issue", map[string]any{"issue_key": a.Key}, &gi)
	want := " link_changed " + b.Key + ": relates → blocks"
	if len(gi.History) == 0 || !strings.HasSuffix(gi.History[0], want) {
		t.Fatalf("history = %q, want a line ending in %q", gi.History, want)
	}
}

func TestLinksChangeTypeRelates(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	b := f.createIssue(f.member, map[string]any{"title": "B"})
	var rel, blk domain.IssueLink
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": b.Key, "type": "relates"}, 201, &rel)
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": b.Key, "type": "blocks"}, 201, &blk)
	historyLen := func() int { return len(f.issue(a.Key).Activities) }
	before := historyLen()

	// "relates" from the other side is what it is already: no change, no history
	var got domain.IssueLink
	f.member.must("PATCH", "/api/links/"+itoa(rel.ID), map[string]any{"issue_key": b.Key, "type": "relates"}, 200, &got)
	if got.SourceKey != a.Key || got.TargetKey != b.Key || got.Type != "relates" {
		t.Fatalf("no-op answer = %+v", got)
	}
	// B → A relates would be the same pair the other way round: refused, the link stays "blocks"
	code, data := f.member.do("PATCH", "/api/links/"+itoa(blk.ID), map[string]any{"issue_key": b.Key, "type": "relates"})
	if code != 409 || errCode(data) != "link_exists" {
		t.Fatalf("reversed relates: %d %s", code, data)
	}
	for _, l := range f.links() {
		if l.ID == blk.ID && (l.Type != "blocks" || l.SourceID != a.ID) {
			t.Fatalf("refused change was stored: %+v", l)
		}
	}
	if n := historyLen(); n != before {
		t.Fatalf("history grew from %d to %d", before, n)
	}
}
