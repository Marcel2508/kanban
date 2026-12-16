package app

// Security regression suite (black-box, over HTTP against the real router).
//
// The route inventory below must mirror http.go: TestSecRouteInventoryComplete
// fails when a route is added without being classified here, so every new
// endpoint is automatically covered by the unauthenticated / CSRF / cross-project
// / role checks.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"kanban/internal/auth"
	"kanban/internal/domain"
	"kanban/internal/issues"
	"kanban/internal/settings"
	"kanban/internal/tokenutil"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// publicRoutes may be called without authentication.
var publicRoutes = []string{
	"GET /api/setup",
	"POST /api/setup", // only while no user exists
	"POST /api/auth/login",
	"POST /api/auth/logout",
	"GET /api/theme",
	"GET /api/theme/logo",
	"POST /api/webhooks/gitlab/{key}", // authenticated by per-project X-Gitlab-Token secret
	"POST /api/uploads/{ticket}",      // authenticated by the one-time upload link itself
	"GET /api/downloads/{ticket}",     // authenticated by the one-time download link itself
	"GET /api/auth/oidc/config",
	"GET /api/auth/oidc/start",
	"GET /api/auth/oidc/callback",
	"POST /api/auth/password/forgot", // same answer for every address, rate-limited
	"POST /api/auth/password/token",  // authenticated by the one-time link itself
	"POST /api/auth/password/reset",  // authenticated by the one-time link itself
}

// customerRoutes are the portal API: customer accounts only (team accounts get 404).
var customerRoutes = []string{
	"GET /api/portal/projects",
	"GET /api/portal/tickets",
	"POST /api/portal/projects/{key}/tickets",
	"GET /api/portal/tickets/{key}",
	"POST /api/portal/tickets/{key}/comments",
	"POST /api/portal/tickets/{key}/close",
	"POST /api/portal/tickets/{key}/attachments",
	"GET /api/portal/attachments/{id}",
}

// sharedRoutes are the team routes customer accounts may use too (their own profile).
var sharedRoutes = []string{
	"GET /api/me",
	"PATCH /api/me",
	"POST /api/me/password",
}

// protectedRoutes require a valid session cookie or API token.
var protectedRoutes = []string{
	"GET /api/projects/{key}/export",
	"POST /api/admin/import",
	"PUT /api/admin/theme",
	"POST /api/admin/theme/logo",
	"DELETE /api/admin/theme/logo",
	"GET /api/projects/{key}/links",
	"POST /api/issues/{key}/links",
	"PATCH /api/links/{id}",
	"DELETE /api/links/{id}",
	"GET /api/notifications",
	"POST /api/notifications/read",
	"GET /api/me/events",
	"GET /api/events",
	"GET /api/projects/{key}/gitlab",
	"PUT /api/projects/{key}/gitlab",
	"POST /api/projects/{key}/gitlab/secret",
	"GET /api/issues/{key}/refs",
	"GET /api/me",
	"PATCH /api/me",
	"POST /api/me/password",
	"GET /api/users",
	"POST /api/users",
	"PATCH /api/users/{id}",
	"DELETE /api/users/{id}",
	"GET /api/users/{id}/projects",
	"GET /api/admin/smtp",
	"POST /api/admin/test-email",
	"GET /api/admin/settings/general",
	"PUT /api/admin/settings/general",
	"GET /api/admin/settings/email",
	"PUT /api/admin/settings/email",
	"GET /api/admin/settings/sso",
	"PUT /api/admin/settings/sso",
	"POST /api/admin/settings/sso/test",
	"GET /api/admin/settings/security",
	"PUT /api/admin/settings/security",
	"GET /api/projects",
	"POST /api/projects",
	"GET /api/projects/{key}",
	"PATCH /api/projects/{key}",
	"DELETE /api/projects/{key}",
	"GET /api/projects/{key}/events",
	"POST /api/projects/{key}/lanes",
	"PUT /api/projects/{key}/lanes/order",
	"PATCH /api/lanes/{id}",
	"DELETE /api/lanes/{id}",
	"PUT /api/projects/{key}/members/{userId}",
	"DELETE /api/projects/{key}/members/{userId}",
	"POST /api/projects/{key}/sprints",
	"PATCH /api/sprints/{id}",
	"POST /api/sprints/{id}/start",
	"POST /api/sprints/{id}/complete",
	"DELETE /api/sprints/{id}",
	"POST /api/projects/{key}/issue-types",
	"PATCH /api/issue-types/{id}",
	"DELETE /api/issue-types/{id}",
	"POST /api/projects/{key}/labels",
	"PATCH /api/labels/{id}",
	"DELETE /api/labels/{id}",
	"POST /api/projects/{key}/versions",
	"PATCH /api/versions/{id}",
	"DELETE /api/versions/{id}",
	"GET /api/projects/{key}/issues",
	"POST /api/projects/{key}/issues",
	"GET /api/issues/{key}",
	"PATCH /api/issues/{key}",
	"DELETE /api/issues/{key}",
	"POST /api/issues/{key}/move",
	"POST /api/issues/{key}/clone",
	"POST /api/issues/{key}/watch",
	"DELETE /api/issues/{key}/watch",
	"POST /api/issues/{key}/comments",
	"PATCH /api/comments/{id}",
	"DELETE /api/comments/{id}",
	"POST /api/issues/{key}/attachments",
	"POST /api/issues/{key}/upload-link",
	"GET /api/attachments/{id}",
	"DELETE /api/attachments/{id}",
	"POST /api/attachments/{id}/download-link",
	"GET /api/search",
	"GET /api/me/tokens",
	"POST /api/me/tokens",
	"DELETE /api/me/tokens/{id}",
	"POST /api/users/{id}/invite",
	"POST /api/users/{id}/password-reset",
	"GET /api/customers",
	"POST /api/customers",
	"PATCH /api/customers/{id}",
	"GET /api/customers/{id}/accounts",
	"POST /api/customers/{id}/accounts",
	"POST /api/projects/{key}/customers",
	"DELETE /api/projects/{key}/customers/{customerId}",
	"PATCH /api/attachments/{id}",
	"GET /api/issues/{key}/portal",
}

// ownerOnly: project routes a plain member must not use.
var ownerOnlyRoutes = []string{
	"GET /api/projects/{key}/export",
	"PATCH /api/projects/{key}",
	"DELETE /api/projects/{key}",
	"POST /api/projects/{key}/lanes",
	"PUT /api/projects/{key}/lanes/order",
	"PATCH /api/lanes/{id}",
	"DELETE /api/lanes/{id}",
	"PUT /api/projects/{key}/members/{userId}",
	"DELETE /api/projects/{key}/members/{userId}",
	"DELETE /api/versions/{id}",
	"POST /api/projects/{key}/issue-types",
	"PATCH /api/issue-types/{id}",
	"DELETE /api/issue-types/{id}",
	"DELETE /api/labels/{id}",
	"PUT /api/projects/{key}/gitlab",
	"POST /api/projects/{key}/gitlab/secret",
	"POST /api/projects/{key}/customers",
	"DELETE /api/projects/{key}/customers/{customerId}",
}

// adminOnly: routes only global admins may use.
var adminOnlyRoutes = []string{
	"POST /api/users",
	"PATCH /api/users/{id}",
	"DELETE /api/users/{id}",
	"GET /api/users/{id}/projects",
	"GET /api/admin/smtp",
	"POST /api/admin/test-email",
	"GET /api/admin/settings/general",
	"PUT /api/admin/settings/general",
	"GET /api/admin/settings/email",
	"PUT /api/admin/settings/email",
	"GET /api/admin/settings/sso",
	"PUT /api/admin/settings/sso",
	"POST /api/admin/settings/sso/test",
	"GET /api/admin/settings/security",
	"PUT /api/admin/settings/security",
	"POST /api/projects",
	"DELETE /api/projects/{key}",
	"POST /api/admin/import",
	"GET /api/customers",
	"POST /api/customers",
	"PATCH /api/customers/{id}",
}

func splitRoute(r string) (method, pattern string) {
	m, p, _ := strings.Cut(r, " ")
	return m, p
}

func isMutating(method string) bool {
	return method != "GET" && method != "HEAD" && method != "OPTIONS"
}

func projectScoped(pattern string) bool {
	for _, p := range []string{"/api/projects/{key}", "/api/issues/", "/api/lanes/", "/api/sprints/", "/api/versions/", "/api/comments/", "/api/attachments/",
		"/api/labels/", "/api/issue-types/", "/api/links/"} {
		if strings.HasPrefix(pattern, p) {
			return true
		}
	}
	return false
}

// ---------- fixture: WEB (from newFixture) + a second project OPS ----------

type secFix struct {
	*fixture
	bea      *client // member of OPS only
	beaToken string
	issue    domain.IssueSummary // WEB issue with comment + attachment
	issue2   domain.IssueSummary
	comment  domain.Comment
	att      domain.Attachment
	sprint   domain.Sprint
	version  domain.Version
	label    domain.Label
	typ      domain.IssueType // a WEB type that is not the default
	link     domain.IssueLink
	tokenID  int64 // an admin token id
	ops      projectData
	opsIssue domain.IssueSummary
}

func newSecFixture(t *testing.T, mods ...func(*settings.Config)) *secFix {
	t.Helper()
	f := newFixture(t, mods...)
	s := &secFix{fixture: f}
	var p domain.Project
	f.admin.must("POST", "/api/projects", map[string]any{"key": "OPS", "name": "Operations"}, 201, &p)
	var u domain.User
	f.admin.must("POST", "/api/users", map[string]any{
		"email": "bea@example.com", "username": "bea", "name": "Bea", "password": testPassword,
		"projects": []map[string]any{{"project_id": p.ID, "role": "member"}},
	}, 201, &u)
	f.uid["bea"] = u.ID
	s.bea = f.login("bea", testPassword)
	s.beaToken = newToken(t, s.bea, "bea")

	s.issue = f.createIssue(f.member, map[string]any{"title": "Secret plan", "description": "classified-description"})
	s.issue2 = f.createIssue(f.member, map[string]any{"title": "Second secret"})
	f.member.must("POST", "/api/issues/"+s.issue.Key+"/comments", map[string]any{"body": "classified-comment"}, 201, &s.comment)
	st, data := f.member.upload("/api/issues/"+s.issue.Key+"/attachments", map[string][]byte{"secret.txt": []byte("classified-attachment")})
	if st != 201 {
		t.Fatalf("upload: %d %s", st, data)
	}
	var atts []domain.Attachment
	mustJSON(t, data, &atts)
	s.att = atts[0]
	f.member.must("POST", "/api/projects/WEB/sprints", map[string]any{"name": "S1"}, 201, &s.sprint)
	f.member.must("POST", "/api/projects/WEB/versions", map[string]any{"name": "1.0"}, 201, &s.version)
	f.member.must("POST", "/api/projects/WEB/labels", map[string]any{"name": "backend"}, 201, &s.label)
	f.member.must("POST", "/api/issues/"+s.issue.Key+"/links", map[string]any{"target_key": s.issue2.Key, "type": "relates"}, 201, &s.link)
	var web projectData
	f.admin.must("GET", "/api/projects/WEB", nil, 200, &web)
	for _, ty := range web.Types {
		if !ty.IsDefault {
			s.typ = ty
			break
		}
	}
	if s.typ.ID == 0 {
		t.Fatal("WEB has no non-default issue type")
	}
	var tok struct {
		Token   string          `json:"token"`
		Details domain.APIToken `json:"details"`
	}
	f.admin.must("POST", "/api/me/tokens", map[string]any{"name": "admin"}, 201, &tok)
	s.tokenID = tok.Details.ID
	s.bea.must("POST", "/api/projects/OPS/issues", map[string]any{"title": "Ops thing"}, 201, &s.opsIssue)
	s.bea.must("GET", "/api/projects/OPS", nil, 200, &s.ops)
	return s
}

// path turns a route pattern into a concrete URL pointing at WEB resources.
func (s *secFix) path(pattern string) string {
	r := strings.NewReplacer(
		"/api/users/{id}", "/api/users/"+itoa(s.uid["mia"]),
		"/api/lanes/{id}", "/api/lanes/"+itoa(s.lanes[1].ID),
		"/api/sprints/{id}", "/api/sprints/"+itoa(s.sprint.ID),
		"/api/versions/{id}", "/api/versions/"+itoa(s.version.ID),
		"/api/labels/{id}", "/api/labels/"+itoa(s.label.ID),
		"/api/issue-types/{id}", "/api/issue-types/"+itoa(s.typ.ID),
		"/api/links/{id}", "/api/links/"+itoa(s.link.ID),
		"/api/comments/{id}", "/api/comments/"+itoa(s.comment.ID),
		"/api/attachments/{id}", "/api/attachments/"+itoa(s.att.ID),
		"/api/me/tokens/{id}", "/api/me/tokens/"+itoa(s.tokenID),
		"/api/projects/{key}", "/api/projects/WEB",
		"/api/issues/{key}", "/api/issues/"+s.issue.Key,
		"{userId}", itoa(s.uid["mia"]),
	)
	p := r.Replace(pattern)
	if pattern == "/api/search" {
		p += "?q=secret"
	}
	return p
}

// rawReq sends a request with exactly the given headers (no cookie jar, no redirects).
func rawReq(t *testing.T, e *tenv, method, path string, hdr map[string]string, body []byte) (int, http.Header, []byte) {
	t.Helper()
	if body == nil && isMutating(method) && method != "DELETE" {
		body = []byte(`{}`)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	hc := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := hc.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, res.Header, data
}

func cookieOf(t *testing.T, c *client) string {
	t.Helper()
	u, _ := url.Parse(c.e.srv.URL)
	for _, ck := range c.hc.Jar.Cookies(u) {
		if ck.Name == auth.SessionCookie {
			return ck.Name + "=" + ck.Value
		}
	}
	t.Fatal("no session cookie")
	return ""
}

// noCSRF returns a copy of c that omits the X-Requested-With header.
func noCSRF(c *client) *client {
	cp := *c
	cp.csrf = false
	return &cp
}

func containsSecretText(b []byte) bool {
	return bytes.Contains(b, []byte("classified")) || bytes.Contains(b, []byte("Secret plan"))
}

// ---------- 1. route inventory ----------

func TestSecRouteInventoryComplete(t *testing.T) {
	e := newEnv(t)
	patterns := e.app.RoutePatterns()
	re := regexp.MustCompile(`^[A-Z]+ /api/`)
	inCode := map[string]bool{}
	all := map[string]bool{}
	for _, p := range patterns {
		all[p] = true
		if re.MatchString(p) {
			inCode[p] = true
		}
	}
	known := map[string]bool{}
	for _, r := range append(append(append([]string{}, publicRoutes...), protectedRoutes...), customerRoutes...) {
		known[r] = true
	}
	var missing, stale []string
	for r := range inCode {
		if !known[r] {
			missing = append(missing, r)
		}
	}
	for r := range known {
		if !inCode[r] {
			stale = append(stale, r)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	if len(missing) > 0 {
		t.Errorf("registered routes not classified in security_test.go (add to publicRoutes/protectedRoutes): %v", missing)
	}
	if len(stale) > 0 {
		t.Errorf("routes in security_test.go no longer registered: %v", stale)
	}
	for _, must := range []string{"/mcp", "/api/", "/"} {
		if !all[must] {
			t.Errorf("expected route registration missing: %s", must)
		}
	}
}

// ---------- 2. nothing protected is reachable without valid credentials ----------

func TestSecUnauthenticatedAccessDenied(t *testing.T) {
	s := newSecFixture(t)

	// expired session (row exists, expiry in the past)
	if _, err := s.app.db.Exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, '2000-01-01T00:00:00Z')`, tokenutil.Hash("expired-session"), s.uid["mia"]); err != nil {
		t.Fatal(err)
	}
	// deactivated user with a live session and token
	s.uid["dora"] = s.createUser("dora", "member")
	dora := s.login("dora", testPassword)
	doraCookie := cookieOf(t, dora)
	doraToken := newToken(t, dora, "dora")
	s.admin.must("PATCH", "/api/users/"+itoa(s.uid["dora"]), map[string]any{"is_active": false}, 200, nil)
	// revoked + expired tokens
	var rev struct {
		Token   string          `json:"token"`
		Details domain.APIToken `json:"details"`
	}
	s.member.must("POST", "/api/me/tokens", map[string]any{"name": "rev"}, 201, &rev)
	s.member.must("DELETE", "/api/me/tokens/"+itoa(rev.Details.ID), nil, 200, nil)
	expTok := newToken(t, s.member, "exp")
	if _, err := s.app.db.Exec(`UPDATE api_tokens SET expires_at = '2000-01-01T00:00:00Z' WHERE token_hash = ?`, tokenutil.Hash(expTok)); err != nil {
		t.Fatal(err)
	}
	adminCookie := cookieOf(t, s.admin)

	creds := []struct {
		name string
		hdr  map[string]string
	}{
		{"no credentials", nil},
		{"garbage cookie", map[string]string{"Cookie": "kanban_session=deadbeef"}},
		{"empty cookie", map[string]string{"Cookie": "kanban_session="}},
		{"expired session", map[string]string{"Cookie": "kanban_session=expired-session"}},
		{"deactivated user session", map[string]string{"Cookie": doraCookie}},
		{"bearer empty", map[string]string{"Authorization": "Bearer "}},
		{"bearer malformed", map[string]string{"Authorization": "Bearer not-a-token"}},
		{"bearer unknown", map[string]string{"Authorization": "Bearer kb_" + strings.Repeat("0", 48)}},
		{"bearer revoked", map[string]string{"Authorization": "Bearer " + rev.Token}},
		{"bearer expired", map[string]string{"Authorization": "Bearer " + expTok}},
		{"bearer deactivated user", map[string]string{"Authorization": "Bearer " + doraToken}},
		{"basic auth", map[string]string{"Authorization": "Basic YWRtaW46cGFzc3dvcmQxMjM="}},
		{"token in query string ignored", nil}, // see path suffix below
		// A valid admin cookie must not be used as a fallback when an invalid bearer token is present.
		{"valid cookie + invalid bearer", map[string]string{"Cookie": adminCookie, "Authorization": "Bearer kb_invalid"}},
	}
	for _, r := range append(append([]string{}, protectedRoutes...), customerRoutes...) {
		method, pattern := splitRoute(r)
		for _, c := range creds {
			hdr := map[string]string{"X-Requested-With": "test"} // so CSRF cannot mask the auth result
			for k, v := range c.hdr {
				hdr[k] = v
			}
			p := s.path(pattern)
			if c.name == "token in query string ignored" {
				sep := "?"
				if strings.Contains(p, "?") {
					sep = "&"
				}
				p += sep + "token=" + expTok + "&access_token=" + expTok
			}
			st, _, body := rawReq(t, s.tenv, method, p, hdr, nil)
			if st != 401 {
				t.Errorf("%s %s [%s]: status %d, want 401; body %.120s", method, p, c.name, st, body)
			}
			if containsSecretText(body) {
				t.Errorf("%s %s [%s]: response leaks data", method, p, c.name)
			}
		}
	}
	// nothing was changed by the unauthenticated requests
	d := s.issue // re-read as admin
	var cur domain.IssueDetail
	s.admin.must("GET", "/api/issues/"+d.Key, nil, 200, &cur)
	if cur.Title != "Secret plan" || len(cur.Comments) != 1 || len(cur.Attachments) != 1 {
		t.Errorf("data modified by unauthenticated requests: %+v", cur.IssueSummary)
	}
}

func TestSecPublicEndpointsMinimal(t *testing.T) {
	s := newSecFixture(t)
	st, _, body := rawReq(t, s.tenv, "GET", "/api/setup", nil, nil)
	var m map[string]any
	mustJSON(t, body, &m)
	for k := range m {
		if k != "needed" && k != "app_name" && k != "token_required" {
			t.Errorf("GET /api/setup exposes field %q: %s", k, body)
		}
	}
	if st != 200 || m["needed"] != false {
		t.Errorf("GET /api/setup: %d %s", st, body)
	}
	st, _, body = rawReq(t, s.tenv, "GET", "/healthz", nil, nil)
	if st != 200 || string(body) != "ok" {
		t.Errorf("/healthz: %d %q", st, body)
	}
	// unknown API routes: 404 JSON, never the SPA
	for _, p := range []string{"/api/nope", "/api/", "/api/admin", "/api/users/1/password", "/api/projects/WEB/nope"} {
		st, h, body := rawReq(t, s.tenv, "GET", p, map[string]string{"Cookie": cookieOf(t, s.admin)}, nil)
		if st != 404 && st != 405 {
			t.Errorf("%s: %d", p, st)
		}
		if strings.Contains(h.Get("Content-Type"), "html") || bytes.Contains(body, []byte("<html")) {
			t.Errorf("%s served HTML", p)
		}
	}
}

func TestSecSetupLockedAfterFirstUser(t *testing.T) {
	s := newSecFixture(t)
	for _, hdr := range []map[string]string{{"X-Requested-With": "x"}, {"X-Requested-With": "x", "Cookie": cookieOf(t, s.outsider)}} {
		st, _, body := rawReq(t, s.tenv, "POST", "/api/setup", hdr, []byte(`{"email":"evil@example.com","username":"evil","name":"Evil","password":"password123"}`))
		if st != 409 {
			t.Errorf("second setup: %d %s", st, body)
		}
	}
	var n int
	s.app.db.QueryRow(`SELECT COUNT(*) FROM users WHERE username = 'evil'`).Scan(&n)
	if n != 0 {
		t.Fatal("setup created a user after initial setup")
	}

	// Concurrent first setup: exactly one may win.
	e := newEnv(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := fmt.Sprintf(`{"email":"a%d@example.com","username":"admin%d","name":"A","password":"password123"}`, i, i)
			req, _ := http.NewRequest("POST", e.srv.URL+"/api/setup", strings.NewReader(body))
			req.Header.Set("X-Requested-With", "x")
			req.Header.Set("Content-Type", "application/json")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return
			}
			res.Body.Close()
			mu.Lock()
			codes[res.StatusCode]++
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	var admins int
	e.app.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&admins)
	if admins != 1 || codes[201] != 1 {
		t.Errorf("concurrent setup created %d users (status codes %v)", admins, codes)
	}
}

// ---------- 3. static file handler ----------

func TestSecStaticNoPathTraversal(t *testing.T) {
	e := newEnv(t)
	addr := strings.TrimPrefix(e.srv.URL, "http://")
	paths := []string{
		"/../kanban.db", "/..%2fkanban.db", "/%2e%2e/%2e%2e/etc/passwd", "/assets/../../main.go",
		"/assets/..%2f..%2fmain.go", "//etc/passwd", `/..\..\main.go`, "/%2e%2e%5c%2e%2e%5cmain.go",
		"/web/dist/index.html", "/main.go", "/go.mod", "/embed.go", "/.git/config", "/kanban.db",
		"/attachments/", "/assets/%2e%2e/%2e%2e/http.go", "/....//....//etc/passwd", "/%c0%ae%c0%ae/etc/passwd",
		"/assets/%00", "/./http.go",
	}
	markers := [][]byte{[]byte("package main"), []byte("root:"), []byte("SQLite format"), []byte("[core]"), []byte("module kanban")}
	for _, p := range paths {
		conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: kanban.test\r\nConnection: close\r\n\r\n", p)
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		raw, _ := io.ReadAll(conn)
		conn.Close()
		for _, m := range markers {
			if bytes.Contains(raw, m) {
				t.Errorf("%s leaks file content (%s)", p, m)
			}
		}
		// Whatever comes back must be the SPA shell, an embedded asset, a redirect or an error.
		res, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
		if err != nil {
			continue // malformed request rejected at the protocol level
		}
		if res.StatusCode == 200 && !strings.Contains(res.Header.Get("Content-Type"), "html") && !strings.HasPrefix(p, "/assets/") {
			t.Errorf("%s: unexpected 200 with %s", p, res.Header.Get("Content-Type"))
		}
	}
}

// ---------- 4. horizontal isolation between projects ----------

func TestSecCrossProjectIsolation(t *testing.T) {
	s := newSecFixture(t)
	beaTok := s.tenv.bearerClient(s.beaToken)
	for _, r := range protectedRoutes {
		method, pattern := splitRoute(r)
		if !projectScoped(pattern) {
			continue
		}
		p := s.path(pattern)
		for name, c := range map[string]*client{"cookie": s.bea, "token": beaTok} {
			var st int
			var body []byte
			if pattern == "/api/issues/{key}/attachments" {
				st, body = c.upload(p, map[string][]byte{"x.txt": []byte("x")})
			} else {
				var b any
				if isMutating(method) && method != "DELETE" {
					b = map[string]any{"title": "pwned", "name": "pwned", "body": "pwned", "role": "owner", "lane_id": s.lanes[0].ID, "ids": []int64{s.lanes[0].ID}}
				}
				st, body = c.do(method, p, b)
			}
			if st != 403 && st != 404 {
				t.Errorf("[%s] OPS member %s %s: status %d, want 403/404; body %.100s", name, method, p, st, body)
			}
			if containsSecretText(body) {
				t.Errorf("[%s] %s %s leaks project data", name, method, p)
			}
		}
	}
	// WEB data unchanged
	var cur domain.IssueDetail
	s.admin.must("GET", "/api/issues/"+s.issue.Key, nil, 200, &cur)
	if cur.Title != "Secret plan" || len(cur.Comments) != 1 || len(cur.Attachments) != 1 {
		t.Errorf("WEB data modified by OPS member")
	}
	var pd projectData
	s.admin.must("GET", "/api/projects/WEB", nil, 200, &pd)
	for _, m := range pd.Members {
		if m.UserID == s.uid["bea"] {
			t.Error("OPS member added themselves to WEB")
		}
	}
	labelOK, typeOK := false, false
	for _, l := range pd.Labels {
		labelOK = labelOK || (l.ID == s.label.ID && l.Name == s.label.Name)
	}
	for _, ty := range pd.Types {
		typeOK = typeOK || (ty.ID == s.typ.ID && ty.Name == s.typ.Name)
	}
	if !labelOK || !typeOK {
		t.Errorf("WEB label or issue type modified by OPS member (label %v, type %v)", labelOK, typeOK)
	}
	var links []domain.IssueLink
	s.admin.must("GET", "/api/projects/WEB/links", nil, 200, &links)
	if len(links) != 1 || links[0].ID != s.link.ID {
		t.Errorf("WEB links modified by OPS member: %+v", links)
	}

	// references to WEB objects from an OPS issue are rejected
	ops := "/api/issues/" + s.opsIssue.Key
	for _, f := range []struct {
		field string
		val   int64
	}{{"lane_id", s.lanes[0].ID}, {"sprint_id", s.sprint.ID}, {"version_id", s.version.ID}, {"parent_id", s.issue.ID}, {"assignee_id", s.uid["mia"]}} {
		if st, body := s.bea.do("PATCH", ops, map[string]any{f.field: f.val}); st != 400 {
			t.Errorf("PATCH OPS issue %s=<WEB id>: %d %s", f.field, st, body)
		}
		if st, body := s.bea.do("POST", "/api/projects/OPS/issues", map[string]any{"title": "x", f.field: f.val}); st != 400 {
			t.Errorf("create OPS issue %s=<WEB id>: %d %s", f.field, st, body)
		}
	}
	for _, f := range []string{"prev_id", "next_id"} {
		if st, body := s.bea.do("POST", ops+"/move", map[string]any{f: s.issue.ID}); st != 400 {
			t.Errorf("move %s=<WEB issue>: %d %s", f, st, body)
		}
	}
	if st, body := s.bea.do("POST", ops+"/links", map[string]any{"target_key": s.issue.Key, "type": "blocks"}); st != 400 {
		t.Errorf("link OPS issue to a WEB issue: %d %s", st, body)
	}
	if _, body := s.bea.do("GET", "/api/projects/OPS/links", nil); bytes.Contains(body, []byte("Secret plan")) || bytes.Contains(body, []byte(`"WEB-`)) {
		t.Errorf("OPS links leak WEB: %s", body)
	}
	if st, body := s.bea.do("POST", ops+"/move", map[string]any{"lane_id": s.lanes[0].ID}); st != 400 {
		t.Errorf("move lane_id=<WEB lane>: %d %s", st, body)
	}
	if st, _ := s.bea.do("PATCH", "/api/me", map[string]any{"default_project_id": s.pid}); st != 403 {
		t.Errorf("default_project_id to foreign project: %d", st)
	}

	// search never returns WEB issues
	for _, q := range []string{"secret", "classified", s.issue.Key, "secret&project=WEB"} {
		_, body := s.bea.do("GET", "/api/search?q="+url.QueryEscape(q), nil)
		if bytes.Contains(body, []byte(`"WEB-`)) {
			t.Errorf("search %q leaks WEB issues: %s", q, body)
		}
	}
	_, body := s.bea.do("GET", "/api/search?q=secret&project=WEB", nil)
	if bytes.Contains(body, []byte(`"WEB-`)) {
		t.Errorf("search with project=WEB leaks: %s", body)
	}
	// project listing
	_, body = s.bea.do("GET", "/api/projects", nil)
	if bytes.Contains(body, []byte(`"WEB"`)) {
		t.Errorf("project list leaks WEB: %s", body)
	}
}

func TestSecMCPCrossProjectAndInjection(t *testing.T) {
	s := newSecFixture(t)
	call := func(tool string, args map[string]any) (bool, []byte) {
		t.Helper()
		st, body := s.tenv.bearerClient(s.beaToken).do("POST", "/mcp", map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args},
		})
		if st != 200 {
			t.Fatalf("%s: %d %s", tool, st, body)
		}
		var r struct {
			Result struct {
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		mustJSON(t, body, &r)
		return r.Result.IsError, body
	}
	k := s.issue.Key
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"get_project", map[string]any{"project_key": "WEB"}},
		{"list_issues", map[string]any{"project_key": "WEB"}},
		{"get_issue", map[string]any{"issue_key": k}},
		{"update_issue", map[string]any{"issue_key": k, "title": "pwned"}},
		{"rank_issue", map[string]any{"issue_key": k, "position": "top"}},
		{"add_comment", map[string]any{"issue_key": k, "body": "pwned"}},
		{"delete_issue", map[string]any{"issue_key": s.issue2.Key}},
		{"create_issue", map[string]any{"project_key": "WEB", "title": "pwned"}},
		{"create_sprint", map[string]any{"project_key": "WEB"}},
		{"start_sprint", map[string]any{"project_key": "WEB", "sprint": "S1"}},
		{"complete_sprint", map[string]any{"project_key": "WEB"}},
		{"create_version", map[string]any{"project_key": "WEB", "name": "9.9"}},
		{"update_version", map[string]any{"project_key": "WEB", "version": "1.0", "released": true}},
		{"link_issues", map[string]any{"issue_key": k, "type": "relates", "other_key": s.issue2.Key}},
		{"unlink_issues", map[string]any{"issue_key": k, "other_key": s.issue2.Key}},
		// path injection into the internal API dispatch
		{"get_issue", map[string]any{"issue_key": "../me"}},
		{"get_issue", map[string]any{"issue_key": k + "/../../me"}},
		{"delete_issue", map[string]any{"issue_key": s.opsIssue.Key + "/../../me/tokens/" + itoa(s.tokenID)}},
		{"update_issue", map[string]any{"issue_key": s.opsIssue.Key + "/../../../me", "title": "x"}},
		{"get_project", map[string]any{"project_key": "../users"}},
		{"list_issues", map[string]any{"project_key": "OPS/../../users"}},
	} {
		isErr, body := call(c.tool, c.args)
		if !isErr {
			t.Errorf("MCP %s %v by OPS member succeeded: %.200s", c.tool, c.args, body)
		}
		if containsSecretText(body) {
			t.Errorf("MCP %s leaks WEB data", c.tool)
		}
	}
	for _, tool := range []string{"list_projects", "whoami"} {
		_, body := call(tool, map[string]any{})
		if bytes.Contains(body, []byte("WEB")) {
			t.Errorf("%s leaks WEB: %s", tool, body)
		}
	}
	_, body := call("search_issues", map[string]any{"query": "secret"})
	if bytes.Contains(body, []byte("WEB-")) {
		t.Errorf("search_issues leaks WEB: %s", body)
	}
	// own OPS issue is reachable (sanity: the token works)
	if isErr, body := call("get_issue", map[string]any{"issue_key": s.opsIssue.Key}); isErr {
		t.Fatalf("own issue not readable: %s", body)
	}
	var cur domain.IssueDetail
	s.admin.must("GET", "/api/issues/"+s.issue.Key, nil, 200, &cur)
	if cur.Title != "Secret plan" {
		t.Error("WEB issue modified via MCP")
	}
	var tokens []domain.APIToken
	s.admin.must("GET", "/api/me/tokens", nil, 200, &tokens)
	if len(tokens) != 1 {
		t.Error("admin token deleted via MCP path injection")
	}
}

// ---------- 5. vertical privileges ----------

func TestSecViewerCannotMutate(t *testing.T) {
	s := newSecFixture(t)
	vt := s.tenv.bearerClient(newToken(t, s.viewer, "v"))
	for _, r := range protectedRoutes {
		method, pattern := splitRoute(r)
		if !isMutating(method) || !projectScoped(pattern) || strings.HasSuffix(pattern, "/watch") || strings.HasSuffix(pattern, "/download-link") {
			continue // watching and downloading are allowed for viewers
		}
		p := s.path(pattern)
		for name, c := range map[string]*client{"cookie": s.viewer, "token": vt} {
			var st int
			var body []byte
			if strings.HasSuffix(pattern, "/attachments") {
				st, body = c.upload(p, map[string][]byte{"x.txt": []byte("x")})
			} else {
				var b any
				if method != "DELETE" {
					b = map[string]any{"title": "pwned", "name": "pwned", "body": "pwned", "role": "owner", "ids": []int64{s.lanes[0].ID}}
				}
				st, body = c.do(method, p, b)
			}
			if st != 403 {
				t.Errorf("[%s] viewer %s %s: %d, want 403; %.100s", name, method, p, st, body)
			}
		}
	}
	// via MCP
	for _, tool := range []struct {
		name string
		args map[string]any
	}{
		{"create_issue", map[string]any{"project_key": "WEB", "title": "x"}},
		{"update_issue", map[string]any{"issue_key": s.issue.Key, "title": "x"}},
		{"add_comment", map[string]any{"issue_key": s.issue.Key, "body": "x"}},
		{"delete_issue", map[string]any{"issue_key": s.issue2.Key}},
		{"rank_issue", map[string]any{"issue_key": s.issue.Key, "position": "top"}},
		{"create_version", map[string]any{"project_key": "WEB", "name": "x"}},
	} {
		_, body := vt.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool.name, "arguments": tool.args}})
		if !bytes.Contains(body, []byte(`"isError":true`)) {
			t.Errorf("viewer MCP %s succeeded: %.200s", tool.name, body)
		}
	}
}

func TestSecMemberAndNonAdminLimits(t *testing.T) {
	s := newSecFixture(t)
	for _, r := range ownerOnlyRoutes {
		method, pattern := splitRoute(r)
		var b any
		if method != "DELETE" {
			b = map[string]any{"name": "pwned", "role": "owner", "ids": []int64{s.lanes[0].ID}, "use_sprints": true}
		}
		if st, body := s.member.do(method, s.path(pattern), b); st != 403 {
			t.Errorf("member %s %s: %d, want 403; %s", method, pattern, st, body)
		}
	}
	for _, r := range adminOnlyRoutes {
		method, pattern := splitRoute(r)
		var b any
		if method != "DELETE" {
			b = map[string]any{"email": "x@example.com", "username": "xx", "name": "X", "password": "password123", "is_admin": true, "key": "ZZZ", "to": "x@example.com"}
		}
		for name, c := range map[string]*client{"owner": s.owner, "member": s.member} {
			if st, body := c.do(method, s.path(pattern), b); st != 403 {
				t.Errorf("%s %s %s: %d, want 403; %s", name, method, pattern, st, body)
			}
		}
	}
	// user directory: owners may read (to add members), plain members/outsiders may not
	if st, _ := s.member.do("GET", "/api/users", nil); st != 403 {
		t.Errorf("member GET /api/users: %d", st)
	}
	if st, _ := s.outsider.do("GET", "/api/users", nil); st != 403 {
		t.Errorf("outsider GET /api/users: %d", st)
	}
	// an owner cannot grant project access to someone and become admin; role values are validated
	if st, _ := s.owner.do("PUT", "/api/projects/WEB/members/"+itoa(s.uid["otto"]), map[string]any{"role": "admin"}); st != 400 {
		t.Errorf("invalid role accepted: %d", st)
	}
}

func TestSecMassAssignment(t *testing.T) {
	s := newSecFixture(t)
	s.member.do("PATCH", "/api/me", map[string]any{
		"is_admin": true, "is_active": true, "id": s.uid["admin"], "email": "admin@example.com",
		"username": "admin", "password_hash": "x", "role": "owner",
	})
	var me struct {
		User domain.User `json:"user"`
	}
	s.member.must("GET", "/api/me", nil, 200, &me)
	if me.User.IsAdmin || me.User.Username != "mia" || me.User.Email != "mia@example.com" || me.User.ID != s.uid["mia"] {
		t.Errorf("PATCH /api/me mass assignment: %+v", me.User)
	}
	// still able to log in with the old password
	s.login("mia", testPassword)

	var is domain.IssueSummary
	s.member.must("POST", "/api/projects/WEB/issues", map[string]any{
		"title": "mass", "reporter_id": s.uid["admin"], "project_id": 999, "number": 1, "id": 1, "rank": -1e9,
		"created_at": "2000-01-01T00:00:00Z",
	}, 201, &is)
	if is.ReporterID == nil || *is.ReporterID != s.uid["mia"] || is.ProjectID != s.pid || is.Number == 1 || is.CreatedAt == "2000-01-01T00:00:00Z" {
		t.Errorf("issue create mass assignment: %+v", is)
	}
	st, body := s.member.do("PATCH", "/api/issues/"+is.Key, map[string]any{"reporter_id": s.uid["admin"], "project_id": 999, "number": 1})
	var d domain.IssueDetail
	if st == 200 {
		mustJSON(t, body, &d)
		if *d.ReporterID != s.uid["mia"] || d.ProjectID != s.pid || d.Number != is.Number {
			t.Errorf("issue PATCH mass assignment: %+v", d.IssueSummary)
		}
	}
	// creating a user as non-admin with is_admin is refused; as admin, unknown fields are ignored
	if st, _ := s.owner.do("POST", "/api/users", map[string]any{"email": "e@example.com", "username": "eve", "name": "E", "password": "password123", "is_admin": true}); st != 403 {
		t.Errorf("owner created user: %d", st)
	}
}

// ---------- 6. CSRF & CORS ----------

func TestSecCSRFOnEveryMutation(t *testing.T) {
	s := newSecFixture(t)
	adm := noCSRF(s.admin)
	var routes []string
	for _, r := range append(append(append([]string{}, protectedRoutes...), publicRoutes...), customerRoutes...) {
		if m, _ := splitRoute(r); isMutating(m) {
			routes = append(routes, r)
		}
	}
	for _, r := range routes {
		method, pattern := splitRoute(r)
		p := s.path(pattern)
		var st int
		var body []byte
		if strings.HasPrefix(pattern, "/api/webhooks/") {
			// Webhooks are CSRF-exempt by design: they ignore cookies and authenticate
			// only with their per-project shared secret, so a session must never suffice.
			st, body = adm.do(method, p, map[string]any{})
			if st != 401 {
				t.Errorf("cookie-only %s %s must be rejected: %d %s", method, p, st, body)
			}
			continue
		}
		if strings.HasPrefix(pattern, "/api/uploads/") {
			// One-time upload links are CSRF-exempt too: they ignore cookies and only the
			// unguessable link authorizes, so a session alone must never suffice.
			st, body = adm.upload(p, map[string][]byte{"x.txt": []byte("x")})
			if st != 404 || errCode(body) != "link_invalid" {
				t.Errorf("cookie-only %s %s must be rejected: %d %s", method, p, st, body)
			}
			continue
		}
		if strings.HasSuffix(pattern, "/attachments") {
			st, body = adm.upload(p, map[string][]byte{"x.txt": []byte("x")})
		} else {
			var b any
			if method != "DELETE" {
				b = map[string]any{"title": "csrf", "name": "csrf"}
			}
			st, body = adm.do(method, p, b)
		}
		if st != 403 || errCode(body) != "csrf" {
			t.Errorf("cookie %s %s without X-Requested-With: %d %s", method, p, st, body)
		}
	}
	// classic cross-site form posts
	for _, ct := range []string{"application/x-www-form-urlencoded", "text/plain", "multipart/form-data; boundary=x"} {
		res := adm.raw("POST", "/api/projects/WEB/issues", strings.NewReader("title=csrf"), ct)
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Errorf("form post (%s) without header: %d", ct, res.StatusCode)
		}
	}
	// still logged in, nothing created
	s.admin.must("GET", "/api/me", nil, 200, nil)
	for _, i := range s.listIssues("") {
		if i.Title == "csrf" {
			t.Fatal("CSRF request created an issue")
		}
	}
}

func TestSecNoCORS(t *testing.T) {
	s := newSecFixture(t)
	ck := cookieOf(t, s.admin)
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/me"}, {"OPTIONS", "/api/me"}, {"OPTIONS", "/api/projects/WEB/issues"}, {"POST", "/api/projects/WEB/issues"},
		{"OPTIONS", "/mcp"}, {"GET", "/"}, {"GET", "/api/attachments/" + itoa(s.att.ID)},
	} {
		_, h, _ := rawReq(t, s.tenv, r.method, r.path, map[string]string{
			"Origin": "https://evil.example", "Cookie": ck,
			"Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "x-requested-with, authorization",
		}, nil)
		for k := range h {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Errorf("%s %s returns CORS header %s: %s", r.method, r.path, k, h.Get(k))
			}
		}
	}
	tok := newToken(t, s.member, "m")
	for _, origin := range []string{"https://evil.example", "null", "http://kanban.test.evil.example", "http://kanban.test:9999"} {
		st, _, _ := rawReq(t, s.tenv, "POST", "/mcp", map[string]string{"Authorization": "Bearer " + tok, "Origin": origin}, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if st != 403 {
			t.Errorf("/mcp with Origin %q: %d, want 403", origin, st)
		}
	}
	st, _, _ := rawReq(t, s.tenv, "POST", "/mcp", map[string]string{"Authorization": "Bearer " + tok, "Origin": "http://kanban.test"}, []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	if st != 200 {
		t.Errorf("/mcp with own Origin: %d", st)
	}
	// MCP never accepts the session cookie (would make it CSRF-able)
	st, _, _ = rawReq(t, s.tenv, "POST", "/mcp", map[string]string{"Cookie": ck}, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if st != 401 {
		t.Errorf("/mcp with session cookie only: %d", st)
	}
}

// ---------- 7. tokens ----------

func TestSecTokenLifecycle(t *testing.T) {
	s := newSecFixture(t)
	tok := newToken(t, s.member, "m")
	tc := s.tenv.bearerClient(tok)

	// token cannot manage tokens
	for _, r := range []struct{ m, p string }{{"POST", "/api/me/tokens"}, {"DELETE", "/api/me/tokens/" + itoa(s.tokenID)}} {
		if st, body := tc.do(r.m, r.p, map[string]any{"name": "x"}); st != 403 || errCode(body) != "session_required" {
			t.Errorf("token %s %s: %d %s", r.m, r.p, st, body)
		}
	}
	// list never contains secrets; other users' tokens are invisible and undeletable
	_, body := s.member.do("GET", "/api/me/tokens", nil)
	if bytes.Contains(body, []byte(tok)) || bytes.Contains(body, []byte(tokenutil.Hash(tok))) || bytes.Contains(body, []byte("token_hash")) {
		t.Errorf("token list leaks secret: %s", body)
	}
	if st, _ := s.member.do("DELETE", "/api/me/tokens/"+itoa(s.tokenID), nil); st != 404 {
		t.Errorf("deleting another user's token: %d", st)
	}
	var n int
	s.app.db.QueryRow(`SELECT COUNT(*) FROM api_tokens WHERE token_hash = ?`, tok).Scan(&n)
	if n != 0 {
		t.Error("plaintext token stored")
	}

	// removal from the project applies immediately
	tc.must("GET", "/api/projects/WEB", nil, 200, nil)
	s.admin.must("DELETE", "/api/projects/WEB/members/"+itoa(s.uid["mia"]), nil, 200, nil)
	if st, _ := tc.do("GET", "/api/issues/"+s.issue.Key, nil); st != 404 {
		t.Errorf("token of removed member still reads: %d", st)
	}
	s.admin.must("PUT", "/api/projects/WEB/members/"+itoa(s.uid["mia"]), map[string]any{"role": "member"}, 200, nil)

	// admin demotion applies to tokens immediately
	at := s.tenv.bearerClient(newToken(t, s.admin, "a"))
	s.uid["adam"] = s.createUser("adam", "")
	adam := s.login("adam", testPassword)
	s.admin.must("PATCH", "/api/users/"+itoa(s.uid["adam"]), map[string]any{"is_admin": true}, 200, nil)
	adamTok := s.tenv.bearerClient(newToken(t, adam, "adam"))
	adamTok.must("GET", "/api/admin/smtp", nil, 200, nil)
	at.must("PATCH", "/api/users/"+itoa(s.uid["adam"]), map[string]any{"is_admin": false}, 200, nil)
	if st, _ := adamTok.do("GET", "/api/admin/smtp", nil); st != 403 {
		t.Errorf("demoted admin's token keeps admin rights: %d", st)
	}

	// revocation is immediate
	var rv struct {
		Token   string          `json:"token"`
		Details domain.APIToken `json:"details"`
	}
	s.member.must("POST", "/api/me/tokens", map[string]any{"name": "r"}, 201, &rv)
	rc := s.tenv.bearerClient(rv.Token)
	rc.must("GET", "/api/me", nil, 200, nil)
	s.member.must("DELETE", "/api/me/tokens/"+itoa(rv.Details.ID), nil, 200, nil)
	if st, _ := rc.do("GET", "/api/me", nil); st != 401 {
		t.Errorf("revoked token works: %d", st)
	}
}

func TestSecTokenRevokedOnAdminPasswordReset(t *testing.T) {
	s := newSecFixture(t)
	tc := s.tenv.bearerClient(newToken(t, s.member, "m"))
	s.admin.must("PATCH", "/api/users/"+itoa(s.uid["mia"]), map[string]any{"password": "brandnewpass1"}, 200, nil)
	if st, _ := tc.do("GET", "/api/me", nil); st != 401 {
		t.Errorf("API token still valid after admin password reset: %d", st)
	}
}

// ---------- 8. sessions & login ----------

func TestSecSessionHandling(t *testing.T) {
	s := newSecFixture(t)
	// fixation: a pre-set cookie value is never adopted
	st, h, _ := rawReq(t, s.tenv, "POST", "/api/auth/login", map[string]string{"X-Requested-With": "x", "Cookie": "kanban_session=attacker-chosen"}, []byte(`{"login":"mia","password":"password123"}`))
	sc := h.Get("Set-Cookie")
	if st != 200 || strings.Contains(sc, "attacker-chosen") || !strings.HasPrefix(sc, auth.SessionCookie+"=") {
		t.Fatalf("login: %d %s", st, sc)
	}
	val := strings.TrimPrefix(strings.Split(sc, ";")[0], auth.SessionCookie+"=")
	if len(val) < 32 {
		t.Errorf("session token too short: %d chars", len(val))
	}
	low := strings.ToLower(sc)
	for _, flag := range []string{"httponly", "samesite=lax", "path=/"} {
		if !strings.Contains(low, flag) {
			t.Errorf("session cookie lacks %s: %s", flag, sc)
		}
	}
	var stored int
	s.app.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE token_hash = ?`, val).Scan(&stored)
	if stored != 0 {
		t.Error("session token stored in plaintext")
	}

	// Secure flag with https
	t.Setenv("APP_URL", "https://kanban.example.com")
	t.Setenv("COOKIE_SECURE", "")
	sec := newEnv(t, func(c *settings.Config) { c.CookieSecure = settings.LoadConfig().CookieSecure })
	_, h, _ = rawReq(t, sec, "POST", "/api/setup", map[string]string{"X-Requested-With": "x"}, []byte(`{"email":"a@example.com","username":"admin","name":"A","password":"password123"}`))
	if !strings.Contains(strings.ToLower(h.Get("Set-Cookie")), "secure") {
		t.Errorf("Secure flag missing for https APP_URL: %s", h.Get("Set-Cookie"))
	}

	// logout invalidates server-side
	c := s.login("mia", testPassword)
	ck := cookieOf(t, c)
	c.must("POST", "/api/auth/logout", nil, 200, nil)
	if st, _, _ := rawReq(t, s.tenv, "GET", "/api/me", map[string]string{"Cookie": ck}, nil); st != 401 {
		t.Errorf("session valid after logout: %d", st)
	}
	// password change ends other sessions
	a, b := s.login("mia", testPassword), s.login("mia", testPassword)
	a.must("POST", "/api/me/password", map[string]any{"current": testPassword, "new": "another-pass1"}, 200, nil)
	if st, _ := b.do("GET", "/api/me", nil); st != 401 {
		t.Errorf("other session alive after password change: %d", st)
	}
	a.must("GET", "/api/me", nil, 200, nil)
	// admin reset / deactivation end sessions
	s.admin.must("PATCH", "/api/users/"+itoa(s.uid["mia"]), map[string]any{"password": "reset-pass-12"}, 200, nil)
	if st, _ := a.do("GET", "/api/me", nil); st != 401 {
		t.Errorf("session alive after admin password reset: %d", st)
	}
	v := s.viewer
	s.admin.must("PATCH", "/api/users/"+itoa(s.uid["vic"]), map[string]any{"is_active": false}, 200, nil)
	if st, _ := v.do("GET", "/api/me", nil); st != 401 {
		t.Errorf("session alive after deactivation: %d", st)
	}
	if st, _ := s.tenv.client().do("POST", "/api/auth/login", map[string]any{"login": "vic", "password": testPassword}); st != 401 {
		t.Errorf("deactivated user can log in: %d", st)
	}
}

func TestSecLoginNoEnumeration(t *testing.T) {
	f := newFixture(t)
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["vic"]), map[string]any{"is_active": false}, 200, nil)
	type res struct {
		st   int
		body string
	}
	var got []res
	for _, l := range []map[string]any{
		{"login": "mia", "password": "wrong-password"},
		{"login": "nobody", "password": "wrong-password"},
		{"login": "vic", "password": testPassword}, // deactivated, correct password
		{"login": "mia@example.com", "password": "wrong-password"},
	} {
		st, body := f.tenv.client().do("POST", "/api/auth/login", l)
		got = append(got, res{st, string(body)})
	}
	for _, g := range got[1:] {
		if g != got[0] {
			t.Errorf("login responses differ (user enumeration): %+v", got)
			break
		}
	}
	st, body := f.tenv.client().do("POST", "/api/setup", map[string]any{"email": "mia@example.com", "username": "mia", "name": "x", "password": "password123"})
	if st != 409 || bytes.Contains(body, []byte("mia")) {
		t.Errorf("setup reveals existing users: %d %s", st, body)
	}
}

func TestSecLoginTimingNoEnumeration(t *testing.T) {
	e := newEnv(t)
	e.client().must("POST", "/api/setup", map[string]any{"email": "a@example.com", "username": "known", "name": "A", "password": "password123"}, 201, nil)
	median := func(login string) time.Duration {
		var ds []time.Duration
		for i := 0; i < 3; i++ {
			c := e.client()
			start := time.Now()
			c.do("POST", "/api/auth/login", map[string]any{"login": login, "password": "wrong-password"})
			ds = append(ds, time.Since(start))
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		return ds[1]
	}
	known, unknown := median("known"), median("unknown-user")
	if unknown*4 < known {
		t.Fatalf("regression: login timing reveals which accounts exist (known %v vs unknown %v): "+
			"auth.go login(): `if err != nil || bcrypt.CompareHashAndPassword(...)` short-circuits, so the dummy hash is never compared for unknown users; "+
			"fix: compute `pwOK := bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) == nil` unconditionally before the if", known, unknown)
	}
}

func TestSecLoginRateLimitNotBypassable(t *testing.T) {
	e := newEnv(t)
	e.client().must("POST", "/api/setup", map[string]any{"email": "a@example.com", "username": "known", "name": "A", "password": "password123"}, 201, nil)
	var last int
	for i := 0; i < auth.LoginMaxFails+2; i++ {
		st, _, _ := rawReq(t, e, "POST", "/api/auth/login", map[string]string{
			"X-Requested-With": "x",
			"X-Forwarded-For":  fmt.Sprintf("10.0.0.%d", i), // rotating spoofed client IPs
			"X-Real-IP":        fmt.Sprintf("10.1.0.%d", i),
		}, []byte(`{"login":"known","password":"guess"}`))
		last = st
	}
	if last != 429 {
		t.Errorf("rate limit bypassed with spoofed X-Forwarded-For (TRUST_PROXY off): last status %d", last)
	}
}

// Failed logins are remembered per account for the limiter window. The login name is
// attacker-chosen (up to the JSON body limit), so it must not be kept verbatim: 1 MB names from
// many addresses would otherwise pile up gigabytes. The per-account limit still applies.
func TestSecLoginLimiterKeysBounded(t *testing.T) {
	e := newEnv(t)
	e.client().must("POST", "/api/setup", map[string]any{"email": "a@example.com", "username": "known", "name": "A", "password": "password123"}, 201, nil)
	huge := strings.Repeat("x", 1<<20)
	for i := 0; i < 5; i++ {
		st, _, _ := rawReq(t, e, "POST", "/api/auth/login", map[string]string{"X-Requested-With": "x"},
			[]byte(`{"login":"`+huge+fmt.Sprint(i)+`","password":"guess"}`))
		if st != 401 {
			t.Fatalf("login %d: %d", i, st)
		}
	}
	if n := e.app.auth.Limiter.KeyBytes(); n > 4096 {
		t.Fatalf("limiter keeps %d bytes of keys after 5 failed logins (login names stored verbatim)", n)
	}
	// The per-account limit still counts across addresses, case-insensitively.
	e.app.settings.ForceTrustProxy(true)
	var last int
	for i := 0; i < auth.LoginMaxFailsAccount+1; i++ {
		login := "known"
		if i%2 == 1 {
			login = "KNOWN"
		}
		last, _, _ = rawReq(t, e, "POST", "/api/auth/login", map[string]string{
			"X-Requested-With": "x", "X-Forwarded-For": fmt.Sprintf("10.9.%d.%d", i/250, i%250),
		}, []byte(`{"login":"`+login+`","password":"guess"}`))
	}
	if last != 429 {
		t.Errorf("per-account limit: last status %d, want 429", last)
	}
}

// ---------- 9. attachments: no stored XSS, no header injection ----------

func TestSecAttachmentsNoActiveContent(t *testing.T) {
	s := newSecFixture(t)
	files := []struct{ name, ctype, data string }{
		{"x.html", "text/html", "<script>alert(1)</script>"},
		{"x.htm", "application/octet-stream", "<html><script>alert(1)</script>"},
		{"x.svg", "image/svg+xml", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`},
		{"x.xml", "application/xml", `<?xml version="1.0"?><x:script xmlns:x="http://www.w3.org/1999/xhtml">alert(1)</x:script>`},
		{"x.js", "application/javascript", "alert(1)"},
		{"x.png", "image/png", "<html><script>alert(1)</script>"}, // lies about its type
		{"x.txt", "text/html", "<script>alert(1)</script>"},       // client-supplied type
		{"x.pdf", "application/pdf", "%PDF-1.4 <script>alert(1)"}, // inline-able
		{`q"; filename=evil.html`, "text/plain", "hi"},            // header injection via quotes
		{"x‮gnp.html", "text/plain", "hi"},                        // RTL override
	}
	for _, f := range files {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		hdr := make(textproto.MIMEHeader)
		hdr.Set("Content-Disposition", `form-data; name="file"; filename="`+strings.ReplaceAll(f.name, `"`, `\"`)+`"`)
		hdr.Set("Content-Type", f.ctype)
		w, _ := mw.CreatePart(hdr)
		w.Write([]byte(f.data))
		mw.Close()
		res := s.admin.raw("POST", "/api/issues/"+s.issue.Key+"/attachments", &buf, mw.FormDataContentType())
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 201 {
			continue // rejecting is fine too
		}
		var atts []domain.Attachment
		mustJSON(t, body, &atts)
		for _, q := range []string{"", "?inline=1"} {
			st, h, _ := rawReq(t, s.tenv, "GET", "/api/attachments/"+itoa(atts[0].ID)+q, map[string]string{"Cookie": cookieOf(t, s.admin)}, nil)
			if st != 200 {
				t.Errorf("%q%s: %d", f.name, q, st)
				continue
			}
			ct := strings.ToLower(h.Get("Content-Type"))
			for _, bad := range []string{"html", "svg", "javascript", "xml", "ecmascript"} {
				if strings.Contains(ct, bad) {
					t.Errorf("%q%s served as active content type %q", f.name, q, ct)
				}
			}
			if h.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("%q%s without nosniff", f.name, q)
			}
			disp := h.Get("Content-Disposition")
			// exactly one parameter, no CR/LF, no quote that could end a value and start another parameter
			if strings.ContainsAny(disp, "\r\n\"") || len(strings.Split(disp, ";")) != 2 || !strings.Contains(disp, "filename*=UTF-8''") {
				t.Errorf("%q%s: unsafe Content-Disposition %q", f.name, q, disp)
			}
			if _, _, err := mime.ParseMediaType(disp); err != nil && strings.ContainsAny(f.name, "=") {
				t.Logf("note (low): Content-Disposition for %q is not strictly RFC 5987 (url.PathEscape leaves '=' unescaped): %q", f.name, disp)
			}
			if strings.HasPrefix(disp, "inline") && !strings.Contains(ct, "pdf") && !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
				t.Errorf("%q%s inline without sandbox CSP", f.name, q)
			}
		}
	}
}

// ---------- 10. errors never leak internals ----------

func TestSecErrorsDoNotLeakInternals(t *testing.T) {
	s := newSecFixture(t)
	ck := map[string]string{"Cookie": cookieOf(t, s.admin), "X-Requested-With": "x"}
	cases := []struct {
		method, path string
		body         []byte
	}{
		{"POST", "/api/projects/WEB/issues", []byte("{not json")},
		{"PATCH", "/api/issues/" + s.issue.Key, []byte(`{"lane_id":"x"}`)},
		{"PATCH", "/api/issues/" + s.issue.Key, []byte(`{"lane_id":99999999}`)},
		{"PATCH", "/api/issues/" + s.issue.Key, []byte(`{"priority":"'; DROP TABLE issues;--"}`)},
		{"GET", "/api/issues/WEB-99999999999999999999", nil},
		{"GET", "/api/attachments/abc", nil},
		{"GET", "/api/attachments/-1", nil},
		{"GET", "/api/search?q=%27%20OR%201%3D1--", nil},
		{"GET", "/api/search?q=%25%25%25_%5C", nil},
		{"GET", "/api/projects/WEB'%20OR%20'1'='1", nil},
		{"POST", "/api/projects/WEB/issues", append(append([]byte(`{"title":"`), bytes.Repeat([]byte("A"), 3<<20)...), '"', '}')},
		{"POST", "/api/projects/WEB/issues", []byte(`{"title":"x","estimate":1e400}`)},
		{"POST", "/api/projects", []byte(`{"key":"WEB","name":"dup"}`)},
		{"DELETE", "/api/lanes/" + itoa(s.lanes[0].ID) + "?move_to=abc", nil},
		{"POST", "/mcp", []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_issue","arguments":{"issue_key":"' OR 1=1"}}}`)},
	}
	tok := newToken(t, s.admin, "e")
	for _, c := range cases {
		hdr := ck
		if c.path == "/mcp" {
			hdr = map[string]string{"Authorization": "Bearer " + tok}
		}
		st, _, body := rawReq(t, s.tenv, c.method, c.path, hdr, c.body)
		if st >= 500 {
			t.Errorf("%s %.50s: %d", c.method, c.path, st)
		}
		low := bytes.ToLower(body)
		for _, leak := range []string{"sql", "sqlite", "goroutine", "panic", ".go:", "constraint failed", "syntax error", "runtime error"} {
			if bytes.Contains(low, []byte(leak)) {
				t.Errorf("%s %.50s leaks %q: %.200s", c.method, c.path, leak, body)
			}
		}
	}
	var n int
	s.app.db.QueryRow(`SELECT COUNT(*) FROM issues`).Scan(&n)
	if n == 0 {
		t.Fatal("issues table damaged")
	}
}

// ---------- 11. security headers & SSE ----------

func TestSecResponseHeaders(t *testing.T) {
	s := newSecFixture(t)
	for _, p := range []string{"/", "/p/WEB/board", "/api/me", "/api/setup"} {
		_, h, _ := rawReq(t, s.tenv, "GET", p, map[string]string{"Cookie": cookieOf(t, s.admin)}, nil)
		for k, want := range map[string]string{
			"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "same-origin",
			"Cross-Origin-Opener-Policy": "same-origin",
		} {
			if h.Get(k) != want {
				t.Errorf("%s: %s = %q, want %q", p, k, h.Get(k), want)
			}
		}
		csp := h.Get("Content-Security-Policy")
		script := ""
		for _, d := range strings.Split(csp, ";") {
			if strings.HasPrefix(strings.TrimSpace(d), "script-src") {
				script = d
			}
		}
		if csp == "" || !strings.Contains(script, "'self'") || strings.Contains(script, "unsafe-inline") || strings.Contains(script, "unsafe-eval") ||
			!strings.Contains(csp, "frame-ancestors 'none'") || !strings.Contains(csp, "object-src 'none'") {
			t.Errorf("%s: weak or missing CSP %q", p, csp)
		}
		if h.Get("Permissions-Policy") == "" {
			t.Errorf("%s: no Permissions-Policy", p)
		}
		if h.Get("Strict-Transport-Security") != "" {
			t.Errorf("%s: HSTS sent for a plain-http APP_URL", p)
		}
		if strings.HasPrefix(p, "/api/") && !strings.Contains(h.Get("Content-Type"), "json") {
			t.Errorf("%s: content type %q", p, h.Get("Content-Type"))
		}
	}
}

func TestSecEventStreamRequiresAccess(t *testing.T) {
	s := newSecFixture(t)
	for name, hdr := range map[string]map[string]string{
		"anonymous":   nil,
		"OPS member":  {"Cookie": cookieOf(t, s.bea)},
		"OPS token":   {"Authorization": "Bearer " + s.beaToken},
		"outsider":    {"Cookie": cookieOf(t, s.outsider)},
		"query token": nil,
	} {
		for _, p := range []string{"/api/projects/WEB/events", "/api/events?project=WEB"} {
			if name == "query token" {
				sep := "?"
				if strings.Contains(p, "?") {
					sep = "&"
				}
				p += sep + "token=" + s.beaToken
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			req, _ := http.NewRequestWithContext(ctx, "GET", s.srv.URL+p, nil)
			for k, v := range hdr {
				req.Header.Set(k, v)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				cancel()
				t.Fatalf("%s: %v", name, err)
			}
			if res.StatusCode == 200 || strings.Contains(res.Header.Get("Content-Type"), "event-stream") {
				t.Errorf("%s opened WEB event stream (%d)", name, res.StatusCode)
			}
			res.Body.Close()
			cancel()
		}
	}
}

func TestSecHSTSOnlyForHTTPS(t *testing.T) {
	e := newEnv(t, func(c *settings.Config) { c.AppURL = "https://kanban.example.com" })
	srv := httptestServer(t, e.app.internalHandler())
	res, err := http.Get(srv + "/api/setup")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Strict-Transport-Security"), "max-age=") {
		t.Errorf("no HSTS for https APP_URL: %q", res.Header.Get("Strict-Transport-Security"))
	}
}

// ---------- 12. setup token ----------

func TestSecSetupToken(t *testing.T) {
	e := newEnv(t, func(c *settings.Config) { c.SetupToken = "s3cret-setup" })
	var st struct {
		Needed        bool `json:"needed"`
		TokenRequired bool `json:"token_required"`
	}
	e.client().must("GET", "/api/setup", nil, 200, &st)
	if !st.Needed || !st.TokenRequired {
		t.Fatalf("setup status: %+v", st)
	}
	body := map[string]any{"email": "a@example.com", "username": "admin", "name": "A", "password": "password123"}
	for _, tok := range []any{nil, "", "wrong", "s3cret-setu", "s3cret-setup "} {
		b := map[string]any{}
		for k, v := range body {
			b[k] = v
		}
		if tok != nil {
			b["setup_token"] = tok
		}
		if code, data := e.client().do("POST", "/api/setup", b); code != 403 || errCode(data) != "setup_token" {
			t.Errorf("setup with token %v: %d %s", tok, code, data)
		}
	}
	var n int
	e.app.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	if n != 0 {
		t.Fatal("user created without valid setup token")
	}
	body["setup_token"] = "s3cret-setup"
	e.client().must("POST", "/api/setup", body, 201, nil)
	e.client().must("GET", "/api/setup", nil, 200, &st)
	if st.Needed || st.TokenRequired {
		t.Errorf("after setup: %+v", st)
	}
	// the token is single-use in effect: setup is closed afterwards
	body["username"], body["email"] = "admin2", "b@example.com"
	if code, _ := e.client().do("POST", "/api/setup", body); code != 409 {
		t.Errorf("second setup with valid token: %d", code)
	}
}

// After too many wrong setup tokens even the right one is refused: otherwise the limit would only
// change the status code of wrong guesses and never stop a brute force from succeeding.
func TestSecSetupTokenRateLimitStopsGuessing(t *testing.T) {
	e := newEnv(t, func(c *settings.Config) { c.SetupToken = "s3cret-setup" })
	body := map[string]any{"email": "a@example.com", "username": "admin", "name": "A", "password": "password123"}
	for i := 0; i < auth.LoginMaxFails; i++ {
		body["setup_token"] = fmt.Sprintf("guess-%d", i)
		if code, _ := e.client().do("POST", "/api/setup", body); code != 403 {
			t.Fatalf("wrong guess %d: %d", i, code)
		}
	}
	body["setup_token"] = "s3cret-setup"
	if code, data := e.client().do("POST", "/api/setup", body); code != 429 || errCode(data) != "too_many_attempts" {
		t.Fatalf("correct token after %d failures: %d %s (want 429)", auth.LoginMaxFails, code, data)
	}
	var n int
	e.app.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	if n != 0 {
		t.Fatal("setup succeeded while the client was blocked")
	}
}

// ---------- 13. abuse limits ----------

func TestSecAbuseLimits(t *testing.T) {
	s := newSecFixture(t)
	// password change is session-only (a leaked token cannot take over the account)
	tc := s.tenv.bearerClient(newToken(t, s.member, "m"))
	if code, data := tc.do("POST", "/api/me/password", map[string]any{"current": testPassword, "new": "takeover-pass1"}); code != 403 || errCode(data) != "session_required" {
		t.Errorf("password change via token: %d %s", code, data)
	}
	s.login("mia", testPassword) // still the old password
	// token expiry bounds
	for _, d := range []int{-1, 3651, 100000} {
		if code, _ := s.member.do("POST", "/api/me/tokens", map[string]any{"name": "x", "expires_in_days": d}); code != 400 {
			t.Errorf("expires_in_days=%d accepted: %d", d, code)
		}
	}
	// token count cap
	capHit := false
	for i := 0; i < 60; i++ {
		code, _ := s.owner.do("POST", "/api/me/tokens", map[string]any{"name": fmt.Sprintf("t%d", i)})
		if code != 201 {
			capHit = true
			break
		}
	}
	if !capHit {
		t.Error("no cap on API tokens per user")
	}
	// MCP batch cap
	var batch []map[string]any
	for i := 0; i < 50; i++ {
		batch = append(batch, map[string]any{"jsonrpc": "2.0", "id": i, "method": "ping"})
	}
	code, data := tc.do("POST", "/mcp", batch)
	var resps []json.RawMessage
	if code == 200 && json.Unmarshal(data, &resps) == nil && len(resps) == 50 {
		t.Error("MCP batch of 50 requests fully processed (no cap)")
	}
	// oversized text
	if code, data := s.member.do("POST", "/api/projects/WEB/issues", map[string]any{"title": "x", "description": strings.Repeat("a", 1_000_001)}); code != 400 {
		t.Errorf("1 MB description accepted: %d %.80s", code, data)
	}
	// per-account login limit (distributed guessing against one account)
	e := newEnv(t, func(c *settings.Config) {})
	e.client().must("POST", "/api/setup", map[string]any{"email": "a@example.com", "username": "victim", "name": "V", "password": "password123"}, 201, nil)
	e.app.settings.ForceTrustProxy(true)
	last := 0
	for i := 0; i < 40; i++ {
		st, _, _ := rawReq(t, e, "POST", "/api/auth/login", map[string]string{"X-Requested-With": "x", "X-Forwarded-For": fmt.Sprintf("10.9.%d.%d", i/250, i%250)}, []byte(`{"login":"victim","password":"guess"}`))
		last = st
	}
	if last != 429 {
		t.Errorf("no per-account login limit across many IPs: last status %d", last)
	}
}

func httptestServer(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// A search query is matched against every visible title and description (contains_word), so its
// length is capped; MCP requests (up to 32 MB) go through the same REST check.
func TestSecSearchQueryLengthCapped(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "Ümlaut search target"})
	ok := strings.Repeat("ü", issues.MaxSearchQuery)
	if code, data := f.member.do("GET", "/api/search?q="+url.QueryEscape(ok), nil); code != 200 {
		t.Fatalf("query of %d runes: %d %s", issues.MaxSearchQuery, code, data)
	}
	long := ok + "x"
	if code, data := f.member.do("GET", "/api/search?q="+url.QueryEscape(long), nil); code != 400 || errCode(data) != "too_long" {
		t.Fatalf("query of %d runes: %d %s, want 400 too_long", issues.MaxSearchQuery+1, code, data)
	}
	tok := f.tenv.bearerClient(newToken(t, f.member, "m"))
	_, body := tok.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "search_issues", "arguments": map[string]any{"query": strings.Repeat("a", 1<<20)}}})
	if !bytes.Contains(body, []byte(`"isError":true`)) || !bytes.Contains(body, []byte("too_long")) {
		t.Fatalf("MCP search with a 1 MB query: %.300s", body)
	}
}
