package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "kanban_session"

// dummyHash is compared against when a login name does not exist (constant-time-ish login).
var dummyHash = func() string {
	h, _ := bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcrypt.DefaultCost)
	return string(h)
}()

const sessionTTL = 30 * 24 * time.Hour

type User struct {
	ID               int64  `json:"id"`
	Email            string `json:"email"`
	Username         string `json:"username"`
	Name             string `json:"name"`
	IsAdmin          bool   `json:"is_admin"`
	IsActive         bool   `json:"is_active"`
	Lang             string `json:"lang"`
	DefaultProjectID *int64 `json:"default_project_id"`
	NotifyEmail      bool   `json:"notify_email"`
	CreatedAt        string `json:"created_at"`
	SSO              bool   `json:"sso"`          // linked to an OIDC identity
	HasPassword      bool   `json:"has_password"` // has a usable local password
}

const userCols = `id, email, username, name, is_admin, is_active, lang, default_project_id, notify_email, created_at, (oidc_subject IS NOT NULL), (substr(password_hash, 1, 1) != '!')`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var def sql.NullInt64
	if err := row.Scan(&u.ID, &u.Email, &u.Username, &u.Name, &u.IsAdmin, &u.IsActive, &u.Lang, &def, &u.NotifyEmail, &u.CreatedAt, &u.SSO, &u.HasPassword); err != nil {
		return nil, err
	}
	u.DefaultProjectID = nullInt(def)
	return &u, nil
}

func (a *App) userByID(q querier, id int64) (*User, error) {
	u, err := scanUser(q.QueryRow(`SELECT `+userCols+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	return u, err
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func (a *App) currentUser(r *http.Request) (*User, error) {
	if t := bearerToken(r); t != "" {
		return a.tokenUser(t)
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	var uid int64
	var exp string
	err = a.db.QueryRow(`SELECT user_id, expires_at FROM sessions WHERE token_hash = ?`, hashToken(c.Value)).Scan(&uid, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if exp < nowStr() {
		return nil, nil
	}
	u, err := a.userByID(a.db, uid)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if !u.IsActive {
		return nil, nil
	}
	// Sliding expiry: refresh when less than 29 days are left.
	if t, err := time.Parse(time.RFC3339, exp); err == nil && time.Until(t) < sessionTTL-24*time.Hour {
		_, _ = a.db.Exec(`UPDATE sessions SET expires_at = ? WHERE token_hash = ?`,
			time.Now().UTC().Add(sessionTTL).Format(time.RFC3339), hashToken(c.Value))
	}
	return u, nil
}

func (a *App) startSession(w http.ResponseWriter, userID int64) error {
	token := randomHex(32)
	exp := time.Now().UTC().Add(sessionTTL)
	if _, err := a.db.Exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		hashToken(token), userID, exp.Format(time.RFC3339)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		Secure:   a.cookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// ---------- validation ----------

var (
	usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{2,32}$`)
	emailRe    = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

type userInput struct {
	Email    string `json:"email"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Password string `json:"password"`
	IsAdmin  bool   `json:"is_admin"`
	Lang     string `json:"lang"`
}

// cleanName makes display names single-line, strips control characters and caps the length.
// Names end up in e-mail subjects, logs and the UI.
func cleanName(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100])
	}
	return s
}

func (in *userInput) normalize() {
	in.Email = strings.TrimSpace(in.Email)
	in.Username = strings.TrimSpace(in.Username)
	in.Name = cleanName(in.Name)
	if in.Lang != "en" {
		in.Lang = "de"
	}
}

func validEmail(e string) bool {
	if !emailRe.MatchString(e) {
		return false
	}
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && a.Name == ""
}

func (in *userInput) validate() error {
	if !validEmail(in.Email) {
		return badRequest("invalid email")
	}
	if !usernameRe.MatchString(in.Username) {
		return badRequest("invalid username (2-32 chars: letters, digits, _ . -)")
	}
	if in.Name == "" {
		return badRequest("name required")
	}
	return validatePassword(in.Password)
}

func validatePassword(p string) error {
	if len(p) < 8 {
		return errStatus(400, "password_too_short", "password must be at least 8 characters")
	}
	if len(p) > 72 {
		return badRequest("password too long")
	}
	return nil
}

func hashPassword(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), err
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func (a *App) insertUser(q querier, in userInput) (int64, error) {
	hash, err := hashPassword(in.Password)
	if err != nil {
		return 0, err
	}
	res, err := q.Exec(`INSERT INTO users (email, username, name, password_hash, is_admin, lang, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		in.Email, in.Username, in.Name, hash, in.IsAdmin, in.Lang, nowStr())
	if isUniqueErr(err) {
		return 0, errStatus(409, "user_exists", "email or username already in use")
	}
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ---------- setup ----------

func (a *App) setupNeeded() (bool, error) {
	var n int
	err := a.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n == 0, err
}

func (a *App) getSetup(w http.ResponseWriter, r *http.Request) error {
	needed, err := a.setupNeeded()
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"needed": needed, "app_name": a.appName(), "token_required": needed && a.cfg.SetupToken != ""})
	return nil
}

func (a *App) postSetup(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		userInput
		ProjectKey  string `json:"project_key"`
		ProjectName string `json:"project_name"`
		SetupToken  string `json:"setup_token"`
		AppURL      string `json:"app_url"` // browser origin; stored when no public URL is configured yet
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if a.cfg.SetupToken != "" && subtle.ConstantTimeCompare([]byte(in.SetupToken), []byte(a.cfg.SetupToken)) != 1 {
		if a.limit.blocked("setup:" + a.clientIP(r)) {
			return errStatus(429, "too_many_attempts", "too many failed attempts, try again later")
		}
		a.limit.fail("setup:" + a.clientIP(r))
		return errStatus(403, "setup_token", "invalid setup token")
	}
	in.normalize()
	in.IsAdmin = true
	if err := in.validate(); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return errStatus(409, "setup_done", "setup already completed")
	}
	uid, err := a.insertUser(tx, in.userInput)
	if err != nil {
		return err
	}
	if in.AppURL != "" && !a.appURLConfigured() {
		if origin, err := normalizeOrigin(in.AppURL); err == nil {
			if err := settingSet(tx, keyAppURL, origin); err != nil {
				return err
			}
		}
	}
	if strings.TrimSpace(in.ProjectName) != "" {
		pid, err := a.insertProject(tx, projectInput{Key: in.ProjectKey, Name: in.ProjectName}, uid, in.Lang)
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
	if err := a.startSession(w, uid); err != nil {
		return err
	}
	writeJSON(w, 201, map[string]any{"ok": true})
	return nil
}

// ---------- login ----------

type loginLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newLoginLimiter() *loginLimiter { return &loginLimiter{hits: map[string][]time.Time{}} }

const loginWindow = 10 * time.Minute
const loginMaxFails = 10

const loginMaxFailsAccount = 30

func (l *loginLimiter) blocked(key string) bool { return l.blockedN(key, loginMaxFails) }

func (l *loginLimiter) blockedN(key string, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := time.Now().Add(-loginWindow)
	keep := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	l.hits[key] = keep
	if len(keep) == 0 {
		delete(l.hits, key)
	}
	return len(keep) >= max
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits[key] = append(l.hits[key], time.Now())
	// Bound memory: drop stale keys once the map grows large.
	if len(l.hits) > 10000 {
		cutoff := time.Now().Add(-loginWindow)
		for k, ts := range l.hits {
			if len(ts) == 0 || !ts[len(ts)-1].After(cutoff) {
				delete(l.hits, k)
			}
		}
	}
}

// clientIP is the address used for rate limiting. X-Forwarded-For is only honoured when the
// admin enabled "behind a reverse proxy"; otherwise clients could rotate it to bypass limits.
func (a *App) clientIP(r *http.Request) string {
	if a.trustProxy() {
		// Proxies append the address they saw; the last entry is the one our proxy added.
		if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
			parts := strings.Split(xf, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
		if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); xr != "" {
			return xr
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (a *App) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	ip := a.clientIP(r)
	login := strings.TrimSpace(in.Login)
	// Per-IP limit stops single-source guessing; the (higher) per-account limit stops
	// distributed guessing against one account.
	acct := "acct:" + strings.ToLower(login)
	if a.limit.blocked(ip) || a.limit.blockedN(acct, loginMaxFailsAccount) {
		return errStatus(429, "too_many_attempts", "too many failed attempts, try again later")
	}
	var id int64
	var hash string
	var active, isAdmin bool
	err := a.db.QueryRow(`SELECT id, password_hash, is_active, is_admin FROM users WHERE email = ? OR username = ?`, login, login).Scan(&id, &hash, &active, &isAdmin)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	usable := err == nil && !strings.HasPrefix(hash, "!")
	if !usable {
		// Unknown user or SSO-only account: still spend the bcrypt time so response
		// timing does not reveal which accounts exist.
		hash = dummyHash
	}
	// Always run bcrypt (also for unknown logins) so timing does not reveal which accounts exist.
	pwOK := bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) == nil && usable
	if a.ssoSettings().passwordRestricted() && !(pwOK && active && isAdmin) {
		// Password login is switched off in favour of SSO; only admins keep it as break-glass
		// access (e.g. when the identity provider is down). Same answer for every other case.
		a.limit.fail(ip)
		a.limit.fail(acct)
		return errStatus(403, "password_login_disabled", "password login is disabled, use single sign-on")
	}
	if !pwOK || !active {
		a.limit.fail(ip)
		a.limit.fail(acct)
		return errStatus(401, "invalid_credentials", "invalid login or password")
	}
	if err := a.startSession(w, id); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.cookieSecure(), SameSite: http.SameSiteLaxMode})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---------- me ----------

func (a *App) getMe(w http.ResponseWriter, r *http.Request, u *User) error {
	projects, err := a.visibleProjects(u)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{
		"user":            u,
		"projects":        projects,
		"app_name":        a.appName(),
		"smtp_configured": a.mailer.configured(),
		"max_upload_mb":   a.maxUploadMB(),
	})
	return nil
}

func (a *App) patchMe(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		Name             *string `json:"name"`
		Lang             *string `json:"lang"`
		NotifyEmail      *bool   `json:"notify_email"`
		DefaultProjectID *int64  `json:"default_project_id"`
		ClearDefault     bool    `json:"clear_default_project"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		n := cleanName(*in.Name)
		if n == "" {
			return badRequest("name required")
		}
		if _, err := a.db.Exec(`UPDATE users SET name = ? WHERE id = ?`, n, u.ID); err != nil {
			return err
		}
	}
	if in.Lang != nil {
		l := "de"
		if *in.Lang == "en" {
			l = "en"
		}
		if _, err := a.db.Exec(`UPDATE users SET lang = ? WHERE id = ?`, l, u.ID); err != nil {
			return err
		}
	}
	if in.NotifyEmail != nil {
		if _, err := a.db.Exec(`UPDATE users SET notify_email = ? WHERE id = ?`, *in.NotifyEmail, u.ID); err != nil {
			return err
		}
	}
	if in.ClearDefault {
		if _, err := a.db.Exec(`UPDATE users SET default_project_id = NULL WHERE id = ?`, u.ID); err != nil {
			return err
		}
	} else if in.DefaultProjectID != nil {
		role, err := a.roleForProjectID(u, *in.DefaultProjectID)
		if err != nil {
			return err
		}
		if role == "" {
			return errForbidden
		}
		if _, err := a.db.Exec(`UPDATE users SET default_project_id = ? WHERE id = ?`, *in.DefaultProjectID, u.ID); err != nil {
			return err
		}
	}
	nu, err := a.userByID(a.db, u.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, nu)
	return nil
}

func (a *App) changePassword(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := sessionOnly(r); err != nil {
		return err
	}
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	var hash string
	if err := a.db.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, u.ID).Scan(&hash); err != nil {
		return err
	}
	if strings.HasPrefix(hash, "!") {
		return errStatus(400, "no_local_password", "this account signs in via single sign-on and has no local password")
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) != nil {
		return errStatus(400, "wrong_password", "current password is wrong")
	}
	if err := validatePassword(in.New); err != nil {
		return err
	}
	nh, err := hashPassword(in.New)
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, nh, u.ID); err != nil {
		return err
	}
	// Log out other sessions.
	cur, _ := r.Cookie(sessionCookie)
	if cur != nil {
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE user_id = ? AND token_hash != ?`, u.ID, hashToken(cur.Value))
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---------- users (admin) ----------

func (a *App) listUsers(w http.ResponseWriter, r *http.Request, u *User) error {
	q := `SELECT ` + userCols + ` FROM users`
	if !u.IsAdmin {
		// The user directory is only needed by project owners (to add members).
		var owns int
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM project_members WHERE user_id = ? AND role = 'owner'`, u.ID).Scan(&owns); err != nil {
			return err
		}
		if owns == 0 {
			return errForbidden
		}
		q += ` WHERE is_active = 1`
	}
	rows, err := a.db.Query(q + ` ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*User{}
	for rows.Next() {
		x, err := scanUser(rows)
		if err != nil {
			return err
		}
		out = append(out, x)
	}
	writeJSON(w, 200, out)
	return rows.Err()
}

func (a *App) createUser(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		userInput
		Projects []struct {
			ProjectID int64  `json:"project_id"`
			Role      string `json:"role"`
		} `json:"projects"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	in.normalize()
	if err := in.validate(); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := a.insertUser(tx, in.userInput)
	if err != nil {
		return err
	}
	for _, p := range in.Projects {
		if !validRole(p.Role) {
			return badRequest("invalid role")
		}
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM projects WHERE id = ?`, p.ProjectID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return badRequest("invalid project")
		}
		if _, err := tx.Exec(`INSERT INTO project_members (project_id, user_id, role) VALUES (?, ?, ?)`, p.ProjectID, id, p.Role); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, p := range in.Projects {
		a.hub.publish(p.ProjectID, Event{Type: "project", ActorID: u.ID})
	}
	nu, err := a.userByID(a.db, id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, nu)
	return nil
}

func (a *App) updateUser(w http.ResponseWriter, r *http.Request, admin *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	if _, err := a.userByID(a.db, id); err != nil {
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
	if err := decode(r, &in); err != nil {
		return err
	}
	if id == admin.ID && ((in.IsAdmin != nil && !*in.IsAdmin) || (in.IsActive != nil && !*in.IsActive)) {
		return errStatus(400, "self_demote", "you cannot remove your own admin rights or deactivate yourself")
	}
	set := func(col string, v any) error {
		_, err := a.db.Exec(`UPDATE users SET `+col+` = ? WHERE id = ?`, v, id)
		if isUniqueErr(err) {
			return errStatus(409, "user_exists", "email or username already in use")
		}
		return err
	}
	if in.Email != nil {
		e := strings.TrimSpace(*in.Email)
		if !validEmail(e) {
			return badRequest("invalid email")
		}
		if err := set("email", e); err != nil {
			return err
		}
	}
	if in.Username != nil {
		un := strings.TrimSpace(*in.Username)
		if !usernameRe.MatchString(un) {
			return badRequest("invalid username")
		}
		if err := set("username", un); err != nil {
			return err
		}
	}
	if in.Name != nil {
		n := cleanName(*in.Name)
		if n == "" {
			return badRequest("name required")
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
			_, _ = a.db.Exec(`DELETE FROM sessions WHERE user_id = ?`, id)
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
		// An admin reset is the account-recovery path: end all sessions and revoke API tokens.
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE user_id = ?`, id)
		_, _ = a.db.Exec(`DELETE FROM api_tokens WHERE user_id = ?`, id)
	}
	nu, err := a.userByID(a.db, id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, nu)
	return nil
}

func (a *App) userProjects(w http.ResponseWriter, r *http.Request, admin *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	rows, err := a.db.Query(`SELECT p.id, p.key, p.name, m.role FROM project_members m JOIN projects p ON p.id = m.project_id WHERE m.user_id = ? ORDER BY p.name`, id)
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
	writeJSON(w, 200, out)
	return rows.Err()
}
