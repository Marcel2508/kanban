package main

// Admin endpoints for the runtime settings (Administration → Allgemein / E-Mail / Anmeldung & SSO / Sicherheit).

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// source reports where an effective value comes from: "settings" (admin menu), "env" or "default".
func source(stored bool, env bool) string {
	switch {
	case stored:
		return "settings"
	case env:
		return "env"
	}
	return "default"
}

// ---------- general ----------

func (a *App) getGeneralSettings(w http.ResponseWriter, r *http.Request, u *User) error {
	writeJSON(w, 200, map[string]any{
		"app_url":           a.appURL(),
		"app_url_source":    source(a.settingGet(keyAppURL) != "", a.cfg.AppURL != ""),
		"max_upload_mb":     a.maxUploadMB(),
		"max_upload_source": source(a.settingGet(keyMaxUploadMB) != "", a.cfg.MaxUploadMB > 0),
		"max_upload_limit":  maxMaxUploadMB,
	})
	return nil
}

func (a *App) putGeneralSettings(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		AppURL      *string `json:"app_url"`
		MaxUploadMB *int64  `json:"max_upload_mb"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if in.AppURL != nil {
		v, err := normalizeOrigin(*in.AppURL)
		if err != nil {
			return errStatus(400, "invalid_url", "public URL: "+err.Error())
		}
		if err := settingSet(tx, keyAppURL, v); err != nil {
			return err
		}
	}
	if in.MaxUploadMB != nil {
		if *in.MaxUploadMB < 1 || *in.MaxUploadMB > maxMaxUploadMB {
			return errStatus(400, "invalid_number", "max upload must be between 1 and "+strconv.Itoa(maxMaxUploadMB)+" MB")
		}
		if err := settingSet(tx, keyMaxUploadMB, strconv.FormatInt(*in.MaxUploadMB, 10)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return a.getGeneralSettings(w, r, u)
}

// ---------- e-mail ----------

func (a *App) getEmailSettings(w http.ResponseWriter, r *http.Request, u *User) error {
	s := a.smtpSettings()
	saved := a.settingGet(keyEmailSaved) != ""
	writeJSON(w, 200, map[string]any{
		"source":       source(saved, !saved && a.cfg.SMTPHost != ""),
		"configured":   s.configured(),
		"host":         s.Host,
		"port":         s.Port,
		"security":     s.Security,
		"user":         s.User,
		"from":         s.From,
		"password_set": s.Password != "",
	})
	return nil
}

func (a *App) putEmailSettings(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		Host           string `json:"host"`
		Port           int    `json:"port"`
		Security       string `json:"security"`
		User           string `json:"user"`
		From           string `json:"from"`
		Password       string `json:"password"`        // non-empty = set new password
		PasswordRemove bool   `json:"password_remove"` // explicit removal
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	in.Host = strings.TrimSpace(in.Host)
	in.User = strings.TrimSpace(in.User)
	in.From = strings.TrimSpace(in.From)
	if in.Host != "" && !hostnameRe.MatchString(in.Host) {
		return errStatus(400, "invalid_host", "invalid SMTP host name")
	}
	if in.Port == 0 {
		in.Port = 587
	}
	if in.Port < 1 || in.Port > 65535 {
		return errStatus(400, "invalid_port", "port must be between 1 and 65535")
	}
	if in.Security == "" {
		in.Security = "starttls"
	}
	if in.Security != "starttls" && in.Security != "tls" && in.Security != "none" {
		return badRequest("security must be starttls, tls or none")
	}
	if len(in.User) > 200 || strings.ContainsAny(in.User, "\r\n") {
		return badRequest("invalid SMTP user")
	}
	if len(in.Password) > 500 || strings.ContainsAny(in.Password, "\r\n") {
		return badRequest("invalid SMTP password")
	}
	if err := validSMTPFrom(in.From); err != nil {
		return errStatus(400, "invalid_from", err.Error())
	}
	if in.Host != "" && in.From == "" && in.User == "" {
		return errStatus(400, "invalid_from", "a sender address is required")
	}
	if in.From == "" && in.User != "" {
		if err := validSMTPFrom(in.User); err != nil {
			return errStatus(400, "invalid_from", "a sender address is required (the user name is not an e-mail address)")
		}
	}

	// Carry over a password that so far came from the environment when the section is saved the first time.
	password := in.Password
	keepExisting := password == "" && !in.PasswordRemove
	firstSave := a.settingGet(keyEmailSaved) == ""
	if keepExisting && firstSave {
		password, keepExisting = a.cfg.SMTPPassword, false
	}

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{
		keyEmailSaved: "1", keySMTPHost: in.Host, keySMTPPort: strconv.Itoa(in.Port),
		keySMTPSecurity: in.Security, keySMTPUser: in.User, keySMTPFrom: in.From,
	} {
		if err := settingSet(tx, k, v); err != nil {
			return err
		}
	}
	if !keepExisting {
		if err := a.secretSet(tx, keySMTPPassword, password); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return a.getEmailSettings(w, r, u)
}

// ---------- SSO ----------

func (a *App) getSSOSettings(w http.ResponseWriter, r *http.Request, u *User) error {
	s := a.ssoSettings()
	saved := a.settingGet(keySSOSaved) != ""
	writeJSON(w, 200, map[string]any{
		"source":            source(saved, !saved && a.cfg.OIDCIssuer != ""),
		"active":            s.active(),
		"enabled":           s.Enabled,
		"issuer":            s.Issuer,
		"client_id":         s.ClientID,
		"client_secret_set": s.ClientSecret != "",
		"display_name":      s.DisplayName,
		"scopes":            strings.Join(s.Scopes, " "),
		"auto_create":       s.AutoCreate,
		"link_by_email":     s.LinkByEmail,
		"trust_email":       s.TrustEmail,
		"allowed_domains":   strings.Join(s.AllowedDomains, ", "),
		"admin_group":       s.AdminGroup,
		"groups_claim":      s.GroupsClaim,
		"password_login":    s.PasswordLogin,
		"redirect_uri":      a.oidcRedirectURL(),
	})
	return nil
}

func (a *App) putSSOSettings(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		Enabled            bool   `json:"enabled"`
		Issuer             string `json:"issuer"`
		ClientID           string `json:"client_id"`
		ClientSecret       string `json:"client_secret"`
		ClientSecretRemove bool   `json:"client_secret_remove"`
		DisplayName        string `json:"display_name"`
		Scopes             string `json:"scopes"`
		AutoCreate         *bool  `json:"auto_create"`
		LinkByEmail        *bool  `json:"link_by_email"`
		TrustEmail         bool   `json:"trust_email"`
		AllowedDomains     string `json:"allowed_domains"`
		AdminGroup         string `json:"admin_group"`
		GroupsClaim        string `json:"groups_claim"`
		PasswordLogin      *bool  `json:"password_login"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	issuer, err := normalizeIssuer(in.Issuer)
	if err != nil {
		return errStatus(400, "invalid_url", err.Error())
	}
	in.ClientID = strings.TrimSpace(in.ClientID)
	if len(in.ClientID) > 200 || strings.ContainsAny(in.ClientID, "\r\n\t ") {
		return badRequest("invalid client id")
	}
	if len(in.ClientSecret) > 500 || strings.ContainsAny(in.ClientSecret, "\r\n") {
		return badRequest("invalid client secret")
	}
	if in.Enabled && (issuer == "" || in.ClientID == "") {
		return errStatus(400, "sso_incomplete", "issuer and client id are required to enable SSO")
	}
	display := cleanName(in.DisplayName)
	if len([]rune(display)) > 40 {
		return badRequest("display name too long (max 40)")
	}
	scopes := splitList(in.Scopes)
	if len(scopes) > 20 {
		return badRequest("too many scopes")
	}
	for _, sc := range scopes {
		if !scopeRe.MatchString(sc) {
			return badRequest("invalid scope: " + sc)
		}
	}
	domains := splitList(in.AllowedDomains)
	if len(domains) > 50 {
		return badRequest("too many domains")
	}
	for i, d := range domains {
		if !emailDomainRe.MatchString(d) {
			return badRequest("invalid domain: " + d)
		}
		domains[i] = strings.ToLower(strings.TrimPrefix(d, "@"))
	}
	group := strings.TrimSpace(in.AdminGroup)
	if len(group) > 200 || strings.ContainsAny(group, "\r\n") {
		return badRequest("invalid admin group")
	}
	claim := strings.TrimSpace(in.GroupsClaim)
	if claim != "" && !claimRe.MatchString(claim) {
		return badRequest("invalid groups claim")
	}
	boolStr := func(p *bool, def bool) string {
		if p == nil {
			return strconv.FormatBool(def)
		}
		return strconv.FormatBool(*p)
	}

	secret := in.ClientSecret
	keepExisting := secret == "" && !in.ClientSecretRemove
	if keepExisting && a.settingGet(keySSOSaved) == "" {
		secret, keepExisting = a.cfg.OIDCClientSecret, false
	}

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{
		keySSOSaved:          "1",
		keySSOEnabled:        strconv.FormatBool(in.Enabled),
		keySSOIssuer:         issuer,
		keySSOClientID:       in.ClientID,
		keySSODisplayName:    display,
		keySSOScopes:         strings.Join(scopes, " "),
		keySSOAutoCreate:     boolStr(in.AutoCreate, true),
		keySSOLinkByEmail:    boolStr(in.LinkByEmail, true),
		keySSOTrustEmail:     strconv.FormatBool(in.TrustEmail),
		keySSOAllowedDomains: strings.Join(domains, ","),
		keySSOAdminGroup:     group,
		keySSOGroupsClaim:    claim,
		keySSOPasswordLogin:  boolStr(in.PasswordLogin, true),
	} {
		if err := settingSet(tx, k, v); err != nil {
			return err
		}
	}
	if !keepExisting {
		if err := a.secretSet(tx, keySSOClientSecret, secret); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return a.getSSOSettings(w, r, u)
}

// testSSO runs OIDC discovery against the given (unsaved) or the configured issuer.
func (a *App) testSSO(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		Issuer string `json:"issuer"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
	issuer, err := normalizeIssuer(in.Issuer)
	if err != nil {
		return errStatus(400, "invalid_url", err.Error())
	}
	if issuer == "" {
		issuer = a.ssoSettings().Issuer
	}
	if issuer == "" {
		return errStatus(400, "sso_incomplete", "no issuer configured")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	p, err := oidc.NewProvider(oidcCtx(ctx), issuer)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "issuer": issuer, "error": err.Error()})
		return nil
	}
	var claims struct {
		UserInfo        string   `json:"userinfo_endpoint"`
		ScopesSupported []string `json:"scopes_supported"`
		PKCE            []string `json:"code_challenge_methods_supported"`
	}
	_ = p.Claims(&claims)
	ep := p.Endpoint()
	writeJSON(w, 200, map[string]any{
		"ok":                     true,
		"issuer":                 issuer,
		"authorization_endpoint": ep.AuthURL,
		"token_endpoint":         ep.TokenURL,
		"userinfo_endpoint":      claims.UserInfo,
		"scopes_supported":       claims.ScopesSupported,
		"pkce_s256":              len(claims.PKCE) == 0 || containsFold(claims.PKCE, "S256"),
	})
	return nil
}

func containsFold(list []string, v string) bool {
	for _, s := range list {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}

// ---------- security ----------

func (a *App) getSecuritySettings(w http.ResponseWriter, r *http.Request, u *User) error {
	https := strings.HasPrefix(a.appURL(), "https://")
	writeJSON(w, 200, map[string]any{
		"trust_proxy":        a.trustProxy(),
		"trust_proxy_source": source(a.settingGet(keyTrustProxy) != "", a.cfg.TrustProxy),
		"cookie_secure":      a.cookieSecure(),
		"hsts":               https,
		"app_url_https":      https,
		// Helps the admin decide: a reverse proxy normally adds X-Forwarded-For.
		"forwarded_header_seen": r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "",
		"client_ip":             a.clientIP(r),
	})
	return nil
}

func (a *App) putSecuritySettings(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		TrustProxy *bool `json:"trust_proxy"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.TrustProxy != nil {
		if err := settingSet(a.db, keyTrustProxy, strconv.FormatBool(*in.TrustProxy)); err != nil {
			return err
		}
	}
	return a.getSecuritySettings(w, r, u)
}
