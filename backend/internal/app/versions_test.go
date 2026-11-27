package app

import (
	"kanban/internal/domain"
	"testing"
)

type versionData struct {
	Versions []*domain.Version `json:"versions"`
}

func TestVersions(t *testing.T) {
	f := newFixture(t)

	var v1, v2 domain.Version
	f.member.must("POST", "/api/projects/WEB/versions", map[string]any{"name": "  1.0   beta ", "release_date": "2030-03-01", "description": " first "}, 201, &v1)
	if v1.Name != "1.0 beta" || v1.Description != "first" || v1.ReleaseDate == nil || v1.Released {
		t.Fatalf("created = %+v", v1)
	}
	f.member.must("POST", "/api/projects/WEB/versions", map[string]any{"name": "2.0"}, 201, &v2)
	code, data := f.member.do("POST", "/api/projects/WEB/versions", map[string]any{"name": "2.0"})
	if code != 409 || errCode(data) != "version_exists" {
		t.Fatalf("duplicate: %d %s", code, data)
	}
	for _, body := range []map[string]any{{"name": " "}, {"name": "x", "release_date": "soon"}} {
		if code, _ := f.member.do("POST", "/api/projects/WEB/versions", body); code != 400 {
			t.Errorf("create %v: %d", body, code)
		}
	}
	if code, _ := f.viewer.do("POST", "/api/projects/WEB/versions", map[string]any{"name": "3.0"}); code != 403 {
		t.Fatalf("viewer creates version: %d", code)
	}
	if code, _ := f.outsider.do("PATCH", "/api/versions/"+itoa(v1.ID), map[string]any{"released": true}); code != 404 {
		t.Fatalf("outsider updates version: %d", code)
	}

	var vd versionData
	f.member.must("GET", "/api/projects/WEB", nil, 200, &vd)
	if len(vd.Versions) != 2 || vd.Versions[0].ID != v1.ID {
		t.Fatalf("project versions = %+v", vd.Versions)
	}

	// Update: partial, release, rename conflict.
	var up domain.Version
	f.member.must("PATCH", "/api/versions/"+itoa(v1.ID), map[string]any{"released": true, "release_date": nil}, 200, &up)
	if !up.Released || up.ReleaseDate != nil || up.Name != "1.0 beta" {
		t.Fatalf("updated = %+v", up)
	}
	if code, _ := f.member.do("PATCH", "/api/versions/"+itoa(v1.ID), map[string]any{"name": "2.0"}); code != 409 {
		t.Fatalf("rename to existing: %d", code)
	}
	if code, _ := f.member.do("PATCH", "/api/versions/"+itoa(v1.ID), map[string]any{"released": "yes"}); code != 400 {
		t.Fatalf("released non-bool: %d", code)
	}
	// Released versions sort after unreleased ones.
	f.member.must("GET", "/api/projects/WEB", nil, 200, &vd)
	if vd.Versions[0].ID != v2.ID {
		t.Fatalf("order = %+v", vd.Versions)
	}

	// Issues reference versions of their own project only.
	is := f.createIssue(f.member, map[string]any{"title": "x", "version_id": v2.ID})
	if is.VersionID == nil || *is.VersionID != v2.ID {
		t.Fatalf("issue version = %v", is.VersionID)
	}
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, nil)
	var foreign domain.Version
	f.admin.must("POST", "/api/projects/OPS/versions", map[string]any{"name": "9"}, 201, &foreign)
	if code, _ := f.member.do("PATCH", "/api/issues/"+is.Key, map[string]any{"version_id": foreign.ID}); code != 400 {
		t.Fatalf("foreign version: %d", code)
	}
	if code, _ := f.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "y", "version_id": foreign.ID}); code != 400 {
		t.Fatalf("create with foreign version: %d", code)
	}
	var d domain.IssueDetail
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"version_id": v1.ID}, 200, &d)
	var logged bool
	for _, a := range d.Activities {
		if a.Field == "version" && a.OldValue == "2.0" && a.NewValue == "1.0 beta" {
			logged = true
		}
	}
	if !logged {
		t.Fatalf("version activity missing: %+v", d.Activities)
	}

	// Delete: owner only; issues lose the version.
	if code, _ := f.member.do("DELETE", "/api/versions/"+itoa(v1.ID), nil); code != 403 {
		t.Fatalf("member deletes version: %d", code)
	}
	f.owner.must("DELETE", "/api/versions/"+itoa(v1.ID), nil, 200, nil)
	if d := f.issue(is.Key); d.VersionID != nil {
		t.Fatalf("version_id after delete = %v", *d.VersionID)
	}
}

func TestMCPVersions(t *testing.T) {
	f := newFixture(t)
	m := f.mcpFor(f.member)

	m.ok("create_version", map[string]any{"project_key": "WEB", "name": "1.4.0", "release_date": "2030-06-01"}, nil)
	m.fails("create_version", map[string]any{"project_key": "WEB", "name": "1.4.0"}, "already exists")

	var proj struct {
		Versions []struct {
			Name     string `json:"name"`
			Released bool   `json:"released"`
		} `json:"versions"`
	}
	m.ok("get_project", map[string]any{"project_key": "WEB"}, &proj)
	if len(proj.Versions) != 1 || proj.Versions[0].Name != "1.4.0" {
		t.Fatalf("get_project versions = %+v", proj.Versions)
	}

	var cr struct {
		Created struct {
			Key     string  `json:"key"`
			Version *string `json:"version"`
		} `json:"created"`
	}
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "with version", "version": "1.4.0"}, &cr)
	if cr.Created.Version == nil || *cr.Created.Version != "1.4.0" {
		t.Fatalf("created = %+v", cr.Created)
	}
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "without"}, nil)
	m.fails("create_issue", map[string]any{"project_key": "WEB", "title": "x", "version": "9.9"}, "unknown version")

	list := func(v string) int {
		var l struct{ Total int }
		m.ok("list_issues", map[string]any{"project_key": "WEB", "version": v}, &l)
		return l.Total
	}
	if list("1.4.0") != 1 || list("none") != 1 {
		t.Fatalf("version filter: %d / %d", list("1.4.0"), list("none"))
	}

	m.ok("update_issue", map[string]any{"issue_key": "WEB-1", "version": nil}, nil)
	if d := f.issue("WEB-1"); d.VersionID != nil {
		t.Fatal("version not cleared")
	}

	m.ok("update_version", map[string]any{"project_key": "WEB", "version": "1.4.0", "released": true, "name": "1.4.1"}, nil)
	m.ok("get_project", map[string]any{"project_key": "WEB"}, &proj)
	if !proj.Versions[0].Released || proj.Versions[0].Name != "1.4.1" {
		t.Fatalf("after update_version = %+v", proj.Versions)
	}
	m.fails("update_version", map[string]any{"project_key": "WEB", "version": "1.4.1"}, "nothing to update")
}
