package app

import (
	"kanban/internal/auth"
	"kanban/internal/domain"
	"kanban/internal/settings"
	"strings"
	"testing"
)

// newUserBody is a POST /api/users body for username with the given sign-in access.
func newUserBody(username, access string, extra ...any) map[string]any {
	b := map[string]any{"email": username + "@example.com", "username": username, "name": capitalize(username), "lang": "en", "access": access}
	for i := 0; i+1 < len(extra); i += 2 {
		b[extra[i].(string)] = extra[i+1]
	}
	return b
}

// An invited team account has no password until the link is used; the admin gets the link, the
// person an e-mail, and "New link" replaces it.
func TestCreateUserInvitation(t *testing.T) {
	f := newFixture(t, withSMTP)
	out := recordMail(f)
	var cfg map[string]any
	f.client().must("GET", "/api/auth/oidc/config", nil, 200, &cfg)
	if cfg["password_reset"] != true {
		t.Fatalf("sign-in config with e-mail: %v", cfg)
	}
	var created auth.CreatedUser
	f.admin.must("POST", "/api/users", newUserBody("nina", "invite", "password", "ignored-pass-1",
		"projects", []map[string]any{{"project_id": f.pid, "role": "member"}}), 201, &created)
	if created.HasPassword || !created.Invited || created.InviteURL == "" || !created.Mailed || created.MustChangePassword {
		t.Fatalf("created: %+v", created)
	}
	msgs := drain(out)
	if len(msgs) != 1 || msgs[0].To != "nina@example.com" || !strings.Contains(msgs[0].Body, "Admin invited you") ||
		!strings.Contains(msgs[0].Body, "(nina)") || strings.Contains(msgs[0].Body, "customer portal") {
		t.Fatalf("invitation mail: %+v", msgs)
	}
	if st, data := f.client().do("POST", "/api/auth/login", map[string]string{"login": "nina", "password": "ignored-pass-1"}); st != 401 {
		t.Fatalf("login before choosing a password: %d %s", st, data)
	}
	// only admins send a new link to a team account
	if st, _ := f.owner.do("POST", "/api/users/"+itoa(created.ID)+"/invite", map[string]any{}); st != 404 {
		t.Fatalf("owner resends a team invitation: %d", st)
	}
	var inv auth.Invitation
	f.admin.must("POST", "/api/users/"+itoa(created.ID)+"/invite", map[string]any{}, 200, &inv)
	if inv.InviteURL == "" || inv.InviteURL == created.InviteURL || !inv.Mailed {
		t.Fatalf("new link: %+v", inv)
	}
	token := linkRe.FindStringSubmatch(inv.InviteURL)[1]
	nina := f.client()
	nina.must("POST", "/api/auth/password/reset", map[string]any{"token": token, "password": "nina-pass-123"}, 200, nil)
	if _, me := meOf(t, nina); me.ID != created.ID || !me.HasPassword || me.Invited {
		t.Fatalf("signed in as %+v", me)
	}
	nina.must("GET", "/api/projects/WEB", nil, 200, nil)
	if st, data := f.admin.do("POST", "/api/users/"+itoa(created.ID)+"/invite", map[string]any{}); st != 409 || errCode(data) != "account_active" {
		t.Fatalf("link for an account with a password: %d %s", st, data)
	}
}

// Without e-mail the invitation link is only answered to the admin.
func TestCreateUserInvitationWithoutMail(t *testing.T) {
	f := newFixture(t)
	var created auth.CreatedUser
	f.admin.must("POST", "/api/users", newUserBody("nina", "invite"), 201, &created)
	if created.InviteURL == "" || created.Mailed {
		t.Fatalf("created: %+v", created)
	}
	if st, data := f.admin.do("POST", "/api/users", newUserBody("sso1", "sso")); st != 400 || errCode(data) != "sso_disabled" {
		t.Fatalf("sso account without SSO: %d %s", st, data)
	}
	if st, _ := f.admin.do("POST", "/api/users", newUserBody("bad", "magic")); st != 400 {
		t.Fatalf("unknown access: %d", st)
	}
	if st, data := f.admin.do("POST", "/api/users", newUserBody("short", "password", "password", "short")); st != 400 || errCode(data) != "password_too_short" {
		t.Fatalf("short password: %d %s", st, data)
	}
}

// A password the admin set with must_change_password lets the person in, but nothing works until
// they chose their own; the current password is not asked again, and the same one is refused.
func TestMustChangePassword(t *testing.T) {
	f := newFixture(t)
	var created auth.CreatedUser
	f.admin.must("POST", "/api/users", newUserBody("nina", "password", "password", "temporary-1", "must_change_password", true,
		"projects", []map[string]any{{"project_id": f.pid, "role": "member"}}), 201, &created)
	if !created.MustChangePassword || !created.HasPassword || created.InviteURL != "" {
		t.Fatalf("created: %+v", created)
	}
	nina := f.login("nina", "temporary-1")
	if st, me := meOf(t, nina); st != 200 || !me.MustChangePassword {
		t.Fatalf("me: %d %+v", st, me)
	}
	nina.must("PATCH", "/api/me", map[string]any{"lang": "de"}, 200, nil)
	for _, req := range [][2]string{{"GET", "/api/projects/WEB"}, {"GET", "/api/users"}, {"POST", "/api/me/tokens"}, {"GET", "/api/events?project=WEB"}} {
		if st, data := nina.do(req[0], req[1], map[string]any{"name": "x"}); st != 403 || errCode(data) != "password_change_required" {
			t.Errorf("%s %s: %d %s", req[0], req[1], st, data)
		}
	}
	if st, data := nina.do("POST", "/api/me/password", map[string]any{"new": "temporary-1"}); st != 400 || errCode(data) != "password_unchanged" {
		t.Fatalf("same password: %d %s", st, data)
	}
	nina.must("POST", "/api/me/password", map[string]any{"new": "my-own-pass-1"}, 200, nil)
	if _, me := meOf(t, nina); me.MustChangePassword {
		t.Fatalf("flag kept: %+v", me)
	}
	nina.must("GET", "/api/projects/WEB", nil, 200, nil)
	// with the flag gone, the current password is asked again
	if st, data := nina.do("POST", "/api/me/password", map[string]any{"new": "another-pass-1"}); st != 400 || errCode(data) != "wrong_password" {
		t.Fatalf("change without current: %d %s", st, data)
	}

	// an admin resetting the password sets it again; a reset link clears it too
	f.admin.must("PATCH", "/api/users/"+itoa(created.ID), map[string]any{"password": "temporary-2", "must_change_password": true}, 200, nil)
	if st, data := f.login("nina", "temporary-2").do("GET", "/api/projects/WEB", nil); st != 403 || errCode(data) != "password_change_required" {
		t.Fatalf("after admin reset: %d %s", st, data)
	}
	var link auth.ResetLink
	f.admin.must("POST", "/api/users/"+itoa(created.ID)+"/password-reset", nil, 200, &link)
	c := f.client()
	c.must("POST", "/api/auth/password/reset", map[string]any{"token": linkRe.FindStringSubmatch(link.URL)[1], "password": "via-link-123"}, 200, nil)
	c.must("GET", "/api/projects/WEB", nil, 200, nil)

	// without the flag, an admin-set password is final; admins never flag themselves
	f.admin.must("PATCH", "/api/users/"+itoa(created.ID), map[string]any{"password": "temporary-3"}, 200, nil)
	f.login("nina", "temporary-3").must("GET", "/api/projects/WEB", nil, 200, nil)
	var me domain.User
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["admin"]), map[string]any{"password": testPassword, "must_change_password": true}, 200, &me)
	if me.MustChangePassword {
		t.Fatalf("admin flagged themselves: %+v", me)
	}
}

// "Reset password" in the user list: a reset link for the admin to pass on, e-mailed when e-mail
// is set up; the old password works until the link is used.
func TestAdminPasswordReset(t *testing.T) {
	f := newFixture(t, withSMTP)
	out := recordMail(f)
	path := "/api/users/" + itoa(f.uid["mia"]) + "/password-reset"
	for _, c := range []*client{f.owner, f.member} {
		if st, _ := c.do("POST", path, nil); st != 403 {
			t.Fatalf("non-admin: %d", st)
		}
	}
	var link auth.ResetLink
	f.admin.must("POST", path, nil, 200, &link)
	msgs := drain(out)
	if !link.Mailed || len(msgs) != 1 || msgs[0].To != "mia@example.com" || !strings.Contains(msgs[0].Body, "Admin sent you a link") ||
		!strings.Contains(msgs[0].Body, link.URL) {
		t.Fatalf("link %+v, mails %+v", link, msgs)
	}
	f.login("mia", testPassword) // still valid
	c := f.client()
	c.must("POST", "/api/auth/password/reset", map[string]any{"token": linkRe.FindStringSubmatch(link.URL)[1], "password": "mia-new-pass-1"}, 200, nil)
	if st, _ := f.member.do("GET", "/api/me", nil); st != 401 {
		t.Fatalf("old session: %d", st)
	}

	var inv auth.CreatedUser
	f.admin.must("POST", "/api/users", newUserBody("nina", "invite"), 201, &inv)
	if st, data := f.admin.do("POST", "/api/users/"+itoa(inv.ID)+"/password-reset", nil); st != 409 || errCode(data) != "no_password_yet" {
		t.Fatalf("invited account: %d %s", st, data)
	}
	if st, _ := f.admin.do("POST", "/api/users/999999/password-reset", nil); st != 404 {
		t.Fatalf("unknown user: %d", st)
	}
}

// While password sign-in is limited to admins, other new accounts are SSO accounts; they are linked
// by e-mail at the first SSO sign-in.
func TestCreateUserSSOOnly(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	f.app.settings.UpdateConfig(func(c *settings.Config) { c.DisablePasswordLogin = true })
	for _, access := range []string{"invite", "password"} {
		if st, data := f.admin.do("POST", "/api/users", newUserBody("nina", access, "password", "temporary-1")); st != 403 || errCode(data) != "password_login_disabled" {
			t.Fatalf("%s: %d %s", access, st, data)
		}
	}
	f.admin.must("POST", "/api/users", newUserBody("root2", "invite", "is_admin", true), 201, nil)
	var created auth.CreatedUser
	f.admin.must("POST", "/api/users", newUserBody("nina", "sso"), 201, &created)
	if created.HasPassword || created.Invited || created.InviteURL != "" {
		t.Fatalf("created: %+v", created)
	}
	if st, data := f.admin.do("POST", "/api/users/"+itoa(created.ID)+"/invite", map[string]any{}); st != 409 || errCode(data) != "password_login_disabled" {
		t.Fatalf("invitation for an SSO account: %d %s", st, data)
	}
	r := ssoLogin(t, f.tenv, idp, claims("kc-nina", "nina@example.com", true), "/")
	if _, me := meOf(t, r.client); me.ID != created.ID {
		t.Fatalf("sso login: %q", r.location)
	}
}

// The flag only changes with a new password; a Bearer token of a flagged user (made before) is held
// back like the session, also on MCP.
func TestMustChangePasswordFlagLifecycle(t *testing.T) {
	f := newFixture(t)
	mia := f.uid["mia"]
	token := newToken(t, f.member, "agent")
	if _, err := f.app.db.Exec(`UPDATE users SET must_change_password = 1 WHERE id = ?`, mia); err != nil {
		t.Fatal(err)
	}
	bearer := f.bearerClient(token)
	if st, data := bearer.do("GET", "/api/projects/WEB", nil); st != 403 || errCode(data) != "password_change_required" {
		t.Fatalf("bearer: %d %s", st, data)
	}
	if st, data := bearer.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "list_projects", "arguments": map[string]any{}}}); st != 200 || !strings.Contains(string(data), "password_change_required") && !strings.Contains(string(data), "choose a new password") {
		t.Fatalf("mcp: %d %s", st, data)
	}
	// the skip of the current password is for the session only
	if st, _ := bearer.do("POST", "/api/me/password", map[string]any{"new": "via-token-123"}); st == 200 {
		t.Fatal("password changed with a Bearer token")
	}
	var me domain.User
	f.admin.must("PATCH", "/api/users/"+itoa(mia), map[string]any{"name": "Mia M."}, 200, &me)
	if !me.MustChangePassword {
		t.Fatalf("an edit without password dropped the flag: %+v", me)
	}
	f.admin.must("PATCH", "/api/users/"+itoa(mia), map[string]any{"password": "final-pass-12"}, 200, &me)
	if me.MustChangePassword {
		t.Fatalf("a password without the flag kept it: %+v", me)
	}
}

// Single sign-on accounts need linking by e-mail; they get no invitation, imported accounts do.
func TestUserAccessEdgeCases(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	var sso auth.CreatedUser
	f.admin.must("POST", "/api/users", newUserBody("nina", "sso"), 201, &sso)
	if !sso.SSOOnly {
		t.Fatalf("created: %+v", sso)
	}
	if st, data := f.admin.do("POST", "/api/users/"+itoa(sso.ID)+"/invite", map[string]any{}); st != 409 || errCode(data) != "password_login_disabled" {
		t.Fatalf("invitation for an SSO account: %d %s", st, data)
	}
	if st, data := f.admin.do("POST", "/api/users/"+itoa(sso.ID)+"/password-reset", nil); st != 409 || errCode(data) != "password_login_disabled" {
		t.Fatalf("reset for an SSO account: %d %s", st, data)
	}
	// an imported account (no password) can be invited
	if _, err := f.app.db.Exec(`UPDATE users SET password_hash = '!import' WHERE id = ?`, f.uid["otto"]); err != nil {
		t.Fatal(err)
	}
	var inv auth.Invitation
	f.admin.must("POST", "/api/users/"+itoa(f.uid["otto"])+"/invite", map[string]any{}, 200, &inv)
	if inv.InviteURL == "" {
		t.Fatalf("invitation: %+v", inv)
	}
	// deactivated: no links
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["vic"]), map[string]any{"is_active": false}, 200, nil)
	if st, data := f.admin.do("POST", "/api/users/"+itoa(f.uid["vic"])+"/password-reset", nil); st != 409 || errCode(data) != "account_inactive" {
		t.Fatalf("reset for a deactivated account: %d %s", st, data)
	}
	f.app.settings.UpdateConfig(func(c *settings.Config) { c.OIDCDisableEmailLink = true })
	if st, data := f.admin.do("POST", "/api/users", newUserBody("sso2", "sso")); st != 400 || errCode(data) != "sso_link_disabled" {
		t.Fatalf("sso account without linking: %d %s", st, data)
	}
	// password sign-in limited to admins: no reset link and no forced change for a non-admin
	f.app.settings.UpdateConfig(func(c *settings.Config) { c.DisablePasswordLogin = true })
	if st, data := f.admin.do("POST", "/api/users/"+itoa(f.uid["mia"])+"/password-reset", nil); st != 409 || errCode(data) != "password_login_disabled" {
		t.Fatalf("reset under restriction: %d %s", st, data)
	}
	var me domain.User
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["mia"]), map[string]any{"password": "temporary-9", "must_change_password": true}, 200, &me)
	if me.MustChangePassword {
		t.Fatalf("flag on an account that can't use its password: %+v", me)
	}
}

// An account made for SSO gets no password through "Forgot password?" either; SSO linking ends an
// open invitation and the "invited" state.
func TestSSOAccountsStayPasswordless(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp), withSMTP)
	out := recordMail(f)
	var sso auth.CreatedUser
	f.admin.must("POST", "/api/users", newUserBody("nina", "sso"), 201, &sso)
	f.client().must("POST", "/api/auth/password/forgot", map[string]any{"email": "nina@example.com"}, 200, nil)
	if msgs := drain(out); len(msgs) != 0 {
		t.Fatalf("reset mail to an SSO account: %+v", msgs)
	}

	var inv auth.CreatedUser
	f.admin.must("POST", "/api/users", newUserBody("olga", "invite"), 201, &inv)
	token := linkRe.FindStringSubmatch(inv.InviteURL)[1]
	r := ssoLogin(t, f.tenv, idp, claims("kc-olga", "olga@example.com", true), "/")
	if _, me := meOf(t, r.client); me.ID != inv.ID || me.Invited || !me.SSO {
		t.Fatalf("after linking: %+v", me)
	}
	if st, _ := f.client().do("POST", "/api/auth/password/token", map[string]any{"token": token}); st != 400 {
		t.Fatalf("invitation still open after SSO linking: %d", st)
	}
}
