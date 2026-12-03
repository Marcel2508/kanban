package settings

// Admin endpoints for the runtime settings (Administration → General / E-Mail / Sign-in & SSO / Security).

import (
	"context"
	"encoding/json"
	"fmt"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/textx"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// maxExtraURLs caps the further public addresses.
const maxExtraURLs = 20

// discoveryHTTP is the HTTP client for the "test connection" OIDC discovery.
var discoveryHTTP = &http.Client{Timeout: 15 * time.Second}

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

// GetGeneral serves the "General" admin tab (public URL, upload limit).
func (svc *Service) GetGeneral(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	httpx.WriteJSON(w, 200, map[string]any{
		"app_url":           svc.AppURL(),
		"app_url_source":    source(svc.Get(KeyAppURL) != "", svc.cfg.AppURL != ""),
		"extra_urls":        svc.ExtraURLs(),
		"max_upload_mb":     svc.MaxUploadMB(),
		"max_upload_source": source(svc.Get(keyMaxUploadMB) != "", svc.cfg.MaxUploadMB > 0),
		"max_upload_limit":  maxMaxUploadMB,
	})
	return nil
}

// PutGeneral saves the "General" admin tab.
func (svc *Service) PutGeneral(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		AppURL      *string   `json:"app_url"`
		ExtraURLs   *[]string `json:"extra_urls"` // nil = keep
		MaxUploadMB *int64    `json:"max_upload_mb"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	main := svc.AppURL() // read before the transaction: inside it only tx may be used
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if in.AppURL != nil {
		v, err := NormalizeOrigin(*in.AppURL)
		if err != nil {
			return httpx.NewError(400, "invalid_url", "public URL: "+err.Error())
		}
		if err := Set(tx, KeyAppURL, v); err != nil {
			return err
		}
		main = v
	}
	if in.ExtraURLs != nil {
		if len(*in.ExtraURLs) > maxExtraURLs {
			return httpx.NewError(400, "too_many_urls", fmt.Sprintf("at most %d further addresses", maxExtraURLs))
		}
		var list []string
		for _, raw := range *in.ExtraURLs {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			v, err := NormalizeOrigin(raw)
			if err != nil {
				return httpx.NewError(400, "invalid_url", "further address "+raw+": "+err.Error())
			}
			if v != main && !slices.Contains(list, v) {
				list = append(list, v)
			}
		}
		if err := Set(tx, keyExtraURLs, strings.Join(list, "\n")); err != nil {
			return err
		}
	}
	if in.MaxUploadMB != nil {
		if *in.MaxUploadMB < 1 || *in.MaxUploadMB > maxMaxUploadMB {
			return httpx.NewError(400, "invalid_number", "max upload must be between 1 and "+strconv.Itoa(maxMaxUploadMB)+" MB")
		}
		if err := Set(tx, keyMaxUploadMB, strconv.FormatInt(*in.MaxUploadMB, 10)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return svc.GetGeneral(w, r, u)
}

// ---------- e-mail ----------

// GetEmail serves the "Email" admin tab (never the password).
func (svc *Service) GetEmail(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s := svc.SMTP()
	saved := svc.Get(keyEmailSaved) != ""
	httpx.WriteJSON(w, 200, map[string]any{
		"source":         source(saved, !saved && svc.cfg.SMTPHost != ""),
		"configured":     s.Configured(),
		"host":           s.Host,
		"port":           s.Port,
		"security":       s.Security,
		"user":           s.User,
		"from":           s.From,
		"password_set":   s.Password != "",
		"digest_minutes": svc.MailDigestMinutes(),
	})
	return nil
}

// PutEmail saves the SMTP settings; the password is stored encrypted.
func (svc *Service) PutEmail(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		Host           string `json:"host"`
		Port           int    `json:"port"`
		Security       string `json:"security"`
		User           string `json:"user"`
		From           string `json:"from"`
		Password       string `json:"password"`        // non-empty = set new password
		PasswordRemove bool   `json:"password_remove"` // explicit removal
		DigestMinutes  *int   `json:"digest_minutes"`  // nil = keep
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	in.Host = strings.TrimSpace(in.Host)
	in.User = strings.TrimSpace(in.User)
	in.From = strings.TrimSpace(in.From)
	if in.Host != "" && !hostnameRe.MatchString(in.Host) {
		return httpx.NewError(400, "invalid_host", "invalid SMTP host name")
	}
	if in.Port == 0 {
		in.Port = 587
	}
	if in.Port < 1 || in.Port > 65535 {
		return httpx.NewError(400, "invalid_port", "port must be between 1 and 65535")
	}
	if in.Security == "" {
		in.Security = "starttls"
	}
	if in.Security != "starttls" && in.Security != "tls" && in.Security != "none" {
		return httpx.BadRequest("security must be starttls, tls or none")
	}
	if len(in.User) > 200 || strings.ContainsAny(in.User, "\r\n") {
		return httpx.BadRequest("invalid SMTP user")
	}
	if len(in.Password) > 500 || strings.ContainsAny(in.Password, "\r\n") {
		return httpx.BadRequest("invalid SMTP password")
	}
	if err := validSMTPFrom(in.From); err != nil {
		return httpx.NewError(400, "invalid_from", err.Error())
	}
	if in.Host != "" && in.From == "" && in.User == "" {
		return httpx.NewError(400, "invalid_from", "a sender address is required")
	}
	if in.From == "" && in.User != "" {
		if err := validSMTPFrom(in.User); err != nil {
			return httpx.NewError(400, "invalid_from", "a sender address is required (the user name is not an e-mail address)")
		}
	}

	if in.DigestMinutes != nil && (*in.DigestMinutes < 0 || *in.DigestMinutes > MaxMailDigestMinutes) {
		return httpx.NewError(400, "invalid_digest", fmt.Sprintf("digest_minutes must be between 0 and %d", MaxMailDigestMinutes))
	}

	// Carry over a password that so far came from the environment when the section is saved the first time.
	password := in.Password
	keepExisting := password == "" && !in.PasswordRemove
	firstSave := svc.Get(keyEmailSaved) == ""
	if keepExisting && firstSave {
		password, keepExisting = svc.cfg.SMTPPassword, false
	}

	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{
		keyEmailSaved: "1", keySMTPHost: in.Host, keySMTPPort: strconv.Itoa(in.Port),
		keySMTPSecurity: in.Security, keySMTPUser: in.User, keySMTPFrom: in.From,
	} {
		if err := Set(tx, k, v); err != nil {
			return err
		}
	}
	if in.DigestMinutes != nil {
		if err := Set(tx, keyMailDigest, strconv.Itoa(*in.DigestMinutes)); err != nil {
			return err
		}
	}
	if !keepExisting {
		if err := svc.SecretSet(tx, keySMTPPassword, password); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return svc.GetEmail(w, r, u)
}

// ---------- SSO ----------

// GetSSO serves the "Sign-in & SSO" admin tab (never the client secret).
func (svc *Service) GetSSO(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s := svc.SSO()
	saved := svc.Get(keySSOSaved) != ""
	httpx.WriteJSON(w, 200, map[string]any{
		"source":            source(saved, !saved && svc.cfg.OIDCIssuer != ""),
		"active":            s.Active(),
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
		"redirect_uri":      svc.AppURL() + oidcCallbackPath,
		"redirect_uris":     svc.OIDCRedirectURLs(),
	})
	return nil
}

// PutSSO saves the OIDC settings; the client secret is stored encrypted.
func (svc *Service) PutSSO(w http.ResponseWriter, r *http.Request, u *domain.User) error {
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
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	issuer, err := normalizeIssuer(in.Issuer)
	if err != nil {
		return httpx.NewError(400, "invalid_url", err.Error())
	}
	in.ClientID = strings.TrimSpace(in.ClientID)
	if len(in.ClientID) > 200 || strings.ContainsAny(in.ClientID, "\r\n\t ") {
		return httpx.BadRequest("invalid client id")
	}
	if len(in.ClientSecret) > 500 || strings.ContainsAny(in.ClientSecret, "\r\n") {
		return httpx.BadRequest("invalid client secret")
	}
	if in.Enabled && (issuer == "" || in.ClientID == "") {
		return httpx.NewError(400, "sso_incomplete", "issuer and client id are required to enable SSO")
	}
	display := textx.CleanName(in.DisplayName)
	if len([]rune(display)) > 40 {
		return httpx.BadRequest("display name too long (max 40)")
	}
	scopes := textx.SplitList(in.Scopes)
	if len(scopes) > 20 {
		return httpx.BadRequest("too many scopes")
	}
	for _, sc := range scopes {
		if !scopeRe.MatchString(sc) {
			return httpx.BadRequest("invalid scope: " + sc)
		}
	}
	domains := textx.SplitList(in.AllowedDomains)
	if len(domains) > 50 {
		return httpx.BadRequest("too many domains")
	}
	for i, d := range domains {
		if !emailDomainRe.MatchString(d) {
			return httpx.BadRequest("invalid domain: " + d)
		}
		domains[i] = strings.ToLower(strings.TrimPrefix(d, "@"))
	}
	group := strings.TrimSpace(in.AdminGroup)
	if len(group) > 200 || strings.ContainsAny(group, "\r\n") {
		return httpx.BadRequest("invalid admin group")
	}
	claim := strings.TrimSpace(in.GroupsClaim)
	if claim != "" && !claimRe.MatchString(claim) {
		return httpx.BadRequest("invalid groups claim")
	}
	boolStr := func(p *bool, def bool) string {
		if p == nil {
			return strconv.FormatBool(def)
		}
		return strconv.FormatBool(*p)
	}

	secret := in.ClientSecret
	keepExisting := secret == "" && !in.ClientSecretRemove
	if keepExisting && svc.Get(keySSOSaved) == "" {
		secret, keepExisting = svc.cfg.OIDCClientSecret, false
	}

	tx, err := svc.DB.Begin()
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
		if err := Set(tx, k, v); err != nil {
			return err
		}
	}
	if !keepExisting {
		if err := svc.SecretSet(tx, keySSOClientSecret, secret); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return svc.GetSSO(w, r, u)
}

// TestSSO runs OIDC discovery against the given (unsaved) or the configured issuer.
func (svc *Service) TestSSO(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		Issuer string `json:"issuer"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
	issuer, err := normalizeIssuer(in.Issuer)
	if err != nil {
		return httpx.NewError(400, "invalid_url", err.Error())
	}
	if issuer == "" {
		issuer = svc.SSO().Issuer
	}
	if issuer == "" {
		return httpx.NewError(400, "sso_incomplete", "no issuer configured")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	p, err := oidc.NewProvider(oidc.ClientContext(ctx, discoveryHTTP), issuer)
	if err != nil {
		httpx.WriteJSON(w, 200, map[string]any{"ok": false, "issuer": issuer, "error": err.Error()})
		return nil
	}
	var claims struct {
		UserInfo        string   `json:"userinfo_endpoint"`
		ScopesSupported []string `json:"scopes_supported"`
		PKCE            []string `json:"code_challenge_methods_supported"`
	}
	_ = p.Claims(&claims)
	ep := p.Endpoint()
	httpx.WriteJSON(w, 200, map[string]any{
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

// GetSecurity serves the "Security" admin tab (reverse proxy, cookie and HSTS status).
func (svc *Service) GetSecurity(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	httpx.WriteJSON(w, 200, map[string]any{
		"trust_proxy":        svc.TrustProxy(),
		"trust_proxy_source": source(svc.Get(keyTrustProxy) != "", svc.cfg.TrustProxy),
		// of this request: every public address decides for itself
		"cookie_secure": svc.CookieSecure(r),
		"hsts":          strings.HasPrefix(svc.RequestURL(r), "https://"),
		// Helps the admin decide: a reverse proxy normally adds X-Forwarded-For.
		"forwarded_header_seen": r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "",
		"client_ip":             svc.ClientIP(r),
	})
	return nil
}

// PutSecurity saves the "Security" admin tab.
func (svc *Service) PutSecurity(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		TrustProxy *bool `json:"trust_proxy"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.TrustProxy != nil {
		if err := Set(svc.DB, keyTrustProxy, strconv.FormatBool(*in.TrustProxy)); err != nil {
			return err
		}
	}
	return svc.GetSecurity(w, r, u)
}
