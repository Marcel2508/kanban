package auth

// OIDC / federated login (Keycloak, Authelia, Authentik, GitLab, Google, Entra, …).
//
// The provider is discovered from the configured issuer (/.well-known/openid-configuration);
// settings come from the admin menu (legacy OIDC_* env vars as fallback, see config.go).
// Flow: Authorization Code + PKCE (S256), state bound to the browser via a cookie,
// nonce checked in the ID token. Users are matched by (issuer, subject), otherwise
// linked by verified e-mail, otherwise created (configurable).

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"kanban/internal/clock"
	"kanban/internal/httpx"
	"kanban/internal/store"
	"kanban/internal/textx"
	"kanban/internal/tokenutil"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	OIDCStateCookie = "kanban_oidc"     // short-lived login state (state, nonce, PKCE verifier)
	OIDCCookiePath  = "/api/auth/oidc/" // path of the state cookie
	oidcLoginTTL    = 10 * time.Minute
	OIDCRateMax     = 60     // starts + failed callbacks per IP and 10 minutes
	ssoOnlyHash     = "!sso" // unusable password hash for accounts without local password
)

// ---------- provider client (lazy discovery, cached per service, rebuilt on settings changes) ----------

type oidcClient struct {
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
	oauth    *oauth2.Config
	fp       string // settings fingerprint the client was built from
}

type oidcFailure struct {
	fp string
	at time.Time
}

var oidcHTTP = &http.Client{Timeout: 15 * time.Second}

func oidcCtx(ctx context.Context) context.Context { return oidc.ClientContext(ctx, oidcHTTP) }

func (svc *Service) oidc() (*oidcClient, error) {
	svc.oidcMu.Lock()
	defer svc.oidcMu.Unlock()
	s := svc.Site.SSO()
	fp := s.Fingerprint()
	if c := svc.oidcClient; c != nil && c.fp == fp {
		return c, nil
	}
	if f := svc.oidcFailure; f.fp == fp && svc.Clock.Now().Sub(f.at) < 30*time.Second {
		return nil, errors.New("oidc discovery failed recently")
	}
	// The keyset keeps this context for later JWKS refreshes: no deadline/cancel here,
	// the HTTP client timeout bounds every request.
	p, err := oidc.NewProvider(oidcCtx(context.Background()), s.Issuer)
	if err != nil {
		svc.oidcFailure = oidcFailure{fp: fp, at: svc.Clock.Now()}
		log.Printf("oidc: discovery for %s failed: %v", s.Issuer, err)
		return nil, err
	}
	svc.oidcFailure = oidcFailure{}
	scopes := slices.Clone(s.Scopes)
	if !slices.Contains(scopes, oidc.ScopeOpenID) {
		scopes = append([]string{oidc.ScopeOpenID}, scopes...)
	}
	c := &oidcClient{
		provider: p,
		verifier: p.Verifier(&oidc.Config{ClientID: s.ClientID}),
		oauth: &oauth2.Config{
			ClientID:     s.ClientID,
			ClientSecret: s.ClientSecret,
			Endpoint:     p.Endpoint(),
			Scopes:       scopes,
		},
		fp: fp,
	}
	svc.oidcClient = c
	return c, nil
}

// oauthConfig is the OAuth configuration of c for a login on the address r came in on: start and
// callback run on the same address, so the token exchange repeats the authorization's redirect URL.
func (svc *Service) oauthConfig(c *oidcClient, r *http.Request) *oauth2.Config {
	cfg := *c.oauth
	cfg.RedirectURL = svc.Site.OIDCRedirectURL(r)
	return &cfg
}

// ---------- handlers ----------

// OIDCConfig serves GET /api/auth/oidc/config (public), what the sign-in page offers: whether SSO
// is active and its button label, password sign-in, and "Forgot password?" (only with e-mail).
func (svc *Service) OIDCConfig(w http.ResponseWriter, r *http.Request) error {
	s := svc.Site.SSO()
	out := map[string]any{"enabled": s.Active(), "password_login": !s.PasswordRestricted(),
		"password_reset": svc.AccountMail != nil && svc.Mailer.Configured()}
	if s.Active() {
		out["display_name"] = s.DisplayName
		out["link_by_email"] = s.LinkByEmail // accounts made ahead of the first SSO sign-in need it
	}
	httpx.WriteJSON(w, 200, out)
	return nil
}

// OIDCStart redirects to the identity provider (PKCE, state, nonce).
func (svc *Service) OIDCStart(w http.ResponseWriter, r *http.Request) error {
	if !svc.Site.SSO().Active() {
		return httpx.ErrNotFound
	}
	key := "oidc:" + svc.Site.ClientIP(r)
	if svc.Limiter.Blocked(key, OIDCRateMax) {
		ssoFail(w, r, "sso_rate")
		return nil
	}
	svc.Limiter.Fail(key) // every start counts towards the per-IP budget
	c, err := svc.oidc()
	if err != nil {
		ssoFail(w, r, "sso_provider")
		return nil
	}
	redirect := safeRedirect(r.URL.Query().Get("redirect"))
	state := tokenutil.RandomHex(32)
	nonce := tokenutil.RandomHex(16)
	verifier := oauth2.GenerateVerifier()
	cutoff := svc.Clock.Now().UTC().Add(-oidcLoginTTL).Format(time.RFC3339)
	if _, err := svc.DB.Exec(`DELETE FROM oidc_logins WHERE created_at < ?`, cutoff); err != nil {
		return err
	}
	if _, err := svc.DB.Exec(`INSERT INTO oidc_logins (state, nonce, verifier, redirect, created_at) VALUES (?, ?, ?, ?, ?)`,
		tokenutil.Hash(state), nonce, verifier, redirect, clock.Stamp(svc.Clock)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: OIDCStateCookie, Value: state, Path: OIDCCookiePath, MaxAge: int(oidcLoginTTL.Seconds()),
		HttpOnly: true, Secure: svc.Site.CookieSecure(r), SameSite: http.SameSiteLaxMode,
	})
	authURL := svc.oauthConfig(c, r).AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, authURL, http.StatusFound)
	return nil
}

// OIDCCallback finishes the SSO login: verifies state/nonce/ID token, links or creates the user.
func (svc *Service) OIDCCallback(w http.ResponseWriter, r *http.Request) error {
	if !svc.Site.SSO().Active() {
		return httpx.ErrNotFound
	}
	key := "oidc:" + svc.Site.ClientIP(r)
	if svc.Limiter.Blocked(key, OIDCRateMax) {
		ssoFail(w, r, "sso_rate")
		return nil
	}
	fail := func(code string, logErr error) error {
		svc.Limiter.Fail(key)
		if logErr != nil {
			log.Printf("oidc: login failed (%s): %v", code, logErr)
		}
		svc.clearOIDCCookie(w, r)
		ssoFail(w, r, code)
		return nil
	}

	q := r.URL.Query()
	state := q.Get("state")
	ck, err := r.Cookie(OIDCStateCookie)
	if state == "" || err != nil || subtle.ConstantTimeCompare([]byte(ck.Value), []byte(state)) != 1 {
		return fail("sso_state", nil)
	}
	// Single use: the row is deleted whether or not the rest succeeds.
	var nonce, verifier, redirect, created string
	err = svc.DB.QueryRow(`DELETE FROM oidc_logins WHERE state = ? RETURNING nonce, verifier, redirect, created_at`, tokenutil.Hash(state)).
		Scan(&nonce, &verifier, &redirect, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return fail("sso_state", nil)
	}
	if err != nil {
		return err
	}
	if t, err := time.Parse(time.RFC3339, created); err != nil || svc.Clock.Now().Sub(t) > oidcLoginTTL {
		return fail("sso_state", nil)
	}
	if e := q.Get("error"); e != "" {
		return fail("sso_denied", fmt.Errorf("provider returned error %q", e))
	}
	code := q.Get("code")
	if code == "" {
		return fail("sso_failed", errors.New("missing code"))
	}

	c, err := svc.oidc()
	if err != nil {
		return fail("sso_provider", nil)
	}
	ctx, cancel := context.WithTimeout(oidcCtx(r.Context()), 20*time.Second)
	defer cancel()
	tok, err := svc.oauthConfig(c, r).Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return fail("sso_failed", fmt.Errorf("token exchange: %w", err))
	}
	rawID, _ := tok.Extra("id_token").(string)
	if rawID == "" {
		return fail("sso_failed", errors.New("no id_token in token response"))
	}
	idt, err := c.verifier.Verify(ctx, rawID)
	if err != nil {
		return fail("sso_failed", fmt.Errorf("id token: %w", err))
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(nonce)) != 1 {
		return fail("sso_failed", errors.New("nonce mismatch"))
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return fail("sso_failed", err)
	}
	id := svc.identityFrom(idt.Subject, claims)
	// Many providers (e.g. Authelia, Authentik) only put profile claims into the UserInfo response.
	if c.provider.UserInfoEndpoint() != "" && (id.email == "" || id.name == "" || id.groups == nil) {
		if ui, err := c.provider.UserInfo(ctx, oauth2.StaticTokenSource(tok)); err == nil && ui.Subject == idt.Subject {
			var uc map[string]any
			if ui.Claims(&uc) == nil {
				id.fill(svc.identityFrom(ui.Subject, uc))
			}
		}
	}

	uid, code2, err := svc.resolveOIDCUser(r, id)
	if err != nil {
		return err
	}
	if code2 != "" {
		return fail(code2, nil)
	}
	svc.clearOIDCCookie(w, r)
	if err := svc.StartSession(w, r, uid); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, safeRedirect(redirect), http.StatusFound)
	return nil
}

func (svc *Service) clearOIDCCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: OIDCStateCookie, Value: "", Path: OIDCCookiePath, MaxAge: -1,
		HttpOnly: true, Secure: svc.Site.CookieSecure(r), SameSite: http.SameSiteLaxMode})
}

// ssoFail sends the browser back to the login page with an error code the UI translates.
func ssoFail(w http.ResponseWriter, r *http.Request, code string) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/?sso_error="+url.QueryEscape(code), http.StatusFound)
}

// safeRedirect only allows same-origin relative paths (prevents open redirects).
func safeRedirect(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 512 || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/\\") {
		return "/"
	}
	for _, ch := range s {
		if ch < 0x20 || ch == 0x7f || ch == '\\' {
			return "/"
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || strings.HasPrefix(u.Path, "/api/") {
		return "/"
	}
	return s
}

// ---------- identity & account resolution ----------

type oidcIdentity struct {
	subject       string
	email         string
	emailVerified bool
	name          string
	preferred     string
	groups        []string
}

func (id *oidcIdentity) fill(o oidcIdentity) {
	if id.email == "" {
		id.email, id.emailVerified = o.email, o.emailVerified
	}
	if id.name == "" {
		id.name = o.name
	}
	if id.preferred == "" {
		id.preferred = o.preferred
	}
	if id.groups == nil {
		id.groups = o.groups
	}
}

func claimString(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func claimBool(m map[string]any, k string) bool {
	switch v := m[k].(type) {
	case bool:
		return v
	case string:
		b, _ := strconv.ParseBool(v)
		return b
	}
	return false
}

func claimStrings(m map[string]any, k string) []string {
	switch v := m[k].(type) {
	case []any:
		out := []string{}
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return strings.Fields(strings.ReplaceAll(v, ",", " "))
	}
	return nil
}

func (svc *Service) identityFrom(sub string, m map[string]any) oidcIdentity {
	email := strings.ToLower(claimString(m, "email"))
	if email != "" && !textx.ValidEmail(email) {
		email = ""
	}
	return oidcIdentity{
		subject:       sub,
		email:         email,
		emailVerified: claimBool(m, "email_verified") || (email != "" && svc.Site.SSO().TrustEmail),
		name:          textx.CleanName(claimString(m, "name")),
		preferred:     claimString(m, "preferred_username"),
		groups:        claimStrings(m, svc.Site.SSO().GroupsClaim),
	}
}

func (svc *Service) emailDomainAllowed(email string) bool {
	allowed := svc.Site.SSO().AllowedDomains
	if len(allowed) == 0 {
		return true
	}
	i := strings.LastIndex(email, "@")
	return i > 0 && slices.Contains(allowed, email[i+1:])
}

// resolveOIDCUser finds, links or creates the local account. It returns an
// sso_* error code (and no error) for every expected rejection.
func (svc *Service) resolveOIDCUser(r *http.Request, id oidcIdentity) (int64, string, error) {
	if id.subject == "" {
		return 0, "sso_failed", nil
	}
	if !svc.emailDomainAllowed(id.email) {
		return 0, "sso_domain", nil
	}
	// Read the settings before the transaction: inside it they would need a second pool connection
	// while holding the write lock.
	sso := svc.Site.SSO()
	issuer := sso.AccountIssuer()
	tx, err := svc.DB.Begin()
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()

	var uid int64
	var active bool
	err = tx.QueryRow(`SELECT id, is_active FROM users WHERE oidc_issuer = ? AND oidc_subject = ?`, issuer, id.subject).Scan(&uid, &active)
	switch {
	case err == nil:
		// known identity
	case !errors.Is(err, sql.ErrNoRows):
		return 0, "", err
	default:
		uid = 0
		if id.email != "" && id.emailVerified && sso.LinkByEmail {
			var linked sql.NullString
			var customer bool
			err = tx.QueryRow(`SELECT id, is_active, oidc_subject, customer_id IS NOT NULL FROM users WHERE email = ?`, id.email).Scan(&uid, &active, &linked, &customer)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return 0, "", err
			}
			if err == nil {
				if customer {
					// Customer accounts sign in with their password; an identity of the team's
					// provider never takes one over.
					return 0, "sso_customer", nil
				}
				if linked.Valid {
					// The account already belongs to another identity: never re-link silently.
					return 0, "sso_email_taken", nil
				}
				if _, err := tx.Exec(`UPDATE users SET oidc_issuer = ?, oidc_subject = ? WHERE id = ?`, issuer, id.subject, uid); err != nil {
					return 0, "", err
				}
				// An open invitation or reset link was for a password; the account signs in with
				// SSO from now on.
				if _, err := tx.Exec(`DELETE FROM user_tokens WHERE user_id = ?`, uid); err != nil {
					return 0, "", err
				}
			} else {
				uid = 0
			}
		}
		if uid == 0 {
			if !sso.AutoCreate {
				return 0, "sso_not_allowed", nil
			}
			if id.email == "" {
				return 0, "sso_no_email", nil
			}
			var exists int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE email = ?`, id.email).Scan(&exists); err != nil {
				return 0, "", err
			}
			if exists > 0 {
				// Same e-mail as a local account, but not verified (or linking disabled).
				return 0, "sso_email_taken", nil
			}
			username, err := uniqueUsername(tx, id)
			if err != nil {
				return 0, "", err
			}
			name := id.name
			if name == "" {
				name = textx.CleanName(id.preferred)
			}
			if name == "" {
				name = username
			}
			lang := "en"
			if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "de") {
				lang = "de"
			}
			res, err := tx.Exec(`INSERT INTO users (email, username, name, password_hash, lang, created_at, oidc_issuer, oidc_subject) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				id.email, username, name, ssoOnlyHash, lang, clock.Stamp(svc.Clock), issuer, id.subject)
			if store.IsUniqueErr(err) {
				return 0, "sso_email_taken", nil
			}
			if err != nil {
				return 0, "", err
			}
			uid, _ = res.LastInsertId()
			active = true
		}
	}
	if !active {
		return 0, "sso_inactive", nil
	}
	if g := sso.AdminGroup; g != "" && slices.Contains(id.groups, g) {
		if _, err := tx.Exec(`UPDATE users SET is_admin = 1 WHERE id = ?`, uid); err != nil {
			return 0, "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, "", err
	}
	return uid, "", nil
}

var usernameStrip = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

func uniqueUsername(q store.Querier, id oidcIdentity) (string, error) {
	base := id.preferred
	if base == "" && id.email != "" {
		base = id.email[:strings.Index(id.email, "@")]
	}
	base = strings.Trim(usernameStrip.ReplaceAllString(base, "."), ".-")
	if len(base) > 28 {
		base = base[:28]
	}
	if len(base) < 2 {
		base = "user"
	}
	for i := 0; i < 1000; i++ {
		cand := base
		if i > 0 {
			cand = base + strconv.Itoa(i+1)
		}
		var n int
		if err := q.QueryRow(`SELECT COUNT(*) FROM users WHERE username = ?`, cand).Scan(&n); err != nil {
			return "", err
		}
		if n == 0 {
			return cand, nil
		}
	}
	return base + "." + tokenutil.RandomHex(3), nil
}
