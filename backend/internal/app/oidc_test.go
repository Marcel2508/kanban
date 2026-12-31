package app

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"kanban/internal/auth"
	"kanban/internal/domain"
	"kanban/internal/settings"
	"kanban/internal/tokenutil"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// ---------- in-process mock OpenID Connect provider ----------

type mockIdP struct {
	t        *testing.T
	srv      *httptest.Server
	key      *rsa.PrivateKey
	clientID string
	secret   string
	issuer   string // overrides the issuer (default: the server URL)

	mu       sync.Mutex
	codes    map[string]mockGrant
	claims   map[string]any // claims for the next login (ID token)
	userinfo map[string]any // extra claims only served from /userinfo
	aud      string         // overrides the ID token audience
	nonce    *string        // overrides the ID token nonce
	tokenHit int
}

type mockGrant struct {
	nonce, challenge, redirect string
	claims                     map[string]any
}

func newMockIdP(t *testing.T) *mockIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	m := &mockIdP{t: t, key: key, clientID: "kanban", secret: "s3cret", codes: map[string]mockGrant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		base := m.srv.URL
		json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                m.iss(),
			"authorization_endpoint":                base + "/authorize",
			"token_endpoint":                        base + "/token",
			"jwks_uri":                              base + "/jwks",
			"userinfo_endpoint":                     base + "/userinfo",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
			"code_challenge_methods_supported":      []string{"S256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &m.key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != m.clientID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			http.Error(w, "bad authorize request: "+r.URL.RawQuery, 400)
			return
		}
		if !strings.Contains(q.Get("scope"), "openid") {
			http.Error(w, "missing openid scope", 400)
			return
		}
		code := tokenutil.RandomHex(8)
		m.mu.Lock()
		m.codes[code] = mockGrant{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri"), claims: m.claims}
		m.mu.Unlock()
		u, _ := url.Parse(q.Get("redirect_uri"))
		v := u.Query()
		v.Set("code", code)
		v.Set("state", q.Get("state"))
		u.RawQuery = v.Encode()
		http.Redirect(w, r, u.String(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		id, sec, ok := r.BasicAuth()
		if !ok {
			id, sec = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
		}
		m.mu.Lock()
		m.tokenHit++
		g, found := m.codes[r.PostForm.Get("code")]
		delete(m.codes, r.PostForm.Get("code"))
		m.mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		switch {
		case id != m.clientID || sec != m.secret:
			http.Error(w, `{"error":"invalid_client"}`, 401)
			return
		case !found || r.PostForm.Get("redirect_uri") != g.redirect:
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		case base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge:
			http.Error(w, `{"error":"invalid_grant","error_description":"pkce"}`, 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at-" + tokenutil.RandomHex(8), "token_type": "Bearer", "expires_in": 300,
			"id_token": m.sign(g),
		})
	})
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer at-") {
			http.Error(w, "unauthorized", 401)
			return
		}
		m.mu.Lock()
		out := map[string]any{}
		for k, v := range m.userinfo {
			out[k] = v
		}
		if sub, ok := m.claims["sub"]; ok {
			out["sub"] = sub
		}
		m.mu.Unlock()
		json.NewEncoder(w).Encode(out)
	})
	m.srv = httptest.NewServer(mux)
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockIdP) iss() string {
	if m.issuer != "" {
		return m.issuer
	}
	return m.srv.URL
}

func (m *mockIdP) sign(g mockGrant) string {
	m.t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: m.key}, (&jose.SignerOptions{}).WithHeader("kid", "k1").WithType("JWT"))
	if err != nil {
		m.t.Fatal(err)
	}
	aud := m.clientID
	if m.aud != "" {
		aud = m.aud
	}
	nonce := g.nonce
	if m.nonce != nil {
		nonce = *m.nonce
	}
	now := time.Now()
	claims := map[string]any{
		"iss": m.iss(), "aud": aud, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "nonce": nonce,
	}
	for k, v := range g.claims {
		claims[k] = v
	}
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		m.t.Fatal(err)
	}
	return raw
}

// ---------- helpers ----------

func oidcMod(idp *mockIdP) func(*settings.Config) {
	return func(c *settings.Config) {
		c.OIDCIssuer = idp.srv.URL
		c.OIDCClientID = idp.clientID
		c.OIDCClientSecret = idp.secret
		c.OIDCDisplayName = "Keycloak"
		c.OIDCScopes = []string{"openid", "email", "profile"}
		c.OIDCGroupsClaim = "groups"
	}
}

type ssoResult struct {
	status   int
	location string // final redirect after the callback
	client   *client
}

func (r ssoResult) errorCode() string {
	u, _ := url.Parse(r.location)
	return u.Query().Get("sso_error")
}

// sso runs start → IdP authorize → callback with the given ID token claims.
func ssoLogin(t *testing.T, e *tenv, idp *mockIdP, claims map[string]any, redirect string) ssoResult {
	t.Helper()
	idp.mu.Lock()
	idp.claims = claims
	idp.mu.Unlock()
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(u string) *http.Response {
		t.Helper()
		res, err := hc.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res
	}
	res := get(e.srv.URL + "/api/auth/oidc/start?redirect=" + url.QueryEscape(redirect))
	if res.StatusCode != http.StatusFound {
		t.Fatalf("start: %d", res.StatusCode)
	}
	loc := res.Header.Get("Location")
	if !strings.HasPrefix(loc, idp.srv.URL+"/authorize?") {
		return ssoResult{status: res.StatusCode, location: loc, client: &client{e: e, hc: hc, csrf: true}}
	}
	res = get(loc)
	if res.StatusCode != http.StatusFound {
		t.Fatalf("authorize: %d", res.StatusCode)
	}
	// The redirect URI points to APP_URL (http://kanban.test); send it to the test server instead.
	cb, _ := url.Parse(res.Header.Get("Location"))
	if cb.Path != "/api/auth/oidc/callback" {
		t.Fatalf("redirect_uri path %q", cb.Path)
	}
	res = get(e.srv.URL + cb.Path + "?" + cb.RawQuery)
	return ssoResult{status: res.StatusCode, location: res.Header.Get("Location"), client: &client{e: e, hc: hc, csrf: true}}
}

func meOf(t *testing.T, c *client) (int, domain.User) {
	t.Helper()
	st, data := c.do("GET", "/api/me", nil)
	var me struct {
		User domain.User `json:"user"`
	}
	if st == 200 {
		mustJSON(t, data, &me)
	}
	return st, me.User
}

func claims(sub, email string, verified bool, extra ...any) map[string]any {
	m := map[string]any{"sub": sub, "email": email, "email_verified": verified, "name": "SSO " + sub, "preferred_username": sub}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i].(string)] = extra[i+1]
	}
	return m
}

// ---------- tests ----------

func TestOIDCDisabledWhenUnconfigured(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	var cfg map[string]any
	c.must("GET", "/api/auth/oidc/config", nil, 200, &cfg)
	if cfg["enabled"] != false || cfg["password_login"] != true || cfg["display_name"] != nil {
		t.Fatalf("config: %v", cfg)
	}
	for _, p := range []string{"/api/auth/oidc/start", "/api/auth/oidc/callback?state=x&code=y"} {
		if st, _ := c.do("GET", p, nil); st != 404 {
			t.Errorf("%s: %d, want 404", p, st)
		}
	}
	// Issuer without client id is incomplete → still disabled.
	e2 := newEnv(t, func(c *settings.Config) { c.OIDCIssuer = "https://idp.example.com"; c.DisablePasswordLogin = true })
	var cfg2 map[string]any
	e2.client().must("GET", "/api/auth/oidc/config", nil, 200, &cfg2)
	if cfg2["enabled"] != false || cfg2["password_login"] != true {
		t.Fatalf("incomplete config must stay disabled and keep password login: %v", cfg2)
	}
}

func TestOIDCConfigEndpoint(t *testing.T) {
	idp := newMockIdP(t)
	e := newEnv(t, oidcMod(idp))
	var cfg map[string]any
	e.client().must("GET", "/api/auth/oidc/config", nil, 200, &cfg)
	if cfg["enabled"] != true || cfg["display_name"] != "Keycloak" || cfg["password_login"] != true || cfg["password_reset"] != false {
		t.Fatalf("config: %v", cfg)
	}
	for k := range cfg {
		if k != "enabled" && k != "display_name" && k != "password_login" && k != "password_reset" && k != "link_by_email" {
			t.Errorf("config exposes %q", k)
		}
	}
}

func TestOIDCStartRedirect(t *testing.T) {
	idp := newMockIdP(t)
	e := newEnv(t, oidcMod(idp))
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Get(e.srv.URL + "/api/auth/oidc/start")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	u, _ := url.Parse(res.Header.Get("Location"))
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || len(q.Get("state")) < 32 ||
		q.Get("redirect_uri") != "http://kanban.test/api/auth/oidc/callback" || q.Get("client_id") != "kanban" {
		t.Fatalf("authorize url: %s", u)
	}
	var ck *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == auth.OIDCStateCookie {
			ck = c
		}
	}
	if ck == nil || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Value != q.Get("state") || ck.Path != auth.OIDCCookiePath {
		t.Fatalf("state cookie: %+v", ck)
	}
	// only the hash of the state is stored
	var n int
	e.app.db.QueryRow(`SELECT COUNT(*) FROM oidc_logins WHERE state = ?`, q.Get("state")).Scan(&n)
	if n != 0 {
		t.Fatal("plaintext state stored")
	}
}

// The issuer is kept as entered and must match the provider's exactly, including a trailing slash.
func TestOIDCIssuerTrailingSlash(t *testing.T) {
	for _, reported := range []string{"", "/"} {
		idp := newMockIdP(t)
		idp.issuer = idp.srv.URL + reported
		f := newFixture(t)
		for _, configured := range []string{"", "/"} {
			issuer, match := idp.srv.URL+configured, configured == reported
			var probe, saved map[string]any
			f.admin.must("POST", "/api/admin/settings/sso/test", map[string]any{"issuer": issuer}, 200, &probe)
			if probe["ok"] != match {
				t.Errorf("reported %q, configured %q: probe %v", reported, configured, probe)
			}
			f.admin.must("PUT", "/api/admin/settings/sso", map[string]any{
				"enabled": true, "issuer": issuer, "client_id": idp.clientID, "client_secret": idp.secret,
				"scopes": "openid email profile", "auto_create": true,
			}, 200, nil)
			f.admin.must("GET", "/api/admin/settings/sso", nil, 200, &saved)
			if saved["issuer"] != issuer {
				t.Errorf("issuer %q shown as %v", issuer, saved["issuer"])
			}
			r := ssoLogin(t, f.tenv, idp, claims("slash", "slash@example.com", true), "/")
			if st, _ := meOf(t, r.client); (st == 200) != match {
				t.Errorf("reported %q, configured %q: login %d, sso_error %q", reported, configured, st, r.errorCode())
			}
		}
	}
}

func TestOIDCAutoCreatesNewUser(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	r := ssoLogin(t, f.tenv, idp, claims("kc-123", "New.Person@Example.com", true), "/p/WEB/backlog?issue=WEB-1")
	if r.status != 302 || r.location != "/p/WEB/backlog?issue=WEB-1" {
		t.Fatalf("callback: %d %q", r.status, r.location)
	}
	st, me := meOf(t, r.client)
	if st != 200 || me.Email != "new.person@example.com" || me.Username != "kc-123" || !me.SSO || me.HasPassword || me.IsAdmin {
		t.Fatalf("me: %d %+v", st, me)
	}
	// no project access by default
	var ps []domain.Project
	r.client.must("GET", "/api/projects", nil, 200, &ps)
	if len(ps) != 0 {
		t.Fatalf("new SSO user sees projects: %v", ps)
	}
	// second login maps to the same account
	r2 := ssoLogin(t, f.tenv, idp, claims("kc-123", "new.person@example.com", true), "/")
	_, me2 := meOf(t, r2.client)
	if me2.ID != me.ID {
		t.Fatalf("second login created another user: %d vs %d", me2.ID, me.ID)
	}
	// SSO-only account cannot use the password form, and has no password to change
	st, data := f.client().do("POST", "/api/auth/login", map[string]string{"login": "kc-123", "password": "!sso"})
	if st != 401 {
		t.Fatalf("password login for SSO-only account: %d %s", st, data)
	}
	st, data = r.client.do("POST", "/api/me/password", map[string]string{"current": "", "new": "password456"})
	if st != 400 || errCode(data) != "no_local_password" {
		t.Fatalf("change password: %d %s", st, data)
	}
	// admin sees the SSO badge
	var users []domain.User
	f.admin.must("GET", "/api/users", nil, 200, &users)
	found := false
	for _, u := range users {
		if u.ID == me.ID && u.SSO {
			found = true
		}
		if u.Username == "mia" && (u.SSO || !u.HasPassword) {
			t.Errorf("local user flags wrong: %+v", u)
		}
	}
	if !found {
		t.Fatal("SSO flag missing in admin user list")
	}
}

func TestOIDCUsernameCollision(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	// preferred_username "mia" already exists locally (different e-mail) → unique suffix
	r := ssoLogin(t, f.tenv, idp, claims("sub-x", "someone@other.org", true, "preferred_username", "mia"), "/")
	_, me := meOf(t, r.client)
	if me.Username != "mia2" {
		t.Fatalf("username: %q", me.Username)
	}
}

func TestOIDCLinksExistingUserByVerifiedEmail(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	r := ssoLogin(t, f.tenv, idp, claims("kc-mia", "MIA@example.com", true), "/")
	st, me := meOf(t, r.client)
	if st != 200 || me.ID != f.uid["mia"] || !me.SSO || !me.HasPassword {
		t.Fatalf("not linked to mia: %d %+v", st, me)
	}
	// the local password keeps working (break-glass not needed while password login is on)
	f.login("mia", testPassword)
	// a different subject with the same e-mail must not take over the account
	r2 := ssoLogin(t, f.tenv, idp, claims("attacker", "mia@example.com", true), "/")
	if r2.errorCode() != "sso_email_taken" {
		t.Fatalf("second identity: %q", r2.location)
	}
}

func TestOIDCUnverifiedEmailNotLinked(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	r := ssoLogin(t, f.tenv, idp, claims("evil", "mia@example.com", false), "/")
	if r.errorCode() != "sso_email_taken" {
		t.Fatalf("unverified e-mail: %q", r.location)
	}
	if st, _ := meOf(t, r.client); st != 401 {
		t.Fatalf("logged in with unverified e-mail: %d", st)
	}
	var subj *string
	f.app.db.QueryRow(`SELECT oidc_subject FROM users WHERE id = ?`, f.uid["mia"]).Scan(&subj)
	if subj != nil {
		t.Fatal("mia was linked to an unverified identity")
	}
	// OIDC_TRUST_EMAIL treats the (absent) claim as verified, e.g. for Entra ID
	f.app.settings.UpdateConfig(func(c *settings.Config) { c.OIDCTrustEmail = true })
	m := claims("entra-mia", "mia@example.com", false)
	delete(m, "email_verified")
	r = ssoLogin(t, f.tenv, idp, m, "/")
	if _, me := meOf(t, r.client); me.ID != f.uid["mia"] {
		t.Fatalf("trusted e-mail not linked: %q", r.location)
	}
}

func TestOIDCLinkingCanBeDisabled(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp), func(c *settings.Config) { c.OIDCDisableEmailLink = true })
	r := ssoLogin(t, f.tenv, idp, claims("kc-mia", "mia@example.com", true), "/")
	if r.errorCode() != "sso_email_taken" {
		t.Fatalf("linking disabled: %q", r.location)
	}
}

func TestOIDCAutoCreateDisabled(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp), func(c *settings.Config) { c.OIDCDisableAutoCreate = true })
	r := ssoLogin(t, f.tenv, idp, claims("stranger", "stranger@example.com", true), "/")
	if r.errorCode() != "sso_not_allowed" {
		t.Fatalf("auto-create disabled: %q", r.location)
	}
	// existing users still link
	r = ssoLogin(t, f.tenv, idp, claims("kc-vic", "vic@example.com", true), "/")
	if _, me := meOf(t, r.client); me.ID != f.uid["vic"] {
		t.Fatalf("existing user not linked: %q", r.location)
	}
}

func TestOIDCDomainRestriction(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp), func(c *settings.Config) { c.OIDCAllowedDomains = []string{"company.com"} })
	if r := ssoLogin(t, f.tenv, idp, claims("a", "a@gmail.com", true), "/"); r.errorCode() != "sso_domain" {
		t.Fatalf("foreign domain: %q", r.location)
	}
	if r := ssoLogin(t, f.tenv, idp, claims("b", "", true), "/"); r.errorCode() != "sso_domain" {
		t.Fatalf("missing e-mail with domain restriction: %q", r.location)
	}
	if r := ssoLogin(t, f.tenv, idp, claims("c", "c@sub.company.com.evil.io", true), "/"); r.errorCode() != "sso_domain" {
		t.Fatalf("suffix trick: %q", r.location)
	}
	r := ssoLogin(t, f.tenv, idp, claims("d", "d@Company.com", true), "/")
	if st, _ := meOf(t, r.client); st != 200 {
		t.Fatalf("allowed domain rejected: %q", r.location)
	}
}

func TestOIDCAdminGroup(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp), func(c *settings.Config) { c.OIDCAdminGroup = "kanban-admins" })
	r := ssoLogin(t, f.tenv, idp, claims("boss", "boss@example.com", true, "groups", []string{"staff", "kanban-admins"}), "/")
	if _, me := meOf(t, r.client); !me.IsAdmin {
		t.Fatal("admin group did not grant admin")
	}
	r = ssoLogin(t, f.tenv, idp, claims("pleb", "pleb@example.com", true, "groups", []string{"staff"}), "/")
	if _, me := meOf(t, r.client); me.IsAdmin {
		t.Fatal("non-member became admin")
	}
	// groups delivered only via the UserInfo endpoint (Authelia/Authentik style)
	idp.mu.Lock()
	idp.userinfo = map[string]any{"groups": []string{"kanban-admins"}}
	idp.mu.Unlock()
	r = ssoLogin(t, f.tenv, idp, map[string]any{"sub": "ui-boss", "email": "ui@example.com", "email_verified": true}, "/")
	if _, me := meOf(t, r.client); !me.IsAdmin {
		t.Fatal("admin group from userinfo ignored")
	}
}

func TestOIDCUserInfoFillsMissingClaims(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	idp.mu.Lock()
	idp.userinfo = map[string]any{"email": "only-userinfo@example.com", "email_verified": true, "name": "Ui Person", "preferred_username": "ui.person"}
	idp.mu.Unlock()
	r := ssoLogin(t, f.tenv, idp, map[string]any{"sub": "ui-1"}, "/")
	_, me := meOf(t, r.client)
	if me.Email != "only-userinfo@example.com" || me.Name != "Ui Person" || me.Username != "ui.person" {
		t.Fatalf("userinfo claims not used: %+v (%q)", me, r.location)
	}
}

func TestOIDCInactiveUserRejected(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["mia"]), map[string]any{"is_active": false}, 200, nil)
	r := ssoLogin(t, f.tenv, idp, claims("kc-mia", "mia@example.com", true), "/")
	if r.errorCode() != "sso_inactive" {
		t.Fatalf("inactive: %q", r.location)
	}
	if st, _ := meOf(t, r.client); st != 401 {
		t.Fatal("inactive user got a session")
	}
}

func TestOIDCStateIsSingleUseAndBound(t *testing.T) {
	idp := newMockIdP(t)
	e := newEnv(t, oidcMod(idp))
	idp.claims = claims("u1", "u1@example.com", true)
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, _ := hc.Get(e.srv.URL + "/api/auth/oidc/start")
	res.Body.Close()
	res, _ = hc.Get(res.Header.Get("Location"))
	res.Body.Close()
	cb, _ := url.Parse(res.Header.Get("Location"))
	callback := e.srv.URL + cb.Path + "?" + cb.RawQuery

	// a different browser (no state cookie) cannot complete the flow (login CSRF)
	other := &http.Client{CheckRedirect: hc.CheckRedirect}
	res, _ = other.Get(callback)
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Location"), "sso_error=sso_state") {
		t.Fatalf("callback without state cookie: %s", res.Header.Get("Location"))
	}
	// the legitimate browser succeeds once …
	res, _ = hc.Get(callback)
	res.Body.Close()
	if res.Header.Get("Location") != "/" {
		t.Fatalf("first callback: %s", res.Header.Get("Location"))
	}
	// … and a replay fails (state consumed, cookie cleared)
	u, _ := url.Parse(e.srv.URL + auth.OIDCCookiePath)
	jar.SetCookies(u, []*http.Cookie{{Name: auth.OIDCStateCookie, Value: cb.Query().Get("state"), Path: auth.OIDCCookiePath}})
	res, _ = hc.Get(callback)
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Location"), "sso_error=sso_state") {
		t.Fatalf("replayed callback: %s", res.Header.Get("Location"))
	}
}

func TestOIDCExpiredState(t *testing.T) {
	idp := newMockIdP(t)
	e := newEnv(t, oidcMod(idp))
	idp.claims = claims("u1", "u1@example.com", true)
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, _ := hc.Get(e.srv.URL + "/api/auth/oidc/start")
	res.Body.Close()
	old := time.Now().UTC().Add(-11 * time.Minute).Format(time.RFC3339)
	e.app.db.Exec(`UPDATE oidc_logins SET created_at = ?`, old)
	res, _ = hc.Get(res.Header.Get("Location"))
	res.Body.Close()
	cb, _ := url.Parse(res.Header.Get("Location"))
	res, _ = hc.Get(e.srv.URL + cb.Path + "?" + cb.RawQuery)
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Location"), "sso_error=sso_state") {
		t.Fatalf("expired state accepted: %s", res.Header.Get("Location"))
	}
}

func TestOIDCRejectsBadTokens(t *testing.T) {
	idp := newMockIdP(t)
	e := newEnv(t, oidcMod(idp))
	bad := "other-nonce"
	idp.nonce = &bad
	if r := ssoLogin(t, e, idp, claims("n1", "n1@example.com", true), "/"); r.errorCode() != "sso_failed" {
		t.Fatalf("nonce mismatch: %q", r.location)
	}
	idp.nonce = nil
	idp.aud = "some-other-client"
	if r := ssoLogin(t, e, idp, claims("n2", "n2@example.com", true), "/"); r.errorCode() != "sso_failed" {
		t.Fatalf("wrong audience: %q", r.location)
	}
	idp.aud = ""
	var n int
	e.app.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	if n != 0 {
		t.Fatal("user created from an invalid token")
	}
	// provider error (user cancelled) → friendly error, no token request
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, _ := hc.Get(e.srv.URL + "/api/auth/oidc/start")
	res.Body.Close()
	state, _ := url.Parse(res.Header.Get("Location"))
	before := idp.tokenHit
	res, _ = hc.Get(e.srv.URL + "/api/auth/oidc/callback?error=access_denied&state=" + state.Query().Get("state"))
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Location"), "sso_error=sso_denied") || idp.tokenHit != before {
		t.Fatalf("provider error: %s", res.Header.Get("Location"))
	}
}

func TestOIDCNoOpenRedirect(t *testing.T) {
	idp := newMockIdP(t)
	e := newEnv(t, oidcMod(idp))
	for i, target := range []string{
		"https://evil.example", "//evil.example/x", "/\\evil.example", "javascript:alert(1)",
		"/\r\nSet-Cookie:x=y", "http:/evil", "/api/auth/logout", "\\\\evil", "/ok\\@evil",
	} {
		r := ssoLogin(t, e, idp, claims("r"+itoa(int64(i)), "r"+itoa(int64(i))+"@example.com", true), target)
		if r.location != "/" {
			t.Errorf("redirect %q → %q, want /", target, r.location)
		}
	}
}

func TestOIDCPasswordLoginDisabled(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t, oidcMod(idp))
	f.app.settings.UpdateConfig(func(c *settings.Config) { c.DisablePasswordLogin = true })

	var cfg map[string]any
	f.client().must("GET", "/api/auth/oidc/config", nil, 200, &cfg)
	if cfg["password_login"] != false {
		t.Fatalf("config: %v", cfg)
	}
	c := f.client()
	for _, tc := range []struct{ login, pw string }{{"mia", testPassword}, {"mia", "wrong-password"}, {"nobody", "x"}, {"admin", "wrong-password"}} {
		st, data := c.do("POST", "/api/auth/login", map[string]string{"login": tc.login, "password": tc.pw})
		if st != 403 || errCode(data) != "password_login_disabled" {
			t.Errorf("%s/%s: %d %s", tc.login, tc.pw, st, data)
		}
	}
	// break-glass: admins with the correct password still get in
	f.login("admin", testPassword)
	// and SSO works for everyone
	r := ssoLogin(t, f.tenv, idp, claims("kc-mia", "mia@example.com", true), "/")
	if _, me := meOf(t, r.client); me.ID != f.uid["mia"] {
		t.Fatalf("sso login: %q", r.location)
	}
}

func TestOIDCProviderDown(t *testing.T) {
	idp := newMockIdP(t)
	e := newEnv(t, oidcMod(idp))
	idp.srv.Close()
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Get(e.srv.URL + "/api/auth/oidc/start")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 302 || !strings.Contains(res.Header.Get("Location"), "sso_error=sso_provider") {
		t.Fatalf("provider down: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestOIDCRateLimit(t *testing.T) {
	idp := newMockIdP(t)
	e := newEnv(t, oidcMod(idp))
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var last string
	for i := 0; i < auth.OIDCRateMax+2; i++ {
		res, err := hc.Get(e.srv.URL + "/api/auth/oidc/start")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		last = res.Header.Get("Location")
	}
	if !strings.Contains(last, "sso_error=sso_rate") {
		t.Fatalf("no rate limit: %s", last)
	}
}
