package auth

import (
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/httpx"
	"kanban/internal/ratelimit"
	"kanban/internal/settings"
	"kanban/internal/store/storetest"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type fakeSite struct{}

func (fakeSite) Config() settings.Config         { return settings.Config{} }
func (fakeSite) AppName() string                 { return "Kanban" }
func (fakeSite) AppURLConfigured() bool          { return true }
func (fakeSite) CookieSecure(*http.Request) bool { return false }
func (fakeSite) MaxUploadMB() int64              { return 1 }
func (fakeSite) SSO() settings.SSOConf           { return settings.SSOConf{PasswordLogin: true} }
func (fakeSite) OIDCRedirectURL(*http.Request) string {
	return "http://kanban.test/api/auth/oidc/callback"
}
func (fakeSite) ClientIP(r *http.Request) string { return "192.0.2.1" }
func (fakeSite) RequestURL(*http.Request) string { return "http://kanban.test" }
func (fakeSite) ProjectURL(string) string        { return "http://kanban.test" }

func newService(t *testing.T) (*Service, *clock.Fake, int64) {
	t.Helper()
	db := storetest.Open(t)
	uid := storetest.User(t, db, "mia", false)
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, string(hash), uid); err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC))
	svc := &Service{DB: db, Auth: access.Checker{DB: db}, Site: fakeSite{}, Clock: clk, Limiter: ratelimit.New(LimiterWindow, clk)}
	return svc, clk, uid
}

// sessionRequest starts a session for uid and returns a request carrying its cookie.
func sessionRequest(t *testing.T, svc *Service, uid int64) *http.Request {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := svc.StartSession(rec, httptest.NewRequest("POST", "/api/auth/login", nil), uid); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/me", nil)
	for _, c := range rec.Result().Cookies() {
		r.AddCookie(c)
	}
	return r
}

func TestSessionExpiresAndSlides(t *testing.T) {
	svc, clk, uid := newService(t)
	r := sessionRequest(t, svc, uid)
	if u, err := svc.CurrentUser(r); err != nil || u == nil || u.ID != uid {
		t.Fatalf("fresh session: %v %v", u, err)
	}

	// Two days later the expiry slides forward to a full TTL again ...
	clk.Advance(48 * time.Hour)
	if u, _ := svc.CurrentUser(r); u == nil {
		t.Fatal("session lost after two days")
	}
	var exp string
	svc.DB.QueryRow(`SELECT expires_at FROM sessions`).Scan(&exp)
	if want := clk.Now().Add(sessionTTL).Format(time.RFC3339); exp != want {
		t.Fatalf("expiry not refreshed: %s, want %s", exp, want)
	}

	// ... and without activity the session ends after the TTL.
	clk.Advance(sessionTTL + time.Minute)
	if u, err := svc.CurrentUser(r); err != nil || u != nil {
		t.Fatalf("expired session still valid: %v %v", u, err)
	}
}

func TestSessionOfDeactivatedUser(t *testing.T) {
	svc, _, uid := newService(t)
	r := sessionRequest(t, svc, uid)
	if _, err := svc.DB.Exec(`UPDATE users SET is_active = 0 WHERE id = ?`, uid); err != nil {
		t.Fatal(err)
	}
	if u, err := svc.CurrentUser(r); err != nil || u != nil {
		t.Fatalf("deactivated user authenticated: %v %v", u, err)
	}
}

func TestNoCredentials(t *testing.T) {
	svc, _, _ := newService(t)
	r := httptest.NewRequest("GET", "/api/me", nil)
	r.AddCookie(&http.Cookie{Name: SessionCookie, Value: "unknown"})
	if u, err := svc.CurrentUser(r); err != nil || u != nil {
		t.Fatalf("unknown session: %v %v", u, err)
	}
}

func login(svc *Service, user, password string) error {
	r := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"login":"`+user+`","password":"`+password+`"}`))
	r.Header.Set("Content-Type", "application/json")
	return svc.Login(httptest.NewRecorder(), r)
}

func status(err error) int {
	if he, ok := err.(*httpx.Error); ok {
		return he.Status
	}
	if err == nil {
		return 200
	}
	return 500
}

func TestLoginLimiterWindow(t *testing.T) {
	svc, clk, _ := newService(t)
	for i := 0; i < LoginMaxFails; i++ {
		if st := status(login(svc, "mia", "wrong")); st != 401 {
			t.Fatalf("attempt %d: %d", i+1, st)
		}
	}
	// Blocked now, even with the right password ...
	if st := status(login(svc, "mia", "password123")); st != 429 {
		t.Fatalf("after %d failures: %d, want 429", LoginMaxFails, st)
	}
	// ... until the window has passed.
	clk.Advance(LimiterWindow + time.Second)
	if st := status(login(svc, "mia", "password123")); st != 200 {
		t.Fatalf("after the window: %d", st)
	}
}
