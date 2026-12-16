package auth

// Invitations and password resets: a one-time link (/set-password?token=…) lets the account
// owner choose a password. Customer accounts are created with an invitation; "Forgot password"
// sends a reset link to any account that may sign in with a password.

import (
	"database/sql"
	"errors"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/projects"
	"kanban/internal/store"
	"kanban/internal/tokenutil"
	"log"
	"net/http"
	"strings"
	"time"
)

// Token purposes and lifetimes.
const (
	PurposeInvite = "invite"
	PurposeReset  = "reset"
	InviteTTL     = 14 * 24 * time.Hour
	ResetTTL      = 2 * time.Hour
)

// Forgot-password limits within the limiter window: requests per client IP and per address.
const (
	forgotMaxPerIP      = 10
	forgotMaxPerAccount = 3
)

// invitedHash marks an account that was invited and has no password yet (unusable for login).
const invitedHash = projects.InvitedHash

// AccountMail sends the account e-mails (implemented by *notify.Service). link is the complete
// address of the set-password page.
type AccountMail interface {
	Invite(to *domain.User, inviter, customer, link string)
	// PasswordReset: by is the admin who sent the link, "" when the user asked for it.
	PasswordReset(to *domain.User, by, link string)
}

// issueToken creates a one-time token for userID (replacing open tokens of the same purpose)
// and returns the plaintext.
func (svc *Service) issueToken(q store.Querier, userID int64, purpose string, ttl time.Duration) (string, error) {
	if _, err := q.Exec(`DELETE FROM user_tokens WHERE user_id = ? AND purpose = ?`, userID, purpose); err != nil {
		return "", err
	}
	token := tokenutil.RandomHex(32)
	now := svc.Clock.Now().UTC()
	_, err := q.Exec(`INSERT INTO user_tokens (user_id, purpose, token_hash, expires_at, created_at) VALUES (?, ?, ?, ?, ?)`,
		userID, purpose, tokenutil.Hash(token), now.Add(ttl).Format(time.RFC3339), now.Format(time.RFC3339))
	return token, err
}

// setPasswordLink is the page that redeems token, on base (a public address without slash).
func setPasswordLink(base, token string) string {
	return strings.TrimRight(base, "/") + "/set-password?token=" + token
}

// tokenUser resolves a valid, unexpired token to its (active) user.
func (svc *Service) tokenUser(token string) (*domain.User, string, int64, error) {
	if token == "" || len(token) > 200 {
		return nil, "", 0, errTokenInvalid
	}
	var id, uid int64
	var purpose, exp string
	err := svc.DB.QueryRow(`SELECT id, user_id, purpose, expires_at FROM user_tokens WHERE token_hash = ?`, tokenutil.Hash(token)).Scan(&id, &uid, &purpose, &exp)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && exp < clock.Stamp(svc.Clock)) {
		return nil, "", 0, errTokenInvalid
	}
	if err != nil {
		return nil, "", 0, err
	}
	u, err := access.UserByID(svc.DB, uid)
	if errors.Is(err, httpx.ErrNotFound) || (err == nil && !u.IsActive) {
		return nil, "", 0, errTokenInvalid
	}
	return u, purpose, id, err
}

var errTokenInvalid = httpx.NewError(400, "token_invalid", "the link is invalid or has expired")

// passwordAllowed reports whether u may (re)set a local password: customer accounts always; team
// accounts unless they sign in with SSO only (linked, or created for SSO and not linked yet: a
// second way in that switching the person off in the provider would miss), and while password login is on (admins keep it as break-glass access).
func (svc *Service) passwordAllowed(u *domain.User) bool {
	if u.IsCustomer() {
		return true
	}
	if !u.HasPassword && (u.SSO || u.SSOOnly) {
		return false
	}
	return u.IsAdmin || !svc.Site.SSO().PasswordRestricted()
}

// ForgotPassword serves POST /api/auth/password/forgot {email}: e-mails a reset link when the
// address belongs to an account that may use a password. The answer is the same either way.
func (svc *Service) ForgotPassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email string `json:"email"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	ip := "forgot:" + svc.Site.ClientIP(r)
	acct := "forgot-acct:" + tokenutil.Hash(email)
	if svc.Limiter.Blocked(ip, forgotMaxPerIP) || svc.Limiter.Blocked(acct, forgotMaxPerAccount) {
		return httpx.NewError(429, "too_many_attempts", "too many requests, try again later")
	}
	// Every request counts: the limits bound how many e-mails one address can be sent.
	svc.Limiter.Fail(ip)
	svc.Limiter.Fail(acct)
	u, err := access.ScanUser(svc.DB.QueryRow(`SELECT `+access.UserCols+` FROM users WHERE email = ? AND deleted_at IS NULL`, email))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && u.IsActive && svc.passwordAllowed(u) && svc.AccountMail != nil {
		token, err := svc.issueToken(svc.DB, u.ID, PurposeReset, ResetTTL)
		if err != nil {
			return err
		}
		svc.AccountMail.PasswordReset(u, "", setPasswordLink(svc.Site.RequestURL(r), token))
	} else if err == nil {
		log.Printf("password reset for user %d not sent (inactive or password login not allowed)", u.ID)
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// tokenLimitKey limits guessing tokens per client IP.
func tokenLimitKey(r *http.Request, svc *Service) string { return "pwtoken:" + svc.Site.ClientIP(r) }

// CheckPasswordToken serves POST /api/auth/password/token {token}: whom the link is for, so the page
// can greet the person before they choose a password. (A POST keeps the token out of access logs.)
func (svc *Service) CheckPasswordToken(w http.ResponseWriter, r *http.Request) error {
	key := tokenLimitKey(r, svc)
	if svc.Limiter.Blocked(key, LoginMaxFails) {
		return httpx.NewError(429, "too_many_attempts", "too many failed attempts, try again later")
	}
	var in struct {
		Token string `json:"token"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	u, purpose, _, err := svc.tokenUser(in.Token)
	if errors.Is(err, errTokenInvalid) {
		svc.Limiter.Fail(key)
	}
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, map[string]any{"purpose": purpose, "name": u.Name, "email": u.Email, "customer": u.CustomerName})
	return nil
}

// ResetPassword serves POST /api/auth/password/reset {token, password}: sets the password, ends
// all sessions and invalidates every open link of the account, then signs the user in.
func (svc *Service) ResetPassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	key := tokenLimitKey(r, svc)
	if svc.Limiter.Blocked(key, LoginMaxFails) {
		return httpx.NewError(429, "too_many_attempts", "too many failed attempts, try again later")
	}
	u, _, tokenID, err := svc.tokenUser(in.Token)
	if errors.Is(err, errTokenInvalid) {
		svc.Limiter.Fail(key)
	}
	if err != nil {
		return err
	}
	if !svc.passwordAllowed(u) {
		return httpx.NewError(403, "password_login_disabled", "password login is disabled, use single sign-on")
	}
	if err := validatePassword(in.Password); err != nil {
		return err
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return err
	}
	err = svc.DB.Tx(func(tx *sql.Tx) error {
		// Redeem the token first: a second request with the same token finds nothing to delete.
		res, err := tx.Exec(`DELETE FROM user_tokens WHERE id = ?`, tokenID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errTokenInvalid
		}
		if _, err := tx.Exec(`UPDATE users SET password_hash = ?, must_change_password = 0 WHERE id = ?`, hash, u.ID); err != nil {
			return err
		}
		// A reset is the way back into an account someone else may have used: everything that
		// signs in as it ends here.
		for _, q := range []string{`DELETE FROM user_tokens WHERE user_id = ?`, `DELETE FROM sessions WHERE user_id = ?`, `DELETE FROM api_tokens WHERE user_id = ?`} {
			if _, err := tx.Exec(q, u.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := svc.StartSession(w, r, u.ID); err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ResetLink is the answer to AdminPasswordReset: the link for the admin to pass on, and whether it
// was e-mailed (not without e-mail set up).
type ResetLink struct {
	URL    string `json:"url"`
	Mailed bool   `json:"mailed"`
}

// AdminPasswordReset serves POST /api/users/{id}/password-reset {project?} (admins): a reset link
// for an account with a password (valid ResetTTL, once), e-mailed when e-mail is set up and always
// answered to the admin; project picks the board address for it like an invitation. The password
// stays valid until the link is used.
func (svc *Service) AdminPasswordReset(w http.ResponseWriter, r *http.Request, admin *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	if err := svc.existingUser(id); err != nil {
		return err
	}
	u, err := access.UserByID(svc.DB, id)
	if err != nil {
		return err
	}
	if !u.IsActive {
		return httpx.NewError(409, "account_inactive", "the account is deactivated")
	}
	if !svc.passwordAllowed(u) {
		return httpx.NewError(409, "password_login_disabled", "password login is disabled, use single sign-on")
	}
	if !u.HasPassword {
		return httpx.NewError(409, "no_password_yet", "the account has no password yet: send an invitation")
	}
	var in struct {
		Project string `json:"project"` // the board whose address the link uses (customer accounts)
	}
	if r.ContentLength != 0 {
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
	}
	if err := svc.inviteAllowed(admin); err != nil {
		return err
	}
	token, err := svc.issueToken(svc.DB, u.ID, PurposeReset, ResetTTL)
	if err != nil {
		return err
	}
	link := setPasswordLink(svc.inviteBase(r, admin, in.Project), token)
	mailed := svc.AccountMail != nil && svc.Mailer.Configured()
	if mailed {
		svc.AccountMail.PasswordReset(u, admin.Name, link)
	}
	httpx.WriteJSON(w, 200, ResetLink{URL: link, Mailed: mailed})
	return nil
}
