package app

import (
	"testing"

	"kanban/internal/domain"
)

func (f *fixture) projectTypes(key string) []domain.IssueType {
	f.t.Helper()
	var pd struct {
		Types []domain.IssueType `json:"issue_types"`
	}
	f.admin.must("GET", "/api/projects/"+key, nil, 200, &pd)
	return pd.Types
}

func TestIssueTypesDefaultsAndCRUD(t *testing.T) {
	f := newFixture(t) // setup language: en
	types := f.projectTypes("WEB")
	if len(types) != 3 || types[0].Name != "Task" || !types[0].IsDefault || types[1].Name != "Bug" || types[1].Icon != "bug" || types[2].Name != "Story" {
		t.Fatalf("default types = %+v", types)
	}
	task, bug := types[0], types[1]

	// New issues get the default type; an explicit type wins.
	is := f.createIssue(f.member, map[string]any{"title": "a"})
	if is.TypeID == nil || *is.TypeID != task.ID {
		t.Fatalf("default type = %v", is.TypeID)
	}
	if n := f.createIssue(f.member, map[string]any{"title": "n", "type_id": nil}); n.TypeID != nil {
		t.Fatalf("explicit null got type %v", *n.TypeID)
	}
	b := f.createIssue(f.member, map[string]any{"title": "b", "type_id": bug.ID})
	if b.TypeID == nil || *b.TypeID != bug.ID {
		t.Fatalf("explicit type = %v", b.TypeID)
	}

	// Change the type (logged), clear it.
	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"type_id": bug.ID}, 200, &d)
	logged := false
	for _, a := range d.Activities {
		if a.Field == "type" && a.OldValue == "Task" && a.NewValue == "Bug" {
			logged = true
		}
	}
	if !logged {
		t.Fatalf("missing type activity: %+v", d.Activities)
	}
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"type_id": nil}, 200, &d)
	if d.TypeID != nil {
		t.Fatal("type not cleared")
	}

	// Configuration is for owners; members and viewers read only.
	f.member.must("POST", "/api/projects/WEB/issue-types", map[string]any{"name": "Epic"}, 403, nil)
	f.viewer.must("PATCH", "/api/issue-types/"+itoa(bug.ID), map[string]any{"name": "x"}, 403, nil)
	f.outsider.must("PATCH", "/api/issue-types/"+itoa(bug.ID), map[string]any{"name": "x"}, 404, nil)
	var epic domain.IssueType
	f.owner.must("POST", "/api/projects/WEB/issue-types", map[string]any{"name": " Epic "}, 201, &epic)
	if epic.Name != "Epic" || epic.Icon != "epic" || epic.Position != 3 || epic.IsDefault {
		t.Fatalf("epic = %+v", epic)
	}
	if code, data := f.owner.do("POST", "/api/projects/WEB/issue-types", map[string]any{"name": "bug"}); code != 409 || errCode(data) != "type_exists" {
		t.Fatalf("duplicate: %d %s", code, data)
	}
	for _, body := range []map[string]any{{"name": ""}, {"name": "x", "icon": "rocket"}, {"name": "y", "color": "mauve"}} {
		if code, _ := f.owner.do("POST", "/api/projects/WEB/issue-types", body); code != 400 {
			t.Fatalf("%v accepted: %d", body, code)
		}
	}

	// Default moves; the old default cannot simply be unset.
	f.owner.must("PATCH", "/api/issue-types/"+itoa(epic.ID), map[string]any{"is_default": true, "icon": "feature", "color": "teal", "name": "Feature"}, 200, nil)
	types = f.projectTypes("WEB")
	if types[0].IsDefault || !types[3].IsDefault || types[3].Name != "Feature" || types[3].Icon != "feature" {
		t.Fatalf("after default change = %+v", types)
	}
	if code, _ := f.owner.do("PATCH", "/api/issue-types/"+itoa(epic.ID), map[string]any{"is_default": false}); code != 400 {
		t.Fatalf("unset default: %d", code)
	}
	if c := f.createIssue(f.member, map[string]any{"title": "c"}); c.TypeID == nil || *c.TypeID != epic.ID {
		t.Fatalf("new default not used: %v", c.TypeID)
	}

	// Types of another project are rejected.
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	foreign := f.projectTypes("OPS")[0]
	if code, _ := f.member.do("PATCH", "/api/issues/"+is.Key, map[string]any{"type_id": foreign.ID}); code != 400 {
		t.Fatalf("foreign type: %d", code)
	}

	// Deleting the default type: its issues keep no type, another type becomes the default.
	f.owner.must("DELETE", "/api/issue-types/"+itoa(epic.ID), nil, 200, nil)
	types = f.projectTypes("WEB")
	if len(types) != 3 || !types[0].IsDefault {
		t.Fatalf("after delete = %+v", types)
	}
	for _, i := range f.listIssues("") {
		if i.Title == "c" && i.TypeID != nil {
			t.Fatalf("issue kept a deleted type: %v", *i.TypeID)
		}
	}

	// Clones keep the type.
	var c domain.IssueSummary
	f.member.must("POST", "/api/issues/"+b.Key+"/clone", nil, 201, &c)
	if c.TypeID == nil || *c.TypeID != bug.ID {
		t.Fatalf("clone type = %v", c.TypeID)
	}
}

func TestMCPIssueTypes(t *testing.T) {
	f := newFixture(t)
	m := f.mcpFor(f.member)
	type out struct{ Key, Type string }
	var cr struct{ Created out }
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "A"}, &cr)
	if cr.Created.Type != "Task" {
		t.Fatalf("default type = %q", cr.Created.Type)
	}
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "B", "type": "bug"}, &cr)
	if cr.Created.Type != "Bug" {
		t.Fatalf("type = %q", cr.Created.Type)
	}
	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "C", "type": "Saga"}, "unknown type")
	var up struct{ Updated out }
	m.ok("update_issue", map[string]any{"issue_key": "WEB-1", "type": "Story"}, &up)
	if up.Updated.Type != "Story" {
		t.Fatalf("updated type = %q", up.Updated.Type)
	}
	var list struct{ Issues []out }
	m.ok("list_issues", map[string]any{"project_key": "WEB", "type": "Bug"}, &list)
	if len(list.Issues) != 1 || list.Issues[0].Key != "WEB-2" {
		t.Fatalf("type filter = %+v", list.Issues)
	}
	var proj struct {
		IssueTypes []struct{ Name, Icon string } `json:"issue_types"`
	}
	m.ok("get_project", map[string]any{"project_key": "WEB"}, &proj)
	if len(proj.IssueTypes) != 3 || proj.IssueTypes[1].Icon != "bug" {
		t.Fatalf("get_project types = %+v", proj.IssueTypes)
	}
}
