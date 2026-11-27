package app

import (
	"kanban/internal/auth"
	"kanban/internal/domain"
	"net/http"
	"strings"
	"testing"
)

func TestSetupFlow(t *testing.T) {
	e := newEnv(t)
	c := e.client()

	var st struct {
		Needed  bool   `json:"needed"`
		AppName string `json:"app_name"`
	}
	c.must("GET", "/api/setup", nil, 200, &st)
	if !st.Needed || st.AppName != "Kanban" {
		t.Fatalf("setup status = %+v", st)
	}

	// Not logged in yet.
	if code, _ := c.do("GET", "/api/me", nil); code != 401 {
		t.Fatalf("GET /me before setup: %d", code)
	}

	c.must("POST", "/api/setup", map[string]any{
		"email": "a@example.com", "username": "anna", "name": "Anna", "password": testPassword,
		"lang": "de", "project_key": "web", "project_name": "Website",
	}, 201, nil)

	var me Me
	c.must("GET", "/api/me", nil, 200, &me)
	if !me.User.IsAdmin || me.User.Username != "anna" {
		t.Fatalf("setup user = %+v", me.User)
	}
	if len(me.Projects) != 1 || me.Projects[0].Key != "WEB" {
		t.Fatalf("setup project = %+v", me.Projects)
	}
	if me.User.DefaultProjectID == nil || *me.User.DefaultProjectID != me.Projects[0].ID {
		t.Fatalf("default project not set: %+v", me.User.DefaultProjectID)
	}

	var pd projectData
	c.must("GET", "/api/projects/WEB", nil, 200, &pd)
	if len(pd.Lanes) != 4 || pd.Lanes[0].Name != "Zu erledigen" || !pd.Lanes[3].IsDone {
		t.Fatalf("default lanes (de) = %+v", pd.Lanes)
	}

	// Setup can only happen once.
	code, body := e.client().do("POST", "/api/setup", map[string]any{
		"email": "b@example.com", "username": "bob", "name": "Bob", "password": testPassword,
	})
	if code != 409 || errCode(body) != "setup_done" {
		t.Fatalf("second setup: %d %s", code, body)
	}
	c.must("GET", "/api/setup", nil, 200, &st)
	if st.Needed {
		t.Fatal("setup still needed after completion")
	}
}

// Me mirrors the /api/me response.
type Me struct {
	User     domain.User       `json:"user"`
	Projects []*domain.Project `json:"projects"`
}

func TestSetupValidation(t *testing.T) {
	base := map[string]any{"email": "a@example.com", "username": "anna", "name": "Anna", "password": testPassword}
	cases := []struct {
		name  string
		patch map[string]any
		code  string
	}{
		{"bad email", map[string]any{"email": "nope"}, "validation"},
		{"short password", map[string]any{"password": "short"}, "password_too_short"},
		{"bad username", map[string]any{"username": "a b"}, "validation"},
		{"empty name", map[string]any{"name": "  "}, "validation"},
		{"bad project key", map[string]any{"project_name": "X", "project_key": "1AB"}, "invalid_key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			body := map[string]any{}
			for k, v := range base {
				body[k] = v
			}
			for k, v := range tc.patch {
				body[k] = v
			}
			code, data := e.client().do("POST", "/api/setup", body)
			if code != 400 || errCode(data) != tc.code {
				t.Fatalf("got %d %s, want 400 %s", code, data, tc.code)
			}
			// Nothing was created.
			if needed, _ := e.app.auth.SetupNeeded(); !needed {
				t.Fatal("user created despite validation error")
			}
		})
	}
}

func TestLogin(t *testing.T) {
	f := newFixture(t)

	t.Run("by email and username", func(t *testing.T) {
		for _, login := range []string{"mia", "MIA@example.com"} {
			c := f.client()
			c.must("POST", "/api/auth/login", map[string]string{"login": login, "password": testPassword}, 200, nil)
			var me Me
			c.must("GET", "/api/me", nil, 200, &me)
			if me.User.Username != "mia" {
				t.Fatalf("login %q → %s", login, me.User.Username)
			}
		}
	})

	t.Run("session cookie is httponly", func(t *testing.T) {
		res := f.client().raw("POST", "/api/auth/login", strings.NewReader(`{"login":"mia","password":"`+testPassword+`"}`), "application/json")
		res.Body.Close()
		var found bool
		for _, ck := range res.Cookies() {
			if ck.Name == auth.SessionCookie {
				found = true
				if !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode {
					t.Fatalf("cookie flags: %+v", ck)
				}
			}
		}
		if !found {
			t.Fatal("no session cookie")
		}
	})

	t.Run("wrong password", func(t *testing.T) {
		code, data := f.client().do("POST", "/api/auth/login", map[string]string{"login": "mia", "password": "wrong-password"})
		if code != 401 || errCode(data) != "invalid_credentials" {
			t.Fatalf("got %d %s", code, data)
		}
	})

	t.Run("deactivated user", func(t *testing.T) {
		f.admin.must("PATCH", "/api/users/"+itoa(f.uid["vic"]), map[string]any{"is_active": false}, 200, nil)
		// existing session is dropped
		if code, _ := f.viewer.do("GET", "/api/me", nil); code != 401 {
			t.Fatalf("deactivated session still valid: %d", code)
		}
		code, _ := f.client().do("POST", "/api/auth/login", map[string]string{"login": "vic", "password": testPassword})
		if code != 401 {
			t.Fatalf("deactivated login: %d", code)
		}
	})

	t.Run("logout", func(t *testing.T) {
		c := f.login("mia", testPassword)
		c.must("POST", "/api/auth/logout", map[string]any{}, 200, nil)
		if code, _ := c.do("GET", "/api/me", nil); code != 401 {
			t.Fatalf("after logout: %d", code)
		}
	})
}

func TestLoginRateLimit(t *testing.T) {
	f := newFixture(t)
	c := f.client()
	for i := 0; i < auth.LoginMaxFails; i++ {
		code, _ := c.do("POST", "/api/auth/login", map[string]string{"login": "mia", "password": "bad-password"})
		if code != 401 {
			t.Fatalf("attempt %d: %d", i, code)
		}
	}
	code, data := c.do("POST", "/api/auth/login", map[string]string{"login": "mia", "password": testPassword})
	if code != 429 || errCode(data) != "too_many_attempts" {
		t.Fatalf("after %d failures: %d %s", auth.LoginMaxFails, code, data)
	}
}

func TestCSRFGuard(t *testing.T) {
	f := newFixture(t)
	noHeader := f.login("mia", testPassword)
	noHeader.csrf = false

	code, data := noHeader.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "x"})
	if code != 403 || errCode(data) != "csrf" {
		t.Fatalf("POST without header: %d %s", code, data)
	}
	for _, m := range []string{"PATCH", "PUT", "DELETE"} {
		if code, _ := noHeader.do(m, "/api/me", map[string]any{}); code != 403 {
			t.Fatalf("%s without header: %d", m, code)
		}
	}
	// Reads are allowed without the header.
	if code, _ := noHeader.do("GET", "/api/me", nil); code != 200 {
		t.Fatalf("GET without header: %d", code)
	}
}

func TestUnauthenticated(t *testing.T) {
	f := newFixture(t)
	anon := f.client()
	for _, p := range []string{"/api/me", "/api/projects", "/api/projects/WEB", "/api/users", "/api/search?q=abc"} {
		if code, _ := anon.do("GET", p, nil); code != 401 {
			t.Errorf("GET %s anonymous: %d", p, code)
		}
	}
	// Unknown API path is a JSON 404, not the SPA.
	code, data := anon.do("GET", "/api/does-not-exist", nil)
	if code != 404 || errCode(data) != "not_found" {
		t.Errorf("unknown api path: %d %s", code, data)
	}
	if code, _ := anon.do("GET", "/healthz", nil); code != 200 {
		t.Errorf("healthz: %d", code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	res := e.client().raw("GET", "/api/setup", nil, "")
	res.Body.Close()
	for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY"} {
		if got := res.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestChangePassword(t *testing.T) {
	f := newFixture(t)
	other := f.login("mia", testPassword) // second session of mia

	code, data := f.member.do("POST", "/api/me/password", map[string]string{"current": "wrong", "new": "newpassword1"})
	if code != 400 || errCode(data) != "wrong_password" {
		t.Fatalf("wrong current: %d %s", code, data)
	}
	code, data = f.member.do("POST", "/api/me/password", map[string]string{"current": testPassword, "new": "short"})
	if code != 400 || errCode(data) != "password_too_short" {
		t.Fatalf("short new: %d %s", code, data)
	}
	f.member.must("POST", "/api/me/password", map[string]string{"current": testPassword, "new": "newpassword1"}, 200, nil)

	// Current session survives, other sessions are revoked.
	if code, _ := f.member.do("GET", "/api/me", nil); code != 200 {
		t.Fatalf("current session after change: %d", code)
	}
	if code, _ := other.do("GET", "/api/me", nil); code != 401 {
		t.Fatalf("other session after change: %d", code)
	}
	f.login("mia", "newpassword1")
}

func TestPatchMe(t *testing.T) {
	f := newFixture(t)
	var u domain.User
	f.member.must("PATCH", "/api/me", map[string]any{"name": " Mia M. ", "lang": "xx", "notify_email": false}, 200, &u)
	if u.Name != "Mia M." || u.Lang != "de" || u.NotifyEmail {
		t.Fatalf("patched user = %+v", u)
	}
	f.member.must("PATCH", "/api/me", map[string]any{"lang": "en", "default_project_id": f.pid}, 200, &u)
	if u.Lang != "en" || u.DefaultProjectID == nil || *u.DefaultProjectID != f.pid {
		t.Fatalf("patched user = %+v", u)
	}
	f.member.must("PATCH", "/api/me", map[string]any{"clear_default_project": true}, 200, &u)
	if u.DefaultProjectID != nil {
		t.Fatal("default project not cleared")
	}
	// Outsider cannot pick a project they have no access to.
	if code, _ := f.outsider.do("PATCH", "/api/me", map[string]any{"default_project_id": f.pid}); code != 403 {
		t.Fatalf("outsider default project: %d", code)
	}
	if code, _ := f.member.do("PATCH", "/api/me", map[string]any{"name": ""}); code != 400 {
		t.Fatalf("empty name: %d", code)
	}
}

func TestAdminUserManagement(t *testing.T) {
	f := newFixture(t)

	// Only admins manage users.
	if code, _ := f.owner.do("POST", "/api/users", map[string]any{"email": "x@example.com", "username": "xx", "name": "X", "password": testPassword}); code != 403 {
		t.Fatalf("non-admin create user: %d", code)
	}
	if code, _ := f.owner.do("PATCH", "/api/users/"+itoa(f.uid["mia"]), map[string]any{"name": "Hacked"}); code != 403 {
		t.Fatalf("non-admin update user: %d", code)
	}

	// Duplicates are rejected (case-insensitive).
	code, data := f.admin.do("POST", "/api/users", map[string]any{"email": "MIA@example.com", "username": "other", "name": "X", "password": testPassword})
	if code != 409 || errCode(data) != "user_exists" {
		t.Fatalf("duplicate email: %d %s", code, data)
	}
	code, data = f.admin.do("PATCH", "/api/users/"+itoa(f.uid["mia"]), map[string]any{"username": "OLLIE"})
	if code != 409 {
		t.Fatalf("duplicate username on update: %d %s", code, data)
	}

	// Admin cannot demote or deactivate themselves.
	for _, body := range []map[string]any{{"is_admin": false}, {"is_active": false}} {
		code, data := f.admin.do("PATCH", "/api/users/"+itoa(f.uid["admin"]), body)
		if code != 400 || errCode(data) != "self_demote" {
			t.Fatalf("self demote %v: %d %s", body, code, data)
		}
	}

	// Admin password reset revokes sessions.
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["mia"]), map[string]any{"password": "resetpass1"}, 200, nil)
	if code, _ := f.member.do("GET", "/api/me", nil); code != 401 {
		t.Fatalf("session after admin reset: %d", code)
	}
	mia := f.login("mia", "resetpass1")

	// Project access list.
	var access []struct {
		ProjectID int64  `json:"project_id"`
		Role      string `json:"role"`
	}
	f.admin.must("GET", "/api/users/"+itoa(f.uid["ollie"])+"/projects", nil, 200, &access)
	if len(access) != 1 || access[0].Role != "owner" {
		t.Fatalf("ollie access = %+v", access)
	}

	// The user directory: admin sees all, project owners see active users, others are refused.
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["otto"]), map[string]any{"is_active": false}, 200, nil)
	var all, visible []domain.User
	f.admin.must("GET", "/api/users", nil, 200, &all)
	f.owner.must("GET", "/api/users", nil, 200, &visible)
	if len(all) != 5 || len(visible) != 4 {
		t.Fatalf("users: admin sees %d, owner sees %d", len(all), len(visible))
	}
	if code, _ := mia.do("GET", "/api/users", nil); code != 403 {
		t.Fatalf("member lists users: %d", code)
	}
}
