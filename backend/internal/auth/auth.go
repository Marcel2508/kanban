// Package auth handles identity: password login with brute-force limits, sessions (cookie),
// personal API tokens (Bearer), OIDC single sign-on, the first-run setup and user
// administration. CurrentUser resolves the caller of any request.
package auth

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/projects"
	"kanban/internal/ratelimit"
	"kanban/internal/realtime"
	"kanban/internal/settings"
	"kanban/internal/store"
	"kanban/internal/textx"
	"kanban/internal/tokenutil"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// SessionCookie is the name of the session cookie.
const SessionCookie = "kanban_session"

// PasswordCost is the bcrypt cost of new password hashes. Tests lower it to bcrypt.MinCost: under the race
// detector one hash at the default cost takes about half a second, and every test fixture makes several.
var PasswordCost = bcrypt.DefaultCost

// dummyHash is compared against when a login name does not exist (constant-time-ish login). It is made on
// first use, with PasswordCost, so that it takes as long as checking a real hash.
var dummyHash = sync.OnceValue(func() string {
	h, _ := bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), PasswordCost)
	return string(h)
})

const sessionTTL = 30 * 24 * time.Hour

// Login brute-force limits within the limiter's window (10 minutes).
const (
	LoginMaxFails        = 10 // per client IP
	LoginMaxFailsAccount = 30 // per account, from all IPs
)

// MaxDoneDays caps the per-user done-lane window (users.done_days; 0 = show all).
const MaxDoneDays = 365

// LimiterWindow is the sliding window for the login, setup, OIDC and webhook limits.
const LimiterWindow = 10 * time.Minute

// Site is the runtime configuration auth needs (implemented by *settings.Service).
type Site interface {
	Config() settings.Config
	AppName() string
	AppURLConfigured() bool
	CookieSecure(r *http.Request) bool
	MaxUploadMB() int64
	SSO() settings.SSOConf
	OIDCRedirectURL(r *http.Request) string
	ClientIP(r *http.Request) string
	RequestURL(r *http.Request) string // public address the request came in on
	ProjectURL(stored string) string   // address of a project's links
}

// MailStatus reports whether outgoing e-mail is configured (shown in /api/me).
type MailStatus interface {
	Configured() bool
}

// Assignments releases a deleted user's issue assignments (implemented by issues.Service).
type Assignments interface {
	// UnassignUser clears userID as assignee everywhere, recording the change as actorID,
	// and returns the affected issue keys per project ID.
	UnassignUser(q store.Querier, userID, actorID int64) (map[int64][]string, error)
}

// Service serves the auth, setup, profile and user-administration endpoints.
type Service struct {
	DB          *store.DB
	Auth        access.Authorizer
	Site        Site
	Mailer      MailStatus
	Events      realtime.Publisher
	Clock       clock.Clock
	Limiter     *ratelimit.Limiter
	Assignments Assignments
	AccountMail AccountMail // invitations and password resets

	oidcMu      sync.Mutex
	oidcClient  *oidcClient
	oidcFailure oidcFailure
}

// CurrentUser resolves the request's user from a Bearer token or the session cookie;
// nil (without error) means "not logged in".
func (svc *Service) CurrentUser(r *http.Request) (*domain.User, error) {
	if t := BearerToken(r); t != "" {
		return svc.TokenUser(t)
	}
	c, err := r.Cookie(SessionCookie)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	var uid int64
	var exp string
	err = svc.DB.QueryRow(`SELECT user_id, expires_at FROM sessions WHERE token_hash = ?`, tokenutil.Hash(c.Value)).Scan(&uid, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if exp < clock.Stamp(svc.Clock) {
		return nil, nil
	}
	u, err := access.UserByID(svc.DB, uid)
	if err != nil {
		if errors.Is(err, httpx.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if !u.IsActive {
		return nil, nil
	}
	// Sliding expiry: refresh when less than 29 days are left.
	if t, err := time.Parse(time.RFC3339, exp); err == nil && t.Sub(svc.Clock.Now()) < sessionTTL-24*time.Hour {
		_, _ = svc.DB.Exec(`UPDATE sessions SET expires_at = ? WHERE token_hash = ?`,
			svc.Clock.Now().UTC().Add(sessionTTL).Format(time.RFC3339), tokenutil.Hash(c.Value))
	}
	return u, nil
}

// StartSession creates a session for userID and sets the cookie.
func (svc *Service) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	token := tokenutil.RandomHex(32)
	exp := svc.Clock.Now().UTC().Add(sessionTTL)
	if _, err := svc.DB.Exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		tokenutil.Hash(token), userID, exp.Format(time.RFC3339)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		Secure:   svc.Site.CookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// ---------- validation ----------

var (
	usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{2,32}$`)
)

// UserInput is the request body for creating users (setup, admin).
type UserInput struct {
	Email    string `json:"email"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Password string `json:"password"`
	IsAdmin  bool   `json:"is_admin"`
	Lang     string `json:"lang"`
}

func (in *UserInput) normalize() {
	in.Email = strings.TrimSpace(in.Email)
	in.Username = strings.TrimSpace(in.Username)
	in.Name = textx.CleanName(in.Name)
	if in.Lang != "en" {
		in.Lang = "de"
	}
}

func (in *UserInput) validate() error {
	if !textx.ValidEmail(in.Email) {
		return httpx.BadRequest("invalid email")
	}
	if !usernameRe.MatchString(in.Username) {
		return httpx.BadRequest("invalid username (2-32 chars: letters, digits, _ . -)")
	}
	if in.Name == "" {
		return httpx.BadRequest("name required")
	}
	return validatePassword(in.Password)
}

func validatePassword(p string) error {
	if len(p) < 8 {
		return httpx.NewError(400, "password_too_short", "password must be at least 8 characters")
	}
	if len(p) > 72 {
		return httpx.BadRequest("password too long")
	}
	return nil
}

func hashPassword(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), PasswordCost)
	return string(b), err
}

// InsertUser creates a user with a bcrypt-hashed password (409 when email/username exist).
func (svc *Service) InsertUser(q store.Querier, in UserInput) (int64, error) {
	hash, err := hashPassword(in.Password)
	if err != nil {
		return 0, err
	}
	res, err := q.Exec(`INSERT INTO users (email, username, name, password_hash, is_admin, lang, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		in.Email, in.Username, in.Name, hash, in.IsAdmin, in.Lang, clock.Stamp(svc.Clock))
	if store.IsUniqueErr(err) {
		return 0, httpx.NewError(409, "user_exists", "email or username already in use")
	}
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ---------- setup ----------

// SetupNeeded reports whether no user exists yet (first-run setup).
func (svc *Service) SetupNeeded() (bool, error) {
	var n int
	err := svc.DB.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n == 0, err
}

// GetSetup serves GET /api/setup.
func (svc *Service) GetSetup(w http.ResponseWriter, r *http.Request) error {
	needed, err := svc.SetupNeeded()
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, map[string]any{"needed": needed, "app_name": svc.Site.AppName(), "token_required": needed && svc.Site.Config().
		SetupToken != ""})
	return nil
}

// PostSetup creates the first admin (and optionally a project) while no user exists.
func (svc *Service) PostSetup(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		UserInput
		ProjectKey  string `json:"project_key"`
		ProjectName string `json:"project_name"`
		SetupToken  string `json:"setup_token"`
		AppURL      string `json:"app_url"` // browser origin; stored when no public URL is configured yet
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if want := svc.Site.Config().SetupToken; want != "" {
		// Blocked is checked before the comparison: a blocked client must not learn (or use) a
		// correct guess, otherwise the limit would not slow down guessing at all.
		key := "setup:" + svc.Site.ClientIP(r)
		if svc.Limiter.Blocked(key, LoginMaxFails) {
			return httpx.NewError(429, "too_many_attempts", "too many failed attempts, try again later")
		}
		if subtle.ConstantTimeCompare([]byte(in.SetupToken), []byte(want)) != 1 {
			svc.Limiter.Fail(key)
			return httpx.NewError(403, "setup_token", "invalid setup token")
		}
	}
	in.normalize()
	in.IsAdmin = true
	if err := in.validate(); err != nil {
		return err
	}
	// Read before the transaction: inside it, the settings lookup would need a second pool connection.
	appURLConfigured := svc.Site.AppURLConfigured()
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return httpx.NewError(409, "setup_done", "setup already completed")
	}
	uid, err := svc.InsertUser(tx, in.UserInput)
	if err != nil {
		return err
	}
	if in.AppURL != "" && !appURLConfigured {
		if origin, err := settings.NormalizeOrigin(in.AppURL); err == nil {
			if err := settings.Set(tx, settings.KeyAppURL, origin); err != nil {
				return err
			}
		}
	}
	if strings.TrimSpace(in.ProjectName) != "" {
		pid, err := projects.Insert(tx, projects.Input{Key: in.ProjectKey, Name: in.ProjectName}, uid, in.Lang)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE users SET default_project_id = ? WHERE id = ?`, pid, uid); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := svc.StartSession(w, r, uid); err != nil {
		return err
	}
	httpx.WriteJSON(w, 201, map[string]any{"ok": true})
	return nil
}

// ---------- login ----------

// Login serves POST /api/auth/login (rate-limited per IP and account, constant-time).
func (svc *Service) Login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	ip := svc.Site.ClientIP(r)
	login := strings.TrimSpace(in.Login)
	// Per-IP limit stops single-source guessing; the (higher) per-account limit stops
	// distributed guessing against one account.
	// Hashed: the login is attacker-chosen (up to the 2 MB body limit) and the key stays in memory
	// for the limiter window.
	acct := "acct:" + tokenutil.Hash(strings.ToLower(login))
	if svc.Limiter.Blocked(ip, LoginMaxFails) || svc.Limiter.Blocked(acct, LoginMaxFailsAccount) {
		return httpx.NewError(429, "too_many_attempts", "too many failed attempts, try again later")
	}
	var id int64
	var hash string
	var active, isAdmin, isCustomer bool
	err := svc.DB.QueryRow(`SELECT id, password_hash, is_active, is_admin, customer_id IS NOT NULL FROM users WHERE email = ? OR username = ?`, login, login).
		Scan(&id, &hash, &active, &isAdmin, &isCustomer)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	usable := err == nil && !strings.HasPrefix(hash, "!")
	if !usable {
		// Unknown user or SSO-only account: still spend the bcrypt time so response
		// timing does not reveal which accounts exist.
		hash = dummyHash()
	}
	// Always run bcrypt (also for unknown logins) so timing does not reveal which accounts exist.
	pwOK := bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) == nil && usable
	if svc.Site.SSO().PasswordRestricted() && !(pwOK && active && (isAdmin || isCustomer)) {
		// Password login is switched off in favour of SSO; only admins keep it as break-glass
		// access (e.g. when the identity provider is down), and customer accounts, which never
		// use the team's provider. Same answer for every other case.
		svc.Limiter.Fail(ip)
		svc.Limiter.Fail(acct)
		return httpx.NewError(403, "password_login_disabled", "password login is disabled, use single sign-on")
	}
	if !pwOK || !active {
		svc.Limiter.Fail(ip)
		svc.Limiter.Fail(acct)
		return httpx.NewError(401, "invalid_credentials", "invalid login or password")
	}
	if err := svc.StartSession(w, r, id); err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// Logout ends the session.
func (svc *Service) Logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(SessionCookie); err == nil {
		_, _ = svc.DB.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenutil.Hash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: svc.Site.CookieSecure(r), SameSite: http.SameSiteLaxMode})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---------- me ----------

// GetMe serves GET /api/me.
func (svc *Service) GetMe(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	projects, err := access.VisibleProjects(svc.DB, u)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, map[string]any{
		"user":            u,
		"projects":        projects,
		"app_name":        svc.Site.AppName(),
		"smtp_configured": svc.Mailer.Configured(),
		"max_upload_mb":   svc.Site.MaxUploadMB(),
	})
	return nil
}

// PatchMe updates the caller's profile.
func (svc *Service) PatchMe(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		Name             *string `json:"name"`
		Lang             *string `json:"lang"`
		NotifyEmail      *bool   `json:"notify_email"`
		DoneDays         *int    `json:"done_days"`
		DefaultProjectID *int64  `json:"default_project_id"`
		ClearDefault     bool    `json:"clear_default_project"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if u.IsCustomer() && (in.DoneDays != nil || in.DefaultProjectID != nil || in.ClearDefault) {
		return httpx.BadRequest("not available for customer accounts")
	}
	if in.Name != nil {
		n := textx.CleanName(*in.Name)
		if n == "" {
			return httpx.BadRequest("name required")
		}
		if _, err := svc.DB.Exec(`UPDATE users SET name = ? WHERE id = ?`, n, u.ID); err != nil {
			return err
		}
	}
	if in.Lang != nil {
		l := "de"
		if *in.Lang == "en" {
			l = "en"
		}
		if _, err := svc.DB.Exec(`UPDATE users SET lang = ? WHERE id = ?`, l, u.ID); err != nil {
			return err
		}
	}
	if in.NotifyEmail != nil {
		if _, err := svc.DB.Exec(`UPDATE users SET notify_email = ? WHERE id = ?`, *in.NotifyEmail, u.ID); err != nil {
			return err
		}
	}
	if in.DoneDays != nil {
		if *in.DoneDays < 0 || *in.DoneDays > MaxDoneDays {
			return httpx.BadRequest("done_days must be between 0 and 365")
		}
		if _, err := svc.DB.Exec(`UPDATE users SET done_days = ? WHERE id = ?`, *in.DoneDays, u.ID); err != nil {
			return err
		}
	}
	if in.ClearDefault {
		if _, err := svc.DB.Exec(`UPDATE users SET default_project_id = NULL WHERE id = ?`, u.ID); err != nil {
			return err
		}
	} else if in.DefaultProjectID != nil {
		role, err := svc.Auth.Role(u, *in.DefaultProjectID)
		if err != nil {
			return err
		}
		if role == "" {
			return httpx.ErrForbidden
		}
		if _, err := svc.DB.Exec(`UPDATE users SET default_project_id = ? WHERE id = ?`, *in.DefaultProjectID, u.ID); err != nil {
			return err
		}
	}
	nu, err := access.UserByID(svc.DB, u.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, nu)
	return nil
}

// ChangePassword changes the caller's password (session only) and ends other sessions.
func (svc *Service) ChangePassword(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	if err := sessionOnly(r); err != nil {
		return err
	}
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var hash string
	if err := svc.DB.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, u.ID).Scan(&hash); err != nil {
		return err
	}
	if strings.HasPrefix(hash, "!") {
		return httpx.NewError(400, "no_local_password", "this account signs in via single sign-on and has no local password")
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) != nil {
		return httpx.NewError(400, "wrong_password", "current password is wrong")
	}
	if err := validatePassword(in.New); err != nil {
		return err
	}
	nh, err := hashPassword(in.New)
	if err != nil {
		return err
	}
	if _, err := svc.DB.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, nh, u.ID); err != nil {
		return err
	}
	// Open reset links are void now; log out other sessions.
	_, _ = svc.DB.Exec(`DELETE FROM user_tokens WHERE user_id = ?`, u.ID)
	cur, _ := r.Cookie(SessionCookie)
	if cur != nil {
		_, _ = svc.DB.Exec(`DELETE FROM sessions WHERE user_id = ? AND token_hash != ?`, u.ID, tokenutil.Hash(cur.Value))
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---------- users (admin) ----------

// ListUsers lists users (admins and project owners).
func (svc *Service) ListUsers(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	q := `SELECT ` + access.UserCols + ` FROM users WHERE deleted_at IS NULL`
	if !u.IsAdmin {
		// The user directory is only needed by project owners (to add members).
		var owns int
		if err := svc.DB.QueryRow(`SELECT COUNT(*) FROM project_members WHERE user_id = ? AND role = 'owner'`, u.ID).Scan(&owns); err != nil {
			return err
		}
		if owns == 0 {
			return httpx.ErrForbidden
		}
		q += ` AND is_active = 1 AND customer_id IS NULL`
	}
	rows, err := svc.DB.Query(q + ` ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*domain.User{}
	for rows.Next() {
		x, err := access.ScanUser(rows)
		if err != nil {
			return err
		}
		out = append(out, x)
	}
	httpx.WriteJSON(w, 200, out)
	return rows.Err()
}

// CreateUser creates a user (admins).
func (svc *Service) CreateUser(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		UserInput
		Projects []struct {
			ProjectID int64  `json:"project_id"`
			Role      string `json:"role"`
		} `json:"projects"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	in.normalize()
	if err := in.validate(); err != nil {
		return err
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := svc.InsertUser(tx, in.UserInput)
	if err != nil {
		return err
	}
	for _, p := range in.Projects {
		if !access.ValidRole(p.Role) {
			return httpx.BadRequest("invalid role")
		}
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM projects WHERE id = ?`, p.ProjectID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return httpx.BadRequest("invalid project")
		}
		if _, err := tx.Exec(`INSERT INTO project_members (project_id, user_id, role) VALUES (?, ?, ?)`, p.ProjectID, id, p.Role); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, p := range in.Projects {
		svc.Events.Publish(p.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	}
	nu, err := access.UserByID(svc.DB, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 201, nu)
	return nil
}

// UpdateUser edits a user (admins); deactivation or password reset revokes sessions and tokens.
func (svc *Service) UpdateUser(w http.ResponseWriter, r *http.Request, admin *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	if err := svc.existingUser(id); err != nil {
		return err
	}
	var in struct {
		Email    *string `json:"email"`
		Username *string `json:"username"`
		Name     *string `json:"name"`
		Password *string `json:"password"`
		IsAdmin  *bool   `json:"is_admin"`
		IsActive *bool   `json:"is_active"`
		Lang     *string `json:"lang"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if id == admin.ID && ((in.IsAdmin != nil && !*in.IsAdmin) || (in.IsActive != nil && !*in.IsActive)) {
		return httpx.NewError(400, "self_demote", "you cannot remove your own admin rights or deactivate yourself")
	}
	if in.IsAdmin != nil && *in.IsAdmin {
		var customer bool
		if err := svc.DB.QueryRow(`SELECT customer_id IS NOT NULL FROM users WHERE id = ?`, id).Scan(&customer); err != nil {
			return err
		}
		if customer {
			return httpx.NewError(400, "customer_account", "customer accounts cannot be admins")
		}
	}
	set := func(col string, v any) error {
		_, err := svc.DB.Exec(`UPDATE users SET `+col+` = ? WHERE id = ?`, v, id)
		if store.IsUniqueErr(err) {
			return httpx.NewError(409, "user_exists", "email or username already in use")
		}
		return err
	}
	if in.Email != nil {
		e := strings.TrimSpace(*in.Email)
		if !textx.ValidEmail(e) {
			return httpx.BadRequest("invalid email")
		}
		if err := set("email", e); err != nil {
			return err
		}
		// open invitation / reset links went to the old address
		_, _ = svc.DB.Exec(`DELETE FROM user_tokens WHERE user_id = ?`, id)
	}
	if in.Username != nil {
		un := strings.TrimSpace(*in.Username)
		if !usernameRe.MatchString(un) {
			return httpx.BadRequest("invalid username")
		}
		if err := set("username", un); err != nil {
			return err
		}
	}
	if in.Name != nil {
		n := textx.CleanName(*in.Name)
		if n == "" {
			return httpx.BadRequest("name required")
		}
		if err := set("name", n); err != nil {
			return err
		}
	}
	if in.Lang != nil {
		l := "de"
		if *in.Lang == "en" {
			l = "en"
		}
		if err := set("lang", l); err != nil {
			return err
		}
	}
	if in.IsAdmin != nil {
		if err := set("is_admin", *in.IsAdmin); err != nil {
			return err
		}
	}
	if in.IsActive != nil {
		if err := set("is_active", *in.IsActive); err != nil {
			return err
		}
		if !*in.IsActive {
			_, _ = svc.DB.Exec(`DELETE FROM sessions WHERE user_id = ?`, id)
			_, _ = svc.DB.Exec(`DELETE FROM user_tokens WHERE user_id = ?`, id)
		}
	}
	if in.Password != nil && *in.Password != "" {
		if err := validatePassword(*in.Password); err != nil {
			return err
		}
		h, err := hashPassword(*in.Password)
		if err != nil {
			return err
		}
		if err := set("password_hash", h); err != nil {
			return err
		}
		// An admin reset is the account-recovery path: end all sessions and revoke API tokens
		// and open invitation / reset links.
		_, _ = svc.DB.Exec(`DELETE FROM sessions WHERE user_id = ?`, id)
		_, _ = svc.DB.Exec(`DELETE FROM api_tokens WHERE user_id = ?`, id)
		_, _ = svc.DB.Exec(`DELETE FROM user_tokens WHERE user_id = ?`, id)
	}
	nu, err := access.UserByID(svc.DB, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, nu)
	return nil
}

// existingUser returns 404 unless id is a user that exists and is not deleted.
func (svc *Service) existingUser(id int64) error {
	var n int
	if err := svc.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE id = ? AND deleted_at IS NULL`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return httpx.ErrNotFound
	}
	return nil
}

// DeleteUser serves DELETE /api/users/{id} (admins). The account is anonymized rather than
// removed: e-mail, username, password and SSO link are cleared, sessions, API tokens,
// memberships, watches and notifications are deleted and its issues are unassigned, but the
// display name stays so comments, attachments and history still show who wrote them.
func (svc *Service) DeleteUser(w http.ResponseWriter, r *http.Request, admin *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	if id == admin.ID {
		return httpx.NewError(400, "self_delete", "you cannot delete your own account")
	}
	if err := svc.existingUser(id); err != nil {
		return err
	}
	var changed map[int64][]string
	err = svc.DB.Tx(func(tx *sql.Tx) error {
		if svc.Assignments != nil {
			var err error
			if changed, err = svc.Assignments.UnassignUser(tx, id, admin.ID); err != nil {
				return err
			}
		}
		for _, q := range []string{
			`DELETE FROM sessions WHERE user_id = ?`,
			`DELETE FROM api_tokens WHERE user_id = ?`,
			`DELETE FROM project_members WHERE user_id = ?`,
			`DELETE FROM watchers WHERE user_id = ?`,
			`DELETE FROM notifications WHERE user_id = ?`,
			`DELETE FROM issue_contacts WHERE user_id = ?`,
			`DELETE FROM user_tokens WHERE user_id = ?`,
			`DELETE FROM portal_mail WHERE user_id = ?`,
		} {
			if _, err := tx.Exec(q, id); err != nil {
				return err
			}
		}
		tag := "deleted-" + strconv.FormatInt(id, 10)
		_, err := tx.Exec(`UPDATE users SET email = ?, username = ?, password_hash = '!deleted', is_admin = 0, is_active = 0,
			default_project_id = NULL, notify_email = 0, oidc_issuer = NULL, oidc_subject = NULL, deleted_at = ? WHERE id = ?`,
			tag+"@deleted.invalid", tag, clock.Stamp(svc.Clock), id)
		if err != nil {
			return err
		}
		// A customer's name is personal data of someone outside the team: it goes too (the team's
		// names stay, so comments and history still show who wrote them).
		_, err = tx.Exec(`UPDATE users SET name = CASE lang WHEN 'en' THEN ? ELSE ? END WHERE id = ? AND customer_id IS NOT NULL`,
			formerCustomer("en"), formerCustomer("de"), id)
		return err
	})
	if err != nil {
		return err
	}
	for pid, keys := range changed {
		for _, k := range keys {
			svc.Events.Publish(pid, realtime.Event{Type: realtime.TypeIssue, IssueKey: k, ActorID: admin.ID})
		}
		svc.Events.Publish(pid, realtime.Event{Type: realtime.TypeProject, ActorID: admin.ID})
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// formerCustomer is the name a deleted customer account keeps.
func formerCustomer(lang string) string {
	if lang == "en" {
		return "Former customer"
	}
	return "Ehemaliger Kunde"
}

// UserProjects lists a user's project memberships (admins).
func (svc *Service) UserProjects(w http.ResponseWriter, r *http.Request, admin *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	rows, err := svc.DB.Query(`SELECT p.id, p.key, p.name, m.role FROM project_members m JOIN projects p ON p.id = m.project_id WHERE m.user_id = ? ORDER BY p.name`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	type pr struct {
		ProjectID int64  `json:"project_id"`
		Key       string `json:"key"`
		Name      string `json:"name"`
		Role      string `json:"role"`
	}
	out := []pr{}
	for rows.Next() {
		var p pr
		if err := rows.Scan(&p.ProjectID, &p.Key, &p.Name, &p.Role); err != nil {
			return err
		}
		out = append(out, p)
	}
	httpx.WriteJSON(w, 200, out)
	return rows.Err()
}
