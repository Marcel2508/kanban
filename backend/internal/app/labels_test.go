package app

import (
	"slices"
	"testing"

	"kanban/internal/domain"
)

func (f *fixture) projectLabels(key string) []domain.Label {
	f.t.Helper()
	var pd struct {
		Labels []domain.Label `json:"labels"`
	}
	f.admin.must("GET", "/api/projects/"+key, nil, 200, &pd)
	return pd.Labels
}

func TestLabelsCRUD(t *testing.T) {
	f := newFixture(t)
	var bug, ui domain.Label
	f.member.must("POST", "/api/projects/WEB/labels", map[string]any{"name": "  Bug  ", "color": "red"}, 201, &bug)
	if bug.Name != "Bug" || bug.Color != "red" {
		t.Fatalf("bug = %+v", bug)
	}
	// No colour: the next one from the palette.
	f.member.must("POST", "/api/projects/WEB/labels", map[string]any{"name": "ui"}, 201, &ui)
	if ui.Color == "" {
		t.Fatal("no default colour")
	}
	// Names are unique per project, case-insensitively.
	if code, data := f.member.do("POST", "/api/projects/WEB/labels", map[string]any{"name": "BUG"}); code != 409 || errCode(data) != "label_exists" {
		t.Fatalf("duplicate: %d %s", code, data)
	}
	for _, body := range []map[string]any{{"name": ""}, {"name": "x", "color": "chartreuse"}, {"name": "0123456789012345678901234567890123456789x"}} {
		if code, _ := f.member.do("POST", "/api/projects/WEB/labels", body); code != 400 {
			t.Fatalf("%v accepted: %d", body, code)
		}
	}
	if got := f.projectLabels("WEB"); len(got) != 2 || got[0].Name != "Bug" || got[1].Name != "ui" {
		t.Fatalf("labels = %+v", got)
	}

	f.member.must("PATCH", "/api/labels/"+itoa(ui.ID), map[string]any{"name": "Frontend", "color": "teal"}, 200, &ui)
	if ui.Name != "Frontend" || ui.Color != "teal" {
		t.Fatalf("updated = %+v", ui)
	}
	if code, _ := f.member.do("PATCH", "/api/labels/"+itoa(ui.ID), map[string]any{"name": "bug"}); code != 409 {
		t.Fatalf("rename onto existing: %d", code)
	}

	// Permissions: viewers read only, outsiders see nothing, deleting is for owners.
	f.viewer.must("POST", "/api/projects/WEB/labels", map[string]any{"name": "v"}, 403, nil)
	f.viewer.must("PATCH", "/api/labels/"+itoa(bug.ID), map[string]any{"name": "v"}, 403, nil)
	f.outsider.must("PATCH", "/api/labels/"+itoa(bug.ID), map[string]any{"name": "v"}, 404, nil)
	f.member.must("DELETE", "/api/labels/"+itoa(bug.ID), nil, 403, nil)

	is := f.createIssue(f.member, map[string]any{"title": "x", "label_ids": []int64{bug.ID, ui.ID, bug.ID}})
	if !slices.Equal(is.LabelIDs, []int64{bug.ID, ui.ID}) {
		t.Fatalf("issue labels = %v", is.LabelIDs)
	}
	f.owner.must("DELETE", "/api/labels/"+itoa(bug.ID), nil, 200, nil)
	if got := f.issue(is.Key).LabelIDs; !slices.Equal(got, []int64{ui.ID}) {
		t.Fatalf("after delete = %v", got)
	}
}

func TestIssueLabels(t *testing.T) {
	f := newFixture(t)
	var bug, ui domain.Label
	f.member.must("POST", "/api/projects/WEB/labels", map[string]any{"name": "Bug"}, 201, &bug)
	f.member.must("POST", "/api/projects/WEB/labels", map[string]any{"name": "UI"}, 201, &ui)
	is := f.createIssue(f.member, map[string]any{"title": "x"})
	if is.LabelIDs == nil || len(is.LabelIDs) != 0 {
		t.Fatalf("new issue labels = %#v (want empty list)", is.LabelIDs)
	}

	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"label_ids": []int64{ui.ID, bug.ID}}, 200, &d)
	if !slices.Equal(d.LabelIDs, []int64{bug.ID, ui.ID}) {
		t.Fatalf("labels = %v", d.LabelIDs)
	}
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"label_ids": []int64{ui.ID}}, 200, &d)
	logged := false
	for _, a := range d.Activities {
		if a.Field == "labels" && a.OldValue == "Bug, UI" && a.NewValue == "UI" {
			logged = true
		}
	}
	if !logged {
		t.Fatalf("missing labels activity: %+v", d.Activities)
	}
	// The list shows them too, and an unchanged set writes no history.
	n := len(d.Activities)
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"label_ids": []int64{ui.ID}}, 200, &d)
	if len(d.Activities) != n {
		t.Fatal("no-op label update was logged")
	}
	for _, i := range f.listIssues("") {
		if i.Key == is.Key && !slices.Equal(i.LabelIDs, []int64{ui.ID}) {
			t.Fatalf("list labels = %v", i.LabelIDs)
		}
	}

	// Labels of another project are rejected.
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	var foreign domain.Label
	f.admin.must("POST", "/api/projects/OPS/labels", map[string]any{"name": "Bug"}, 201, &foreign)
	if code, _ := f.member.do("PATCH", "/api/issues/"+is.Key, map[string]any{"label_ids": []int64{foreign.ID}}); code != 400 {
		t.Fatalf("foreign label: %d", code)
	}
	if code, _ := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "y", "label_ids": []int64{foreign.ID}}); code != 400 {
		t.Fatalf("create with foreign label: %d", code)
	}
	f.viewer.must("PATCH", "/api/issues/"+is.Key, map[string]any{"label_ids": []int64{}}, 403, nil)

	// Clearing and cloning.
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"label_ids": []int64{bug.ID, ui.ID}}, 200, nil)
	var c domain.IssueSummary
	f.member.must("POST", "/api/issues/"+is.Key+"/clone", nil, 201, &c)
	if !slices.Equal(c.LabelIDs, []int64{bug.ID, ui.ID}) {
		t.Fatalf("clone labels = %v", c.LabelIDs)
	}
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"label_ids": []int64{}}, 200, &d)
	if len(d.LabelIDs) != 0 {
		t.Fatalf("cleared = %v", d.LabelIDs)
	}
}

func TestMCPLabels(t *testing.T) {
	f := newFixture(t)
	m := f.mcpFor(f.member)
	type out struct {
		Key    string
		Labels []string
	}
	var cr struct{ Created out }
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "A", "labels": []string{"Bug", "UI"}}, &cr)
	if !slices.Equal(cr.Created.Labels, []string{"Bug", "UI"}) {
		t.Fatalf("created labels = %v", cr.Created.Labels)
	}
	if got := f.projectLabels("WEB"); len(got) != 2 {
		t.Fatalf("labels were not created: %+v", got)
	}
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "B", "labels": "bug"}, &cr)
	if got := f.projectLabels("WEB"); len(got) != 2 || !slices.Equal(cr.Created.Labels, []string{"Bug"}) {
		t.Fatalf("existing label not reused: %+v / %v", got, cr.Created.Labels)
	}
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "C"}, nil)

	var list struct{ Issues []out }
	m.ok("list_issues", map[string]any{"project_key": "WEB", "label": "ui"}, &list)
	if len(list.Issues) != 1 || list.Issues[0].Key != "WEB-1" {
		t.Fatalf("label filter = %+v", list.Issues)
	}
	m.ok("list_issues", map[string]any{"project_key": "WEB", "label": "none"}, &list)
	if len(list.Issues) != 1 || list.Issues[0].Key != "WEB-3" {
		t.Fatalf("no-label filter = %+v", list.Issues)
	}
	m.fails("list_issues", map[string]any{"project_key": "WEB", "label": "nope"}, "unknown label")

	var up struct{ Updated out }
	m.ok("update_issue", map[string]any{"issue_key": "WEB-1", "labels": []string{}}, &up)
	if len(up.Updated.Labels) != 0 || len(f.issue("WEB-1").LabelIDs) != 0 {
		t.Fatalf("labels not cleared: %v", up.Updated.Labels)
	}
	m.fails("update_issue", map[string]any{"issue_key": "WEB-1", "labels": []any{1}}, "list of strings")

	// Label names that look like ids are names: "<id of Bug>" creates a new label of that name.
	bugID := itoa(f.projectLabels("WEB")[0].ID)
	m.ok("update_issue", map[string]any{"issue_key": "WEB-1", "labels": []string{bugID}}, &up)
	if !slices.Equal(up.Updated.Labels, []string{bugID}) || len(f.projectLabels("WEB")) != 3 {
		t.Fatalf("numeric label name resolved as id: %v", up.Updated.Labels)
	}
	m.ok("list_issues", map[string]any{"project_key": "WEB", "label": bugID}, &list)
	if len(list.Issues) != 1 || list.Issues[0].Key != "WEB-1" {
		t.Fatalf("filter by numeric label name = %+v", list.Issues)
	}
	f.mcpFor(f.owner).ok("delete_label", map[string]any{"project_key": "WEB", "label": bugID}, nil)
	if ls := f.projectLabels("WEB"); len(ls) != 2 || ls[0].Name != "Bug" {
		t.Fatalf("delete_label by numeric name removed the wrong label: %+v", ls)
	}

	var proj struct {
		Labels []struct{ Name, Color string }
	}
	m.ok("get_project", map[string]any{"project_key": "WEB"}, &proj)
	if len(proj.Labels) != 2 || proj.Labels[0].Name != "Bug" || proj.Labels[0].Color == "" {
		t.Fatalf("get_project labels = %+v", proj.Labels)
	}
}

func TestMCPManageLabelsAndTypes(t *testing.T) {
	f := newFixture(t)
	m := f.mcpFor(f.member)
	type lv struct{ Name, Color string }
	var cl struct{ Created lv }
	m.ok("create_label", map[string]any{"project_key": "WEB", "name": "Backend", "color": "teal"}, &cl)
	if cl.Created.Name != "Backend" || cl.Created.Color != "teal" {
		t.Fatalf("created = %+v", cl.Created)
	}
	m.fails("create_label", map[string]any{"project_key": "WEB", "name": "backend"}, "already exists")
	var ul struct{ Updated lv }
	m.ok("update_label", map[string]any{"project_key": "WEB", "label": "backend", "name": "API", "color": "red"}, &ul)
	if ul.Updated.Name != "API" || ul.Updated.Color != "red" {
		t.Fatalf("updated = %+v", ul.Updated)
	}
	m.fails("update_label", map[string]any{"project_key": "WEB", "label": "Nope", "name": "x"}, "unknown label")
	m.fails("delete_label", map[string]any{"project_key": "WEB", "label": "API"}, "forbidden") // owners only
	m.fails("create_issue_type", map[string]any{"project_key": "WEB", "name": "Epic"}, "forbidden")

	o := f.mcpFor(f.owner)
	o.ok("delete_label", map[string]any{"project_key": "WEB", "label": "API"}, nil)
	if got := f.projectLabels("WEB"); len(got) != 0 {
		t.Fatalf("label not deleted: %+v", got)
	}
	type tv struct {
		Name, Icon, Color string
		IsDefault         bool `json:"is_default"`
	}
	var ct struct{ Created tv }
	o.ok("create_issue_type", map[string]any{"project_key": "WEB", "name": "Epic"}, &ct)
	if ct.Created.Icon != "epic" || ct.Created.Color != "purple" || ct.Created.IsDefault {
		t.Fatalf("created type = %+v", ct.Created)
	}
	var ut struct{ Updated tv }
	o.ok("update_issue_type", map[string]any{"project_key": "WEB", "type": "epic", "name": "Initiative", "icon": "feature", "is_default": true}, &ut)
	if ut.Updated.Name != "Initiative" || ut.Updated.Icon != "feature" || !ut.Updated.IsDefault {
		t.Fatalf("updated type = %+v", ut.Updated)
	}
	o.fails("update_issue_type", map[string]any{"project_key": "WEB", "type": "Bug"}, "nothing to update")
	o.ok("delete_issue_type", map[string]any{"project_key": "WEB", "type": "Initiative"}, nil)
	types := f.projectTypes("WEB")
	if len(types) != 3 || !types[0].IsDefault {
		t.Fatalf("after delete = %+v", types)
	}
}
