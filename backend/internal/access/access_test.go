package access

import (
	"path/filepath"
	"testing"

	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/store"
)

func seed(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := store.Now()
	for _, q := range []string{
		`INSERT INTO users (id, email, username, name, password_hash, is_admin, created_at) VALUES (1, 'admin@x.de', 'admin', 'Admin', 'h', 1, '` + now + `')`,
		`INSERT INTO users (id, email, username, name, password_hash, created_at) VALUES (2, 'o@x.de', 'olli', 'Olli', 'h', '` + now + `')`,
		`INSERT INTO users (id, email, username, name, password_hash, created_at) VALUES (3, 'v@x.de', 'vic', 'Vic', '!sso', '` + now + `')`,
		`INSERT INTO users (id, email, username, name, password_hash, created_at) VALUES (4, 'n@x.de', 'nobody', 'Nobody', 'h', '` + now + `')`,
		`INSERT INTO projects (id, key, name, created_at) VALUES (10, 'WEB', 'Website', '` + now + `')`,
		`INSERT INTO projects (id, key, name, created_at) VALUES (11, 'APP', 'App', '` + now + `')`,
		`INSERT INTO project_members (project_id, user_id, role) VALUES (10, 2, 'owner'), (10, 3, 'viewer'), (11, 3, 'member')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func user(t *testing.T, db *store.DB, id int64) *domain.User {
	u, err := UserByID(db, id)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestRoles(t *testing.T) {
	if !CanEdit(RoleOwner) || !CanEdit(RoleMember) || CanEdit(RoleViewer) || CanEdit("") {
		t.Error("CanEdit")
	}
	if !CanManage(RoleOwner) || CanManage(RoleMember) {
		t.Error("CanManage")
	}
	if !ValidRole("viewer") || ValidRole("admin") || ValidRole("") {
		t.Error("ValidRole")
	}
}

func TestChecker(t *testing.T) {
	db := seed(t)
	c := Checker{DB: db}
	cases := []struct {
		user int64
		pid  int64
		want string
	}{
		{1, 10, "owner"}, {1, 11, "owner"}, // admin everywhere
		{2, 10, "owner"}, {2, 11, ""},
		{3, 10, "viewer"}, {3, 11, "member"},
		{4, 10, ""},
		{1, 999, ""}, // unknown project
	}
	for _, tc := range cases {
		got, err := c.Role(user(t, db, tc.user), tc.pid)
		if err != nil || got != tc.want {
			t.Errorf("user %d project %d: %q %v, want %q", tc.user, tc.pid, got, err, tc.want)
		}
	}
	p, err := c.Project(user(t, db, 3), "web")
	if err != nil || p.Key != "WEB" || p.Role != "viewer" {
		t.Fatalf("Project: %+v %v", p, err)
	}
	if _, err := c.Project(user(t, db, 4), "WEB"); err != httpx.ErrNotFound {
		t.Fatalf("non-member must get 404, got %v", err)
	}
	if _, err := c.Project(user(t, db, 1), "NOPE"); err != httpx.ErrNotFound {
		t.Fatalf("unknown key must be 404, got %v", err)
	}
}

func TestUsersAndVisibility(t *testing.T) {
	db := seed(t)
	if _, err := UserByID(db, 99); err != httpx.ErrNotFound {
		t.Fatalf("unknown user: %v", err)
	}
	v := user(t, db, 3)
	if v.HasPassword || v.Username != "vic" {
		t.Errorf("SSO-only user flags: %+v", v)
	}
	if UserName(db, &v.ID) != "Vic" || UserName(db, nil) != "" {
		t.Error("UserName")
	}
	ps, err := VisibleProjects(db, v)
	if err != nil || len(ps) != 2 || ps[0].Key != "APP" || ps[0].Role != "member" {
		t.Fatalf("visible for vic: %+v %v", ps, err)
	}
	ps, _ = VisibleProjects(db, user(t, db, 4))
	if len(ps) != 0 {
		t.Fatalf("nobody sees nothing: %+v", ps)
	}
	ps, _ = VisibleProjects(db, user(t, db, 1))
	if len(ps) != 2 || ps[1].Role != "owner" {
		t.Fatalf("admin sees all as owner: %+v", ps)
	}
}
