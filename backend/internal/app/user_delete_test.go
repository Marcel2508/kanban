package app

import (
	"kanban/internal/domain"
	"testing"
)

func TestDeleteUser(t *testing.T) {
	f := newFixture(t)
	mia := f.uid["mia"]
	is := f.createIssue(f.member, map[string]any{"title": "Mia's issue", "assignee_id": mia})
	f.member.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "written by mia"}, 201, nil)

	t.Run("not yourself", func(t *testing.T) {
		if st, body := f.admin.do("DELETE", "/api/users/"+itoa(f.uid["admin"]), nil); st != 400 {
			t.Fatalf("self delete: %d %s", st, body)
		}
	})

	f.admin.must("DELETE", "/api/users/"+itoa(mia), nil, 200, nil)

	t.Run("signed out and cannot sign in", func(t *testing.T) {
		if st, _ := f.member.do("GET", "/api/me", nil); st != 401 {
			t.Fatalf("old session still valid: %d", st)
		}
		for _, login := range []string{"mia", "mia@example.com"} {
			if st, _ := f.client().do("POST", "/api/auth/login", map[string]string{"login": login, "password": testPassword}); st != 401 {
				t.Fatalf("login %q after delete: %d", login, st)
			}
		}
	})

	t.Run("hidden from lists and project", func(t *testing.T) {
		var users []domain.User
		f.admin.must("GET", "/api/users", nil, 200, &users)
		for _, u := range users {
			if u.ID == mia {
				t.Fatalf("deleted user listed: %+v", u)
			}
		}
		var pd projectData
		f.admin.must("GET", "/api/projects/WEB", nil, 200, &pd)
		for _, m := range pd.Members {
			if m.UserID == mia {
				t.Fatal("deleted user still a project member")
			}
		}
	})

	t.Run("issues unassigned, authorship kept", func(t *testing.T) {
		d := f.issue(is.Key)
		if d.AssigneeID != nil {
			t.Fatalf("still assigned: %v", *d.AssigneeID)
		}
		if len(d.Comments) != 1 || d.Comments[0].UserName != "Mia" {
			t.Fatalf("comment author lost: %+v", d.Comments)
		}
		found := false
		for _, a := range d.Activities {
			if a.Field == "assignee" && a.OldValue == "Mia" && a.NewValue == "" {
				found = true
			}
		}
		if !found {
			t.Fatalf("unassignment not in history: %+v", d.Activities)
		}
	})

	t.Run("email and username are free again", func(t *testing.T) {
		f.createUser("mia", "member")
	})

	t.Run("gone for edits and repeated deletes", func(t *testing.T) {
		if st, _ := f.admin.do("PATCH", "/api/users/"+itoa(mia), map[string]any{"name": "Zombie"}); st != 404 {
			t.Fatalf("patch deleted user: %d", st)
		}
		if st, _ := f.admin.do("DELETE", "/api/users/"+itoa(mia), nil); st != 404 {
			t.Fatalf("delete twice: %d", st)
		}
	})
}
