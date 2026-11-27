package app

import (
	"kanban/internal/domain"
	"testing"
)

// TestRoleMatrix checks every endpoint family against each project role.
func TestRoleMatrix(t *testing.T) {
	type step struct {
		name   string
		method string
		path   func(r *roleRes) string
		body   any
		upload bool
		want   [5]int // owner, member, viewer, outsider, admin
	}
	steps := []step{
		{"get project", "GET", lit("/api/projects/WEB"), nil, false, [5]int{200, 200, 200, 404, 200}},
		{"list issues", "GET", lit("/api/projects/WEB/issues"), nil, false, [5]int{200, 200, 200, 404, 200}},
		{"get issue", "GET", lit("/api/issues/WEB-1"), nil, false, [5]int{200, 200, 200, 404, 200}},
		{"update project", "PATCH", lit("/api/projects/WEB"), map[string]any{"description": "d"}, false, [5]int{200, 403, 403, 404, 200}},
		{"create lane", "POST", lit("/api/projects/WEB/lanes"), map[string]any{"name": "New"}, false, [5]int{201, 403, 403, 404, 201}},
		{"update lane", "PATCH", func(r *roleRes) string { return "/api/lanes/" + itoa(r.extraLane) }, map[string]any{"wip_limit": 2}, false, [5]int{200, 403, 403, 404, 200}},
		{"order lanes", "PUT", lit("/api/projects/WEB/lanes/order"), map[string]any{"ids": []int64{}}, false, [5]int{200, 403, 403, 404, 200}},
		{"set member", "PUT", func(r *roleRes) string { return "/api/projects/WEB/members/" + itoa(r.f.uid["otto"]) }, map[string]any{"role": "viewer"}, false, [5]int{200, 403, 403, 404, 200}},
		{"create sprint", "POST", lit("/api/projects/WEB/sprints"), map[string]any{}, false, [5]int{201, 201, 403, 404, 201}},
		{"update sprint", "PATCH", func(r *roleRes) string { return "/api/sprints/" + itoa(r.sprint) }, map[string]any{"goal": "g"}, false, [5]int{200, 200, 403, 404, 200}},
		{"create issue", "POST", lit("/api/projects/WEB/issues"), map[string]any{"title": "t"}, false, [5]int{201, 201, 403, 404, 201}},
		{"update issue", "PATCH", lit("/api/issues/WEB-1"), map[string]any{"priority": "high"}, false, [5]int{200, 200, 403, 404, 200}},
		{"move issue", "POST", lit("/api/issues/WEB-1/move"), map[string]any{}, false, [5]int{200, 200, 403, 404, 200}},
		{"comment", "POST", lit("/api/issues/WEB-1/comments"), map[string]any{"body": "hi"}, false, [5]int{201, 201, 403, 404, 201}},
		{"edit foreign comment", "PATCH", func(r *roleRes) string { return "/api/comments/" + itoa(r.comment) }, map[string]any{"body": "x"}, false, [5]int{403, 403, 403, 404, 200}},
		{"delete foreign comment", "DELETE", func(r *roleRes) string { return "/api/comments/" + itoa(r.comment) }, nil, false, [5]int{200, 403, 403, 404, 200}},
		{"upload", "POST", lit("/api/issues/WEB-1/attachments"), nil, true, [5]int{201, 201, 403, 404, 201}},
		{"download", "GET", func(r *roleRes) string { return "/api/attachments/" + itoa(r.attachment) }, nil, false, [5]int{200, 200, 200, 404, 200}},
		{"delete foreign attachment", "DELETE", func(r *roleRes) string { return "/api/attachments/" + itoa(r.attachment) }, nil, false, [5]int{200, 403, 403, 404, 200}},
		{"watch", "POST", lit("/api/issues/WEB-1/watch"), map[string]any{}, false, [5]int{200, 200, 200, 404, 200}},
		{"delete lane", "DELETE", func(r *roleRes) string { return "/api/lanes/" + itoa(r.extraLane) }, nil, false, [5]int{200, 403, 403, 404, 200}},
		{"delete sprint", "DELETE", func(r *roleRes) string { return "/api/sprints/" + itoa(r.sprint) }, nil, false, [5]int{200, 200, 403, 404, 200}},
		{"delete issue", "DELETE", lit("/api/issues/WEB-1"), nil, false, [5]int{200, 200, 403, 404, 200}},
		{"create project", "POST", lit("/api/projects"), map[string]any{"key": "NEW", "name": "New"}, false, [5]int{403, 403, 403, 403, 201}},
		{"smtp status", "GET", lit("/api/admin/smtp"), nil, false, [5]int{403, 403, 403, 403, 200}},
		{"list user projects", "GET", func(r *roleRes) string { return "/api/users/" + itoa(r.f.uid["mia"]) + "/projects" }, nil, false, [5]int{403, 403, 403, 403, 200}},
		{"delete project", "DELETE", lit("/api/projects/WEB"), nil, false, [5]int{403, 403, 403, 403, 200}},
	}

	roles := []string{"owner", "member", "viewer", "outsider", "admin"}
	for ri, role := range roles {
		t.Run(role, func(t *testing.T) {
			r := newRoleRes(t)
			c := map[string]*client{"owner": r.f.owner, "member": r.f.member, "viewer": r.f.viewer, "outsider": r.f.outsider, "admin": r.f.admin}[role]
			for _, s := range steps {
				var code int
				var data []byte
				if s.upload {
					code, data = c.upload(s.path(r), map[string][]byte{"a.txt": []byte("hello")})
				} else {
					code, data = c.do(s.method, s.path(r), s.body)
				}
				if code != s.want[ri] {
					t.Errorf("%s (%s %s): got %d, want %d; body %s", s.name, s.method, s.path(r), code, s.want[ri], data)
				}
			}
		})
	}
}

func lit(p string) func(*roleRes) string { return func(*roleRes) string { return p } }

// roleRes is a fixture plus resources created by the admin for the matrix.
type roleRes struct {
	f                                      *fixture
	extraLane, sprint, comment, attachment int64
}

func newRoleRes(t *testing.T) *roleRes {
	f := newFixture(t)
	r := &roleRes{f: f}
	f.createIssue(f.admin, map[string]any{"title": "First"})
	var lanes []domain.Lane
	f.admin.must("POST", "/api/projects/WEB/lanes", map[string]any{"name": "Extra"}, 201, &lanes)
	r.extraLane = lanes[len(lanes)-1].ID
	var s domain.Sprint
	f.admin.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &s)
	r.sprint = s.ID
	var cm domain.Comment
	f.admin.must("POST", "/api/issues/WEB-1/comments", map[string]any{"body": "admin comment"}, 201, &cm)
	r.comment = cm.ID
	code, data := f.admin.upload("/api/issues/WEB-1/attachments", map[string][]byte{"admin.txt": []byte("x")})
	if code != 201 {
		t.Fatalf("admin upload: %d %s", code, data)
	}
	var ats []domain.Attachment
	mustJSON(t, data, &ats)
	r.attachment = ats[0].ID
	return r
}

func TestProjectCreateAndVisibility(t *testing.T) {
	f := newFixture(t)

	var p domain.Project
	f.admin.must("POST", "/api/projects", map[string]any{"key": "ops", "name": "Operations", "use_sprints": true}, 201, &p)
	if p.Key != "OPS" || !p.UseSprints || p.Role != "owner" {
		t.Fatalf("created project = %+v", p)
	}
	for _, tc := range []struct {
		body map[string]any
		code string
	}{
		{map[string]any{"key": "OPS", "name": "Dup"}, "key_exists"},
		{map[string]any{"key": "1X", "name": "Bad"}, "invalid_key"},
		{map[string]any{"key": "X", "name": "Short"}, "invalid_key"},
		{map[string]any{"key": "ABCDEFGHIJK", "name": "Long"}, "invalid_key"},
		{map[string]any{"key": "GOOD", "name": " "}, "validation"},
	} {
		code, data := f.admin.do("POST", "/api/projects", tc.body)
		if errCode(data) != tc.code || code < 400 {
			t.Errorf("create %v: %d %s, want %s", tc.body, code, data, tc.code)
		}
	}

	// Admin creator becomes owner; admin sees all projects; members only theirs.
	var adminList, memberList, outsiderList []domain.Project
	f.admin.must("GET", "/api/projects", nil, 200, &adminList)
	f.member.must("GET", "/api/projects", nil, 200, &memberList)
	f.outsider.must("GET", "/api/projects", nil, 200, &outsiderList)
	if len(adminList) != 2 || len(memberList) != 1 || memberList[0].Key != "WEB" || memberList[0].Role != "member" || len(outsiderList) != 0 {
		t.Fatalf("visibility: admin %d, member %+v, outsider %d", len(adminList), memberList, len(outsiderList))
	}
	// Keys are case-insensitive in URLs.
	f.member.must("GET", "/api/projects/web", nil, 200, nil)
	if code, _ := f.member.do("GET", "/api/projects/OPS", nil); code != 404 {
		t.Fatalf("member sees foreign project: %d", code)
	}
}

func TestProjectUpdate(t *testing.T) {
	f := newFixture(t)
	var p domain.Project
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"name": " Site ", "description": " d ", "use_sprints": true}, 200, &p)
	if p.Name != "Site" || p.Description != "d" || !p.UseSprints {
		t.Fatalf("updated = %+v", p)
	}
	if code, _ := f.owner.do("PATCH", "/api/projects/WEB", map[string]any{"name": ""}); code != 400 {
		t.Fatalf("empty name: %d", code)
	}
}

func TestLanes(t *testing.T) {
	f := newFixture(t)
	todo, done := f.lanes[0], f.lanes[3]

	var lanes []domain.Lane
	f.owner.must("POST", "/api/projects/WEB/lanes", map[string]any{"name": " QA ", "wip_limit": -3}, 201, &lanes)
	qa := lanes[len(lanes)-1]
	if qa.Name != "QA" || qa.WipLimit != 0 || qa.Position != 4 {
		t.Fatalf("new lane = %+v", qa)
	}
	if code, _ := f.owner.do("POST", "/api/projects/WEB/lanes", map[string]any{"name": ""}); code != 400 {
		t.Fatalf("empty lane name: %d", code)
	}

	var l domain.Lane
	f.owner.must("PATCH", "/api/lanes/"+itoa(qa.ID), map[string]any{"name": "Testing", "is_done": true, "wip_limit": 3}, 200, &l)
	if l.Name != "Testing" || !l.IsDone || l.WipLimit != 3 {
		t.Fatalf("patched lane = %+v", l)
	}

	// Reorder: QA first.
	ids := []int64{qa.ID}
	for _, x := range f.lanes {
		ids = append(ids, x.ID)
	}
	f.owner.must("PUT", "/api/projects/WEB/lanes/order", map[string]any{"ids": ids}, 200, &lanes)
	if lanes[0].ID != qa.ID || lanes[1].ID != todo.ID {
		t.Fatalf("order = %+v", lanes)
	}
	// Foreign lane ids in the order list are ignored.
	f2 := f.admin
	var other domain.Project
	f2.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Ops"}, 201, &other)
	var opsData projectData
	f2.must("GET", "/api/projects/OPS", nil, 200, &opsData)
	f.owner.must("PUT", "/api/projects/WEB/lanes/order", map[string]any{"ids": []int64{opsData.Lanes[0].ID}}, 200, nil)
	f2.must("GET", "/api/projects/OPS", nil, 200, &opsData)
	if opsData.Lanes[0].Position != 0 {
		t.Fatalf("foreign lane position changed: %+v", opsData.Lanes[0])
	}

	// A lane with issues needs move_to.
	is := f.createIssue(f.member, map[string]any{"title": "in qa", "lane_id": qa.ID})
	code, data := f.owner.do("DELETE", "/api/lanes/"+itoa(qa.ID), nil)
	if code != 400 || errCode(data) != "lane_not_empty" {
		t.Fatalf("delete non-empty lane: %d %s", code, data)
	}
	if code, _ := f.owner.do("DELETE", "/api/lanes/"+itoa(qa.ID)+"?move_to="+itoa(qa.ID), nil); code != 400 {
		t.Fatalf("move_to itself: %d", code)
	}
	if code, _ := f.owner.do("DELETE", "/api/lanes/"+itoa(qa.ID)+"?move_to="+itoa(opsData.Lanes[0].ID), nil); code != 400 {
		t.Fatalf("move_to foreign lane: %d", code)
	}
	f.owner.must("DELETE", "/api/lanes/"+itoa(qa.ID)+"?move_to="+itoa(done.ID), nil, 200, nil)
	if got := f.issue(is.Key); got.LaneID != done.ID {
		t.Fatalf("issue lane after delete = %d, want %d", got.LaneID, done.ID)
	}

	// The last lane cannot be deleted.
	for i, x := range f.lanes {
		code, data := f.owner.do("DELETE", "/api/lanes/"+itoa(x.ID)+"?move_to="+itoa(f.lanes[3].ID), nil)
		if i < 3 && code != 200 {
			t.Fatalf("delete lane %s: %d %s", x.Name, code, data)
		}
		if i == 3 && (code != 400 || errCode(data) != "last_lane") {
			t.Fatalf("delete last lane: %d %s", code, data)
		}
	}
}

func TestMembers(t *testing.T) {
	f := newFixture(t)

	var members []domain.Member
	f.owner.must("PUT", "/api/projects/WEB/members/"+itoa(f.uid["otto"]), map[string]any{"role": "member"}, 200, &members)
	if len(members) != 5 {
		t.Fatalf("members after add = %d", len(members))
	}
	f.outsider.must("GET", "/api/projects/WEB", nil, 200, nil)

	// Upsert: change role.
	f.owner.must("PUT", "/api/projects/WEB/members/"+itoa(f.uid["otto"]), map[string]any{"role": "viewer"}, 200, &members)
	for _, m := range members {
		if m.UserID == f.uid["otto"] && m.Role != "viewer" {
			t.Fatalf("otto role = %s", m.Role)
		}
	}
	if code, _ := f.owner.do("PUT", "/api/projects/WEB/members/"+itoa(f.uid["otto"]), map[string]any{"role": "god"}); code != 400 {
		t.Fatalf("invalid role: %d", code)
	}
	if code, _ := f.owner.do("PUT", "/api/projects/WEB/members/99999", map[string]any{"role": "member"}); code != 404 {
		t.Fatalf("unknown user: %d", code)
	}

	// Owners cannot demote or remove themselves (admins can).
	code, data := f.owner.do("PUT", "/api/projects/WEB/members/"+itoa(f.uid["ollie"]), map[string]any{"role": "member"})
	if code != 400 || errCode(data) != "self_demote" {
		t.Fatalf("self demote: %d %s", code, data)
	}
	if code, _ := f.owner.do("DELETE", "/api/projects/WEB/members/"+itoa(f.uid["ollie"]), nil); code != 400 {
		t.Fatalf("self remove: %d", code)
	}

	// Removing a member revokes access and clears their default project.
	f.member.must("PATCH", "/api/me", map[string]any{"default_project_id": f.pid}, 200, nil)
	f.owner.must("DELETE", "/api/projects/WEB/members/"+itoa(f.uid["mia"]), nil, 200, nil)
	if code, _ := f.member.do("GET", "/api/projects/WEB", nil); code != 404 {
		t.Fatalf("removed member still has access: %d", code)
	}
	var me Me
	f.member.must("GET", "/api/me", nil, 200, &me)
	if me.User.DefaultProjectID != nil || len(me.Projects) != 0 {
		t.Fatalf("removed member: default=%v projects=%d", me.User.DefaultProjectID, len(me.Projects))
	}
}

func TestDeleteProjectRemovesFiles(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "x"})
	code, data := f.member.upload("/api/issues/WEB-1/attachments", map[string][]byte{"a.txt": []byte("data")})
	if code != 201 {
		t.Fatalf("upload: %d %s", code, data)
	}
	files := attachmentFilesOnDisk(t, f.tenv)
	if len(files) != 1 {
		t.Fatalf("files on disk = %v", files)
	}
	f.admin.must("DELETE", "/api/projects/WEB", nil, 200, nil)
	if files := attachmentFilesOnDisk(t, f.tenv); len(files) != 0 {
		t.Fatalf("files left after project delete: %v", files)
	}
	if code, _ := f.member.do("GET", "/api/projects/WEB", nil); code != 404 {
		t.Fatalf("deleted project still reachable: %d", code)
	}
}

// Keys are normalised (trimmed, upper-cased) on create; the response must be the created project.
func TestCreateProjectNormalisesKey(t *testing.T) {
	f := newFixture(t)
	code, data := f.admin.do("POST", "/api/projects", map[string]any{"key": " ops ", "name": "Operations"})
	if code == 404 {
		t.Fatal("regression: createProject looks up the untrimmed key after insert (projects.go createProject → projectForUser(u, in.Key)); project is created but 404 is returned")
	}
	if code != 201 {
		t.Fatalf("create: %d %s", code, data)
	}
	var p domain.Project
	mustJSON(t, data, &p)
	if p.Key != "OPS" {
		t.Fatalf("key = %q", p.Key)
	}
}
