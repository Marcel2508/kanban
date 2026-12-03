package app

import (
	"bytes"
	"kanban/internal/mail"
	secretbox "kanban/internal/secrets"
	"kanban/internal/settings"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

var settingsSections = []string{"general", "email", "sso", "security"}

func TestSettingsAdminOnly(t *testing.T) {
	f := newFixture(t)
	for _, c := range []*client{f.owner, f.member, f.viewer, f.outsider} {
		for _, s := range settingsSections {
			if code, _ := c.do("GET", "/api/admin/settings/"+s, nil); code != 403 {
				t.Errorf("non-admin GET %s: %d", s, code)
			}
			if code, _ := c.do("PUT", "/api/admin/settings/"+s, map[string]any{}); code != 403 {
				t.Errorf("non-admin PUT %s: %d", s, code)
			}
		}
		if code, _ := c.do("POST", "/api/admin/settings/sso/test", map[string]any{}); code != 403 {
			t.Errorf("non-admin sso test: %d", code)
		}
	}
	for _, s := range settingsSections {
		f.admin.must("GET", "/api/admin/settings/"+s, nil, 200, nil)
	}
}

func TestSettingsGeneralValidationAndUploadLimit(t *testing.T) {
	f := newFixture(t) // MaxUploadMB = 1 via env fallback
	for _, bad := range []string{"ftp://x.example", "https://x.example/sub", "javascript:alert(1)", "https://u:p@x.example", "https://x.example?a=1", "notaurl", ""} {
		if code, data := f.admin.do("PUT", "/api/admin/settings/general", map[string]any{"app_url": bad}); code != 400 {
			t.Errorf("app_url %q accepted: %d %s", bad, code, data)
		}
	}
	for _, bad := range []int{0, -1, 5000} {
		if code, _ := f.admin.do("PUT", "/api/admin/settings/general", map[string]any{"max_upload_mb": bad}); code != 400 {
			t.Errorf("max_upload_mb %d accepted", bad)
		}
	}

	issue := f.createIssue(f.member, map[string]any{"title": "with file"})
	big := map[string][]byte{"big.bin": bytes.Repeat([]byte("x"), 2<<20)}
	if code, _ := f.member.upload("/api/issues/"+issue.Key+"/attachments", big); code != 413 {
		t.Fatalf("2 MB upload with 1 MB limit: %d", code)
	}
	var g map[string]any
	f.admin.must("PUT", "/api/admin/settings/general", map[string]any{"app_url": "HTTPS://Board.Example.com/", "max_upload_mb": 3}, 200, &g)
	if g["app_url"] != "https://board.example.com" || g["app_url_source"] != "settings" || g["max_upload_mb"] != float64(3) {
		t.Fatalf("general after save: %v", g)
	}
	if code, data := f.member.upload("/api/issues/"+issue.Key+"/attachments", big); code != 201 {
		t.Fatalf("upload after raising the limit: %d %s", code, data)
	}
	var me struct {
		MaxUploadMB int `json:"max_upload_mb"`
	}
	f.member.must("GET", "/api/me", nil, 200, &me)
	if me.MaxUploadMB != 3 {
		t.Errorf("/api/me max_upload_mb = %d", me.MaxUploadMB)
	}
	// The public URL feeds links, cookie Secure and HSTS immediately.
	if got := f.app.settings.AppURL(); got != "https://board.example.com" {
		t.Errorf("appURL = %s", got)
	}
	res := f.admin.raw("GET", "/api/me", nil, "")
	res.Body.Close()
	if res.Header.Get("Strict-Transport-Security") == "" {
		t.Error("no HSTS after switching to an https public URL")
	}
	if !f.app.settings.CookieSecure(httptest.NewRequest("GET", "/", nil)) {
		t.Error("cookies not Secure with https public URL")
	}
}

func TestSettingsSecretsEncryptedAndNeverReturned(t *testing.T) {
	f := newFixture(t)
	const pw = "s3cret-Passw0rd!"
	body := map[string]any{"host": "smtp.example.com", "port": 465, "security": "tls", "user": "bot@example.com", "from": "Kanban <bot@example.com>", "password": pw}
	var got map[string]any
	f.admin.must("PUT", "/api/admin/settings/email", body, 200, &got)
	if got["password_set"] != true || got["source"] != "settings" || got["configured"] != true {
		t.Fatalf("email after save: %v", got)
	}
	_, raw := f.admin.do("GET", "/api/admin/settings/email", nil)
	if strings.Contains(string(raw), pw) {
		t.Fatal("password returned by the API")
	}
	var stored string
	if err := f.app.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, "email.smtp_password").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !secretbox.IsEncrypted(stored) || strings.Contains(stored, pw) {
		t.Fatalf("password not encrypted at rest: %q", stored)
	}
	st, err := os.Stat(f.app.settings.SecretKeyPath())
	if err != nil {
		t.Fatalf("secret.key: %v", err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Errorf("secret.key mode %v", st.Mode().Perm())
	}
	if f.app.settings.SMTP().Password != pw {
		t.Error("decrypted password differs")
	}
	// A ciphertext is bound to its setting name.
	if _, err := f.app.settings.DecryptSecret("sso.client_secret", stored); err == nil {
		t.Error("ciphertext accepted for another setting")
	}

	// Saving without a password keeps it; explicit removal clears it.
	delete(body, "password")
	body["host"] = "smtp2.example.com"
	f.admin.must("PUT", "/api/admin/settings/email", body, 200, &got)
	if f.app.settings.SMTP().Password != pw || got["password_set"] != true {
		t.Error("password lost on save without password")
	}
	body["password_remove"] = true
	f.admin.must("PUT", "/api/admin/settings/email", body, 200, &got)
	if f.app.settings.SMTP().Password != "" || got["password_set"] != false {
		t.Error("password not removed")
	}

	// OIDC client secret: same rules.
	f.admin.must("PUT", "/api/admin/settings/sso", map[string]any{"enabled": false, "issuer": "https://idp.example.com/realms/x", "client_id": "kanban", "client_secret": "cs-123456"}, 200, &got)
	if got["client_secret_set"] != true {
		t.Fatalf("sso: %v", got)
	}
	_, raw = f.admin.do("GET", "/api/admin/settings/sso", nil)
	if strings.Contains(string(raw), "cs-123456") {
		t.Fatal("client secret returned by the API")
	}

	// Validation.
	for _, bad := range []map[string]any{
		{"host": "smtp example.com"}, {"host": "smtp.example.com", "port": 70000, "from": "a@example.com"},
		{"host": "smtp.example.com", "security": "ssl", "from": "a@example.com"}, {"host": "smtp.example.com", "from": "not an address"},
		{"host": "smtp.example.com", "from": "a@example.com\r\nBcc: x@example.com"},
	} {
		if code, data := f.admin.do("PUT", "/api/admin/settings/email", bad); code != 400 {
			t.Errorf("email %v accepted: %d %s", bad, code, data)
		}
	}
}

func TestSettingsPrecedenceEnvThenDB(t *testing.T) {
	f := newFixture(t, func(c *settings.Config) {
		c.SMTPHost = "env-smtp.example.com"
		c.SMTPFrom = "env@example.com"
		c.SMTPPassword = "env-password"
		c.MaxUploadMB = 0
	})
	var e map[string]any
	f.admin.must("GET", "/api/admin/settings/email", nil, 200, &e)
	if e["source"] != "env" || e["host"] != "env-smtp.example.com" || e["password_set"] != true {
		t.Fatalf("env fallback: %v", e)
	}
	var g map[string]any
	f.admin.must("GET", "/api/admin/settings/general", nil, 200, &g)
	if g["app_url_source"] != "env" || g["max_upload_source"] != "default" || g["max_upload_mb"] != float64(settings.DefaultMaxUploadMB) {
		t.Fatalf("general sources: %v", g)
	}
	// First save takes over the env password; afterwards env is ignored for the whole section.
	f.admin.must("PUT", "/api/admin/settings/email", map[string]any{"host": "db-smtp.example.com", "from": "db@example.com", "user": ""}, 200, &e)
	s := f.app.settings.SMTP()
	if e["source"] != "settings" || s.Host != "db-smtp.example.com" || s.Password != "env-password" {
		t.Fatalf("after first save: %v / %+v", e, s)
	}
	f.app.settings.UpdateConfig(func(c *settings.Config) { c.SMTPHost = "changed-env.example.com" })
	if f.app.settings.SMTP().Host != "db-smtp.example.com" {
		t.Error("env overrides saved section")
	}
	// Clearing the host in the admin menu really disables mail (no env fallback).
	f.admin.must("PUT", "/api/admin/settings/email", map[string]any{"host": "", "from": ""}, 200, &e)
	if f.app.mailer.Configured() || e["configured"] != false {
		t.Error("mail still configured after clearing the host")
	}
}

func TestSettingsMailerUsesNewSettingsWithoutRestart(t *testing.T) {
	f := newFixture(t)
	if code, data := f.admin.do("POST", "/api/admin/test-email", map[string]any{}); code != 400 || errCode(data) != "smtp_not_configured" {
		t.Fatalf("unconfigured: %d %s", code, data)
	}
	srv := startFakeSMTP(t)
	f.admin.must("PUT", "/api/admin/settings/email", map[string]any{"host": "127.0.0.1", "port": srv.port(), "security": "none", "from": "Board <board@example.com>"}, 200, nil)
	f.admin.must("POST", "/api/admin/test-email", map[string]any{"to": "ops@example.com"}, 200, nil)
	f.admin.must("PUT", "/api/admin/theme", map[string]any{"app_name": "Teamboard"}, 200, nil)
	if err := f.app.mailer.Deliver(mail.Message{To: "x@example.com", Subject: "s", Body: "b"}); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if got := strings.Join(srv.rcpt, ","); got != "ops@example.com,x@example.com" {
		t.Fatalf("rcpts = %s", got)
	}
	if !strings.Contains(srv.data[1], "From: \"Board\" <board@example.com>") {
		t.Errorf("From header: %q", srv.data[1])
	}
}

func TestSettingsSSOLive(t *testing.T) {
	idp := newMockIdP(t)
	f := newFixture(t)
	var cfg map[string]any
	f.admin.must("GET", "/api/auth/oidc/config", nil, 200, &cfg)
	if cfg["enabled"] != false {
		t.Fatalf("sso enabled before configuration: %v", cfg)
	}
	if code, _ := f.admin.do("GET", "/api/auth/oidc/start", nil); code != 404 {
		t.Fatalf("start while SSO is off: %d", code)
	}

	// Validation.
	for _, bad := range []map[string]any{
		{"enabled": true, "issuer": "", "client_id": "x"},
		{"enabled": true, "issuer": idp.srv.URL, "client_id": ""},
		{"enabled": false, "issuer": "https://idp.example.com/#frag", "client_id": "x"},
		{"enabled": false, "issuer": "ftp://idp.example.com", "client_id": "x"},
		{"enabled": false, "issuer": idp.srv.URL, "client_id": "x", "scopes": "openid <script>"},
		{"enabled": false, "issuer": idp.srv.URL, "client_id": "x", "allowed_domains": "exa mple.com/x"},
	} {
		if code, data := f.admin.do("PUT", "/api/admin/settings/sso", bad); code != 400 {
			t.Errorf("sso %v accepted: %d %s", bad, code, data)
		}
	}

	// "Test connection" (Verbindung prüfen) — draft issuer, before saving.
	var probe map[string]any
	f.admin.must("POST", "/api/admin/settings/sso/test", map[string]any{"issuer": idp.srv.URL}, 200, &probe)
	if probe["ok"] != true || probe["token_endpoint"] == "" {
		t.Fatalf("discovery probe: %v", probe)
	}
	f.admin.must("POST", "/api/admin/settings/sso/test", map[string]any{"issuer": "http://127.0.0.1:" + itoa(int64(closedPort(t)))}, 200, &probe)
	if probe["ok"] != false || probe["error"] == "" {
		t.Fatalf("probe of a dead issuer: %v", probe)
	}

	// Enable at runtime.
	f.admin.must("PUT", "/api/admin/settings/sso", map[string]any{
		"enabled": true, "issuer": idp.srv.URL, "client_id": idp.clientID, "client_secret": idp.secret,
		"display_name": "Keycloak", "scopes": "openid email profile",
	}, 200, nil)
	f.admin.must("GET", "/api/auth/oidc/config", nil, 200, &cfg)
	if cfg["enabled"] != true || cfg["display_name"] != "Keycloak" {
		t.Fatalf("config after enabling: %v", cfg)
	}
	res := ssoLogin(t, f.tenv, idp, claims("u1", "u1@example.com", true), "/")
	if res.errorCode() != "" || res.status != 302 {
		t.Fatalf("sso login: %d %s", res.status, res.location)
	}
	if st, me := meOf(t, res.client); st != 200 || me.Email != "u1@example.com" {
		t.Fatalf("me after sso: %d %+v", st, me)
	}

	// Password-only-for-admins applies live, and disabling SSO lifts it again.
	f.admin.must("PUT", "/api/admin/settings/sso", map[string]any{"enabled": true, "issuer": idp.srv.URL, "client_id": idp.clientID, "password_login": false}, 200, nil)
	if code, data := f.member.do("POST", "/api/auth/login", map[string]any{"login": "mia", "password": testPassword}); code != 403 {
		t.Errorf("member password login while SSO-only: %d %s", code, data)
	}
	f.admin.must("PUT", "/api/admin/settings/sso", map[string]any{"enabled": false, "issuer": idp.srv.URL, "client_id": idp.clientID, "password_login": false}, 200, nil)
	f.admin.must("GET", "/api/auth/oidc/config", nil, 200, &cfg)
	if cfg["enabled"] != false || cfg["password_login"] != true {
		t.Fatalf("config after disabling: %v", cfg)
	}
	if code, _ := f.member.do("POST", "/api/auth/login", map[string]any{"login": "mia", "password": testPassword}); code != 200 {
		t.Errorf("password login after disabling SSO: %d", code)
	}
	r := httptest.NewRequest("GET", f.srv.URL+"/api/auth/oidc/start", nil)
	w := httptest.NewRecorder()
	f.app.internalHandler().ServeHTTP(w, r)
	if w.Code != 404 {
		t.Errorf("start while disabled: %d", w.Code)
	}
}

func TestSettingsTrustProxy(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.0.2.10:5555"
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	if got := f.app.settings.ClientIP(req); got != "192.0.2.10" {
		t.Fatalf("X-Forwarded-For trusted by default: %s", got)
	}
	var s map[string]any
	f.admin.must("PUT", "/api/admin/settings/security", map[string]any{"trust_proxy": true}, 200, &s)
	if s["trust_proxy"] != true || s["trust_proxy_source"] != "settings" {
		t.Fatalf("security after save: %v", s)
	}
	if got := f.app.settings.ClientIP(req); got != "203.0.113.7" {
		t.Fatalf("proxy header ignored after enabling: %s", got)
	}
	f.admin.must("PUT", "/api/admin/settings/security", map[string]any{"trust_proxy": false}, 200, nil)
	if got := f.app.settings.ClientIP(req); got != "192.0.2.10" {
		t.Fatalf("proxy header still trusted: %s", got)
	}
}

func TestSetupStoresAppURL(t *testing.T) {
	e := newEnv(t, func(c *settings.Config) { c.AppURL = "" })
	e.client().must("POST", "/api/setup", map[string]any{
		"email": "a@example.com", "username": "admin", "name": "A", "password": testPassword, "app_url": "https://Kanban.Example.org/",
	}, 201, nil)
	if got := e.app.settings.AppURL(); got != "https://kanban.example.org" {
		t.Fatalf("appURL after setup = %s", got)
	}

	// An invalid origin is ignored; an env-configured URL is never overwritten.
	e2 := newEnv(t, func(c *settings.Config) { c.AppURL = "" })
	e2.client().must("POST", "/api/setup", map[string]any{
		"email": "a@example.com", "username": "admin", "name": "A", "password": testPassword, "app_url": "javascript:alert(1)",
	}, 201, nil)
	if e2.app.settings.Get(settings.KeyAppURL) != "" {
		t.Error("invalid app_url stored")
	}
	e3 := newEnv(t)
	e3.client().must("POST", "/api/setup", map[string]any{
		"email": "a@example.com", "username": "admin", "name": "A", "password": testPassword, "app_url": "https://other.example.org",
	}, 201, nil)
	if got := e3.app.settings.AppURL(); got != "http://kanban.test" {
		t.Errorf("env APP_URL overwritten by setup: %s", got)
	}
}
