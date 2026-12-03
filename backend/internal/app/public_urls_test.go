package app

import (
	"io"
	"kanban/internal/auth"
	"kanban/internal/mail"
	"kanban/internal/notify"
	"kanban/internal/settings"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// One board on several domains: the admin lists further public addresses; requests on one of them
// get links, redirects and cookies for that address, a project may send its links to one of them.

const supportURL = "https://support.example.org"

func setExtraURLs(t *testing.T, f *fixture, urls ...string) map[string]any {
	t.Helper()
	if urls == nil {
		urls = []string{}
	}
	var g map[string]any
	f.admin.must("PUT", "/api/admin/settings/general", map[string]any{"extra_urls": urls}, 200, &g)
	return g
}

func TestPublicURLsAdminList(t *testing.T) {
	f := newFixture(t)
	g := setExtraURLs(t, f, " HTTPS://Support.Example.org:443/ ", "", supportURL, "http://intern.example.net:8080")
	got, _ := g["extra_urls"].([]any)
	if len(got) != 2 || got[0] != supportURL || got[1] != "http://intern.example.net:8080" {
		t.Fatalf("extra_urls normalized and deduplicated: %v", g["extra_urls"])
	}
	for _, bad := range []string{"javascript:alert(1)", "https://x.example/path", "support.example.org"} {
		st, data := f.admin.do("PUT", "/api/admin/settings/general", map[string]any{"extra_urls": []string{bad}})
		if st != 400 || errCode(data) != "invalid_url" {
			t.Errorf("%q: %d %s", bad, st, data)
		}
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = "https://d" + itoa(int64(i)) + ".example.org"
	}
	if st, data := f.admin.do("PUT", "/api/admin/settings/general", map[string]any{"extra_urls": many}); st != 400 || errCode(data) != "too_many_urls" {
		t.Errorf("21 addresses: %d %s", st, data)
	}
	// saving only another field keeps the list
	f.admin.must("PUT", "/api/admin/settings/general", map[string]any{"max_upload_mb": 5}, 200, &g)
	if got, _ := g["extra_urls"].([]any); len(got) != 2 {
		t.Fatalf("list lost: %v", g["extra_urls"])
	}
	if st, _ := f.owner.do("PUT", "/api/admin/settings/general", map[string]any{"extra_urls": []string{}}); st != 403 {
		t.Errorf("non-admin changed the list: %d", st)
	}
	var sso map[string]any
	f.admin.must("GET", "/api/admin/settings/sso", nil, 200, &sso)
	uris, _ := sso["redirect_uris"].([]any)
	if len(uris) != 3 || uris[0] != "http://kanban.test/api/auth/oidc/callback" || uris[1] != supportURL+"/api/auth/oidc/callback" {
		t.Errorf("redirect_uris: %v", sso["redirect_uris"])
	}
}

func TestPublicURLsProjectAddress(t *testing.T) {
	f := newFixture(t)
	setExtraURLs(t, f, supportURL)

	var pd struct {
		projectData
		PublicURLs []string `json:"public_urls"`
	}
	f.owner.must("GET", "/api/projects/WEB", nil, 200, &pd)
	if len(pd.PublicURLs) != 2 || pd.PublicURLs[0] != "http://kanban.test" || pd.PublicURLs[1] != supportURL || pd.Project.BaseURL != "" {
		t.Fatalf("owner view: %v %q", pd.PublicURLs, pd.Project.BaseURL)
	}
	for name, c := range map[string]*client{"member": f.member, "viewer": f.viewer} {
		pd.PublicURLs = nil
		c.must("GET", "/api/projects/WEB", nil, 200, &pd)
		if pd.PublicURLs != nil {
			t.Errorf("%s sees the address choices: %v", name, pd.PublicURLs)
		}
	}

	if st, data := f.owner.do("PATCH", "/api/projects/WEB", map[string]any{"base_url": "https://evil.example"}); st != 400 || errCode(data) != "unknown_url" {
		t.Fatalf("free address accepted: %d %s", st, data)
	}
	if st, _ := f.member.do("PATCH", "/api/projects/WEB", map[string]any{"base_url": supportURL}); st != 403 {
		t.Fatalf("member set the address: %d", st)
	}
	var p struct {
		BaseURL string `json:"base_url"`
	}
	// a rejected PATCH changes nothing, the address included
	if st, _ := f.owner.do("PATCH", "/api/projects/WEB", map[string]any{"base_url": supportURL, "estimation": "bogus"}); st != 400 {
		t.Fatalf("bogus estimation: %d", st)
	}
	f.owner.must("GET", "/api/projects/WEB", nil, 200, &pd)
	if pd.Project.BaseURL != "" {
		t.Fatalf("address saved by a rejected PATCH: %q", pd.Project.BaseURL)
	}
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"base_url": "HTTPS://Support.Example.org:443/"}, 200, &p)
	if p.BaseURL != supportURL {
		t.Fatalf("base_url %q", p.BaseURL)
	}
	webhook := func() string {
		var s struct {
			WebhookURL string `json:"webhook_url"`
		}
		f.owner.must("GET", "/api/projects/WEB/gitlab", nil, 200, &s)
		return s.WebhookURL
	}
	if got := webhook(); got != supportURL+"/api/webhooks/gitlab/WEB" {
		t.Errorf("webhook on the project's address: %s", got)
	}
	// the admin drops the address: the project falls back to the main URL and keeps its choice
	setExtraURLs(t, f)
	if got := webhook(); got != "http://kanban.test/api/webhooks/gitlab/WEB" {
		t.Errorf("webhook after removing the address: %s", got)
	}
	f.owner.must("GET", "/api/projects/WEB", nil, 200, &pd)
	if pd.Project.BaseURL != supportURL || len(pd.PublicURLs) != 1 {
		t.Errorf("after removing: base_url %q, choices %v", pd.Project.BaseURL, pd.PublicURLs)
	}
	setExtraURLs(t, f, supportURL)
	if got := webhook(); got != supportURL+"/api/webhooks/gitlab/WEB" {
		t.Errorf("webhook after adding the address again: %s", got)
	}
	// choosing the main URL stores "": it follows a change of the main URL
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"base_url": "http://kanban.test"}, 200, &p)
	if p.BaseURL != "" {
		t.Errorf("main URL stored as %q", p.BaseURL)
	}
}

func TestPublicURLsPerRequest(t *testing.T) {
	f := newFixture(t)
	setExtraURLs(t, f, supportURL)
	login := func(host, user string) *http.Response {
		c := f.tenv.client()
		c.host = host
		res := c.raw("POST", "/api/auth/login", strings.NewReader(`{"login":"`+user+`","password":"`+testPassword+`"}`), "application/json")
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("login on %s: %d", host, res.StatusCode)
		}
		return res
	}
	session := func(res *http.Response) *http.Cookie {
		for _, c := range res.Cookies() {
			if c.Name == auth.SessionCookie {
				return c
			}
		}
		t.Fatal("no session cookie")
		return nil
	}
	secure := func(res *http.Response) bool { return session(res).Secure }
	// the https address gets Secure cookies and HSTS, the http main address and unknown hosts not
	for host, want := range map[string]bool{"support.example.org": true, "SUPPORT.example.org:443": true, "kanban.test": false, "evil.example": false} {
		res := login(host, "mia")
		if secure(res) != want || (res.Header.Get("Strict-Transport-Security") != "") != want {
			t.Errorf("%s: secure cookie %v, HSTS %q; want %v", host, secure(res), res.Header.Get("Strict-Transport-Security"), want)
		}
	}
	// a request on host with the session of a sign-in there, cookie carried by hand (the jar
	// doesn't send a Secure cookie to the plain-http test server)
	on := func(host, user, method, path string) *http.Response {
		t.Helper()
		r, _ := http.NewRequest(method, f.srv.URL+path, nil)
		r.Host = host
		r.Header.Set("X-Requested-With", "test")
		r.AddCookie(session(login(host, user)))
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	// logging out clears the cookie with the same Secure flag
	for host, want := range map[string]bool{"support.example.org": true, "kanban.test": false} {
		res := on(host, "mia", "POST", "/api/auth/logout")
		res.Body.Close()
		var ck *http.Cookie
		for _, x := range res.Cookies() {
			if x.Name == auth.SessionCookie {
				ck = x
			}
		}
		if ck == nil || ck.MaxAge >= 0 || ck.Secure != want {
			t.Errorf("logout on %s: %+v", host, ck)
		}
	}
	// the security tab reports the address the admin is using
	for host, want := range map[string]bool{"support.example.org": true, "kanban.test": false} {
		var sec map[string]any
		res := on(host, "admin", "GET", "/api/admin/settings/security")
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		mustJSON(t, data, &sec)
		if sec["cookie_secure"] != want || sec["hsts"] != want {
			t.Errorf("security tab on %s: %v", host, sec)
		}
	}
	// a forwarded host counts only behind a trusted proxy
	req := func() *http.Response {
		r, _ := http.NewRequest("GET", f.srv.URL+"/api/setup", nil)
		r.Host = "kanban.test"
		r.Header.Set("X-Forwarded-Host", "support.example.org")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	if res := req(); res.Header.Get("Strict-Transport-Security") != "" {
		t.Error("X-Forwarded-Host honoured without a trusted proxy")
	}
	f.app.settings.ForceTrustProxy(true)
	defer f.app.settings.ForceTrustProxy(false)
	if res := req(); res.Header.Get("Strict-Transport-Security") == "" {
		t.Error("X-Forwarded-Host ignored behind a trusted proxy")
	}
}

func TestPublicURLsMCP(t *testing.T) {
	f := newFixture(t)
	setExtraURLs(t, f, supportURL)
	m := f.mcpFor(f.member)
	var out struct {
		Created struct {
			URL string `json:"url"`
		} `json:"created"`
	}
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "On the main address"}, &out)
	if out.Created.URL != "http://kanban.test/i/WEB-1" {
		t.Errorf("main address: %s", out.Created.URL)
	}
	m.host, m.origin = "support.example.org", supportURL
	m.ok("create_issue", map[string]any{"project_key": "WEB", "title": "On the support address"}, &out)
	if out.Created.URL != supportURL+"/i/WEB-2" {
		t.Errorf("further address: %s", out.Created.URL)
	}
	var proj struct {
		URL string `json:"url"`
	}
	m.ok("get_project", map[string]any{"project_key": "WEB"}, &proj)
	var up struct {
		UploadURL string `json:"upload_url"`
	}
	m.ok("create_upload_link", map[string]any{"issue_key": "WEB-2"}, &up)
	if proj.URL != supportURL+"/p/WEB/board" || !strings.HasPrefix(up.UploadURL, supportURL+"/api/uploads/") {
		t.Errorf("further address: project %s, upload %s", proj.URL, up.UploadURL)
	}
	// an unlisted host (no browser, so no Origin): links on the main address
	m.host, m.origin = "evil.example", ""
	m.ok("get_project", map[string]any{"project_key": "WEB"}, &proj)
	if proj.URL != "http://kanban.test/p/WEB/board" {
		t.Errorf("unlisted host: %s", proj.URL)
	}
	m.origin = "https://evil.example"
	if code, _, _ := m.post([]byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)); code != 403 {
		t.Errorf("foreign origin: %d", code)
	}
}

func TestPublicURLsSSO(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	setExtraURLs(t, f, supportURL)
	idp.mu.Lock()
	idp.claims = claims("sup1", "sup1@example.com", true)
	idp.mu.Unlock()
	// the state cookie is Secure (https address), the test server plain http: carry it by hand
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var state *http.Cookie
	get := func(u, host string) *http.Response {
		t.Helper()
		r, _ := http.NewRequest("GET", u, nil)
		if host != "" {
			r.Host = host
		}
		if state != nil {
			r.AddCookie(state)
		}
		res, err := hc.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res
	}
	redirectOf := func(host string) string {
		t.Helper()
		res := get(f.srv.URL+"/api/auth/oidc/start", host)
		u, _ := url.Parse(res.Header.Get("Location"))
		return u.Query().Get("redirect_uri")
	}
	// the cached provider client serves every address with its own redirect URI
	for _, c := range []struct{ host, want string }{
		{"support.example.org", supportURL}, {"", "http://kanban.test"}, {"support.example.org", supportURL},
	} {
		if got := redirectOf(c.host); got != c.want+"/api/auth/oidc/callback" {
			t.Fatalf("start on %q: redirect_uri %q", c.host, got)
		}
	}
	// and follows a new main address
	f.admin.must("PUT", "/api/admin/settings/general", map[string]any{"app_url": "https://board.example.com"}, 200, nil)
	if got := redirectOf(""); got != "https://board.example.com/api/auth/oidc/callback" {
		t.Fatalf("after changing the main address: %q", got)
	}
	f.admin.must("PUT", "/api/admin/settings/general", map[string]any{"app_url": "http://kanban.test"}, 200, nil)

	res := get(f.srv.URL+"/api/auth/oidc/start", "support.example.org")
	for _, c := range res.Cookies() {
		if c.Name == auth.OIDCStateCookie {
			state = c
		}
	}
	if state == nil || !state.Secure {
		t.Fatalf("state cookie on the https address: %+v", state)
	}
	res = get(res.Header.Get("Location"), "")
	cb, _ := url.Parse(res.Header.Get("Location"))
	if cb.Host != "support.example.org" {
		t.Fatalf("IdP sent the browser to %s", cb)
	}
	// the token exchange repeats the redirect_uri of the start: the mock IdP checks it
	res = get(f.srv.URL+cb.Path+"?"+cb.RawQuery, "support.example.org")
	if res.StatusCode != http.StatusFound || strings.Contains(res.Header.Get("Location"), "sso_error") {
		t.Fatalf("callback: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	var session, cleared *http.Cookie
	for _, c := range res.Cookies() {
		switch c.Name {
		case auth.SessionCookie:
			session = c
		case auth.OIDCStateCookie:
			cleared = c
		}
	}
	if session == nil || !session.Secure || cleared == nil || cleared.MaxAge >= 0 || !cleared.Secure {
		t.Errorf("cookies after the callback: session %+v, state %+v", session, cleared)
	}
}

// E-mails are sent without a request: their links use the project's address while it is listed.
func TestPublicURLsMails(t *testing.T) {
	f := newFixture(t, func(c *settings.Config) {
		c.SMTPHost = "smtp.invalid"
		c.SMTPFrom = "kanban@example.com"
	})
	setExtraURLs(t, f, supportURL)
	f.owner.must("PATCH", "/api/projects/WEB", map[string]any{"base_url": supportURL}, 200, nil)
	is := f.createIssue(f.owner, map[string]any{"title": "Printer"})
	time.Sleep(50 * time.Millisecond)
	out := recordMail(f)
	assign := func() mail.Message {
		t.Helper()
		if err := f.app.notify.Send(notify.Notification{Kind: "assigned", IssueID: is.ID, ActorID: f.uid["ollie"], Recipients: []int64{f.uid["mia"]}}); err != nil {
			t.Fatal(err)
		}
		msgs := drain(out)
		if len(msgs) != 1 {
			t.Fatalf("%d mails", len(msgs))
		}
		return msgs[0]
	}
	m := assign()
	for _, want := range []string{supportURL + "/i/" + is.Key, supportURL + "/profile"} {
		if !strings.Contains(m.Body, want) || !strings.Contains(m.HTML, want) {
			t.Errorf("mail lacks %q:\n%s", want, m.Body)
		}
	}
	// bundled, and the address removed before the bundle goes out: links on the main address
	if err := settings.Set(f.app.db, "email.digest_minutes", "5"); err != nil {
		t.Fatal(err)
	}
	if err := f.app.notify.Send(notify.Notification{Kind: "comment", IssueID: is.ID, ActorID: f.uid["ollie"], Detail: "x", Recipients: []int64{f.uid["mia"]}}); err != nil {
		t.Fatal(err)
	}
	setExtraURLs(t, f)
	if err := settings.Set(f.app.db, "email.digest_minutes", "0"); err != nil {
		t.Fatal(err)
	}
	if err := f.app.notify.FlushDigests(); err != nil {
		t.Fatal(err)
	}
	msgs := drain(out)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Body, "http://kanban.test/i/"+is.Key) || strings.Contains(msgs[0].Body, "support.example.org") {
		t.Fatalf("digest after removing the address: %+v", msgs)
	}
}
