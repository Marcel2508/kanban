package settings

// Runtime configuration managed in the admin menu (table app_settings).
//
// Only PORT, DATA_DIR and the optional SETUP_TOKEN are read from the environment.
// Everything else is an admin setting that takes effect immediately. Legacy environment
// variables (APP_URL, SMTP_*, OIDC_*, …) still work as starting values:
//
//	general / security: per field — stored setting, else env var, else built-in default
//	email / sso:        per section — once the section was saved in the admin menu, only the
//	                    stored values count (so fields can be cleared); before that the env
//	                    vars are used
//
// Secrets (SMTP password, OIDC client secret) are encrypted with AES-256-GCM using a key file
// DATA_DIR/secret.key that is generated on first use. The API never returns secret values.

import (
	"errors"
	"fmt"
	"kanban/internal/blob"
	"kanban/internal/secrets"
	"kanban/internal/store"
	"kanban/internal/textx"
	"kanban/internal/tokenutil"
	"log"
	"net"
	"net/http"
	"net/mail"
	"sync/atomic"

	kmail "kanban/internal/mail"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	KeyAppURL      = "general.app_url"    // exported: setup stores the browser origin
	keyExtraURLs   = "general.extra_urls" // further public addresses, one per line
	keyMaxUploadMB = "general.max_upload_mb"
	keyTrustProxy  = "security.trust_proxy"

	oidcCallbackPath = "/api/auth/oidc/callback" // the SSO redirect URI on every public address

	keyEmailSaved   = "email.saved"
	keySMTPHost     = "email.smtp_host"
	keySMTPPort     = "email.smtp_port"
	keySMTPSecurity = "email.smtp_security"
	keySMTPUser     = "email.smtp_user"
	keySMTPPassword = "email.smtp_password" // encrypted
	keySMTPFrom     = "email.smtp_from"
	keyMailDigest   = "email.digest_minutes" // bundle notification e-mails (0 = send each at once)

	keySSOSaved          = "sso.saved"
	keySSOEnabled        = "sso.enabled"
	keySSOIssuer         = "sso.issuer"
	keySSOClientID       = "sso.client_id"
	keySSOClientSecret   = "sso.client_secret" // encrypted
	keySSODisplayName    = "sso.display_name"
	keySSOScopes         = "sso.scopes"
	keySSOAutoCreate     = "sso.auto_create"
	keySSOLinkByEmail    = "sso.link_by_email"
	keySSOTrustEmail     = "sso.trust_email"
	keySSOAllowedDomains = "sso.allowed_domains"
	keySSOAdminGroup     = "sso.admin_group"
	keySSOGroupsClaim    = "sso.groups_claim"
	keySSOPasswordLogin  = "sso.password_login"

	DefaultMaxUploadMB = 25 // upload limit when neither the admin menu nor MAX_UPLOAD_MB set one
	maxMaxUploadMB     = 1024
)

// Service is the settings store and the source of all runtime configuration.
type Service struct {
	cfg      Config
	DB       *store.DB
	Branding blob.Store // logo file(s)

	keyOnce sync.Once
	key     []byte
	keyErr  error

	forceTrustProxy atomic.Bool
}

// New returns the settings service. branding stores the uploaded logo.
func New(cfg Config, db *store.DB, branding blob.Store) *Service {
	return &Service{cfg: cfg, DB: db, Branding: branding}
}

// Config returns the bootstrap configuration read from the environment.
func (svc *Service) Config() Config { return svc.cfg }

// UpdateConfig changes the bootstrap configuration in place. It exists for tests, which
// adjust environment-derived values after setup; it must not race with request handling.
func (svc *Service) UpdateConfig(fn func(*Config)) { fn(&svc.cfg) }

// ForceTrustProxy makes TrustProxy report true regardless of the setting (tests).
func (svc *Service) ForceTrustProxy(on bool) { svc.forceTrustProxy.Store(on) }

// ClientIP is the address used for rate limiting. X-Forwarded-For is only honoured when the
// admin enabled "behind a reverse proxy"; otherwise clients could rotate it to bypass limits.
func (svc *Service) ClientIP(r *http.Request) string {
	if svc.TrustProxy() {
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

// MaxUploadBytes is MaxUploadMB in bytes.
func (svc *Service) MaxUploadBytes() int64 { return svc.MaxUploadMB() << 20 }

// ---------- general ----------

// AppURL is the main public base URL (no trailing slash): links without a request or project
// (e-mails about the account, the test e-mail, exports) and requests on an unknown host.
func (svc *Service) AppURL() string {
	if v := svc.Get(KeyAppURL); v != "" {
		return v
	}
	if svc.cfg.AppURL != "" {
		return strings.TrimRight(svc.cfg.AppURL, "/")
	}
	port := svc.cfg.Port
	if port == "" {
		port = "8080"
	}
	return "http://localhost:" + port
}

// ExtraURLs are the further public addresses the admin listed (other domains of the same board).
func (svc *Service) ExtraURLs() []string {
	out := []string{}
	for _, l := range strings.Split(svc.Get(keyExtraURLs), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// PublicURLs are all addresses of the board: the main public URL first (always [0]), then the
// extra ones.
func (svc *Service) PublicURLs() []string {
	main := svc.AppURL()
	out := []string{main}
	for _, u := range svc.ExtraURLs() {
		if u != main {
			out = append(out, u)
		}
	}
	return out
}

// ProjectURL is the address of a project's links: its own (stored) address while it is still one
// of the public addresses, else the main public URL.
func (svc *Service) ProjectURL(stored string) string {
	urls := svc.PublicURLs()
	if stored != "" && slices.Contains(urls, stored) {
		return stored
	}
	return urls[0]
}

// RequestURL is the public address a request came in on: the listed address with its host
// (X-Forwarded-Host only behind a trusted proxy), else the main public URL. Only listed addresses
// count, so a forged Host header can't put a foreign domain into links or redirects. The reverse
// proxy must pass the original Host (or set X-Forwarded-Host).
func (svc *Service) RequestURL(r *http.Request) string {
	urls := svc.PublicURLs()
	if r == nil {
		return urls[0]
	}
	host := r.Host
	if xf := r.Header.Get("X-Forwarded-Host"); xf != "" && svc.TrustProxy() {
		// the last entry is the one our proxy added (as in ClientIP)
		parts := strings.Split(xf, ",")
		if h := strings.TrimSpace(parts[len(parts)-1]); h != "" {
			host = h
		}
	}
	host = strings.ToLower(host)
	for _, u := range urls {
		scheme, h, _ := strings.Cut(u, "://")
		if h == host || h == stripDefaultPort(scheme, host) {
			return u
		}
	}
	return urls[0]
}

// stripDefaultPort drops the scheme's default port (:443 for https, :80 for http) from a host.
func stripDefaultPort(scheme, host string) string {
	port := map[string]string{"https": ":443", "http": ":80"}[scheme]
	if h, ok := strings.CutSuffix(host, port); ok && port != "" {
		return h
	}
	return host
}

// AppURLConfigured reports whether a public URL was set (admin setting or APP_URL).
func (svc *Service) AppURLConfigured() bool {
	return svc.Get(KeyAppURL) != "" || svc.cfg.AppURL != ""
}

// InstanceID is a random id of this installation, created on first use. Project exports carry it,
// so that imports tell instances apart even when they share a URL (e.g. http://localhost:8080).
func (svc *Service) InstanceID() string {
	if v := svc.Get(keyInstanceID); v != "" {
		return v
	}
	_, _ = svc.DB.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING`, keyInstanceID, tokenutil.RandomHex(16))
	return svc.Get(keyInstanceID)
}

const keyInstanceID = "instance_id"

// MaxUploadMB is the attachment size limit in MB (admin setting, MAX_UPLOAD_MB, default).
func (svc *Service) MaxUploadMB() int64 {
	if n, err := strconv.ParseInt(svc.Get(keyMaxUploadMB), 10, 64); err == nil && n > 0 {
		return n
	}
	if svc.cfg.MaxUploadMB > 0 {
		return svc.cfg.MaxUploadMB
	}
	return DefaultMaxUploadMB
}

// TrustProxy reports whether X-Forwarded-For / X-Real-IP are honoured (admin setting
// "behind a reverse proxy", else TRUST_PROXY, else off).
func (svc *Service) TrustProxy() bool {
	if svc.forceTrustProxy.Load() {
		return true
	}
	return svc.GetBool(keyTrustProxy, svc.cfg.TrustProxy)
}

// CookieSecure: Secure cookies whenever the address of the request is https or the request really
// came over TLS (COOKIE_SECURE=true/false still overrides).
func (svc *Service) CookieSecure(r *http.Request) bool {
	switch svc.cfg.CookieSecureMode {
	case "false":
		return false
	case "true":
		return true
	}
	if svc.cfg.CookieSecure || r.TLS != nil {
		return true
	}
	if svc.TrustProxy() && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	return strings.HasPrefix(svc.RequestURL(r), "https://")
}

// ---------- e-mail ----------

// SMTP returns the mail settings: from the admin menu once saved there, else from the environment.
func (svc *Service) SMTP() kmail.Settings {
	s := kmail.Settings{AppName: svc.AppName()}
	if svc.Get(keyEmailSaved) == "" {
		s.Host, s.Port, s.Security = svc.cfg.SMTPHost, svc.cfg.SMTPPort, svc.cfg.SMTPSecurity
		s.User, s.Password, s.From = svc.cfg.SMTPUser, svc.cfg.SMTPPassword, svc.cfg.SMTPFrom
	} else {
		s.Host = svc.Get(keySMTPHost)
		s.Port, _ = strconv.Atoi(svc.Get(keySMTPPort))
		s.Security = svc.Get(keySMTPSecurity)
		s.User = svc.Get(keySMTPUser)
		s.Password = svc.SecretGet(keySMTPPassword)
		s.From = svc.Get(keySMTPFrom)
	}
	if s.Port == 0 {
		s.Port = 587
	}
	if s.Security == "" {
		s.Security = "starttls"
	}
	if s.From == "" {
		s.From = s.User
	}
	return s
}

// DefaultMailDigestMinutes is the bundling window for notification e-mails until an admin changes it.
const DefaultMailDigestMinutes = 5

// MaxMailDigestMinutes caps the bundling window.
const MaxMailDigestMinutes = 24 * 60

// MailDigestMinutes is how long notification e-mails are collected into one digest (0 = immediately).
func (svc *Service) MailDigestMinutes() int {
	v := svc.Get(keyMailDigest)
	if v == "" {
		return DefaultMailDigestMinutes
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return DefaultMailDigestMinutes
	}
	return min(n, MaxMailDigestMinutes)
}

// MailDigest is MailDigestMinutes as a duration.
func (svc *Service) MailDigest() time.Duration {
	return time.Duration(svc.MailDigestMinutes()) * time.Minute
}

// ---------- SSO / OIDC ----------

// SSOConf is the effective OIDC configuration (admin menu once saved, else environment).
type SSOConf struct {
	Enabled                              bool
	Issuer, ClientID, ClientSecret       string
	DisplayName, AdminGroup, GroupsClaim string
	Scopes, AllowedDomains               []string
	AutoCreate, LinkByEmail, TrustEmail  bool
	PasswordLogin                        bool
}

// Active reports whether SSO is switched on and complete enough to start a login.
func (s SSOConf) Active() bool { return s.Enabled && s.Issuer != "" && s.ClientID != "" }

// PasswordRestricted reports whether password login is limited to admins (break-glass). Only while SSO is active,
// so a misconfiguration can never lock everyone out.
func (s SSOConf) PasswordRestricted() bool { return !s.PasswordLogin && s.Active() }

// Fingerprint identifies the provider configuration; a change rebuilds the cached OIDC client.
func (s SSOConf) Fingerprint() string {
	return strings.Join([]string{s.Issuer, s.ClientID, s.ClientSecret, strings.Join(s.Scopes, " ")}, "\x00")
}

// AccountIssuer is the issuer that linked accounts are stored with: without a trailing slash,
// as they always were.
func (s SSOConf) AccountIssuer() string { return strings.TrimRight(s.Issuer, "/") }

// SSO returns the effective OIDC configuration.
func (svc *Service) SSO() SSOConf {
	var s SSOConf
	if svc.Get(keySSOSaved) == "" {
		c := svc.cfg
		s = SSOConf{
			Enabled: c.oidcEnabled(), Issuer: c.OIDCIssuer, ClientID: c.OIDCClientID, ClientSecret: c.OIDCClientSecret,
			DisplayName: c.OIDCDisplayName, AdminGroup: c.OIDCAdminGroup, GroupsClaim: c.OIDCGroupsClaim,
			Scopes: c.OIDCScopes, AllowedDomains: c.OIDCAllowedDomains,
			AutoCreate: !c.OIDCDisableAutoCreate, LinkByEmail: !c.OIDCDisableEmailLink, TrustEmail: c.OIDCTrustEmail,
			PasswordLogin: !c.DisablePasswordLogin,
		}
	} else {
		s = SSOConf{
			Enabled:        svc.GetBool(keySSOEnabled, false),
			Issuer:         svc.Get(keySSOIssuer),
			ClientID:       svc.Get(keySSOClientID),
			ClientSecret:   svc.SecretGet(keySSOClientSecret),
			DisplayName:    svc.Get(keySSODisplayName),
			AdminGroup:     svc.Get(keySSOAdminGroup),
			GroupsClaim:    svc.Get(keySSOGroupsClaim),
			Scopes:         textx.SplitList(svc.Get(keySSOScopes)),
			AllowedDomains: textx.SplitList(svc.Get(keySSOAllowedDomains)),
			AutoCreate:     svc.GetBool(keySSOAutoCreate, true),
			LinkByEmail:    svc.GetBool(keySSOLinkByEmail, true),
			TrustEmail:     svc.GetBool(keySSOTrustEmail, false),
			PasswordLogin:  svc.GetBool(keySSOPasswordLogin, true),
		}
	}
	if s.DisplayName == "" {
		s.DisplayName = "SSO"
	}
	if s.GroupsClaim == "" {
		s.GroupsClaim = "groups"
	}
	if len(s.Scopes) == 0 {
		s.Scopes = []string{"openid", "email", "profile"}
	}
	for i, d := range s.AllowedDomains {
		s.AllowedDomains[i] = strings.ToLower(strings.TrimPrefix(d, "@"))
	}
	return s
}

// OIDCRedirectURL is the callback URL of a login started with r (on the address it came in on).
func (svc *Service) OIDCRedirectURL(r *http.Request) string {
	return svc.RequestURL(r) + oidcCallbackPath
}

// OIDCRedirectURLs are the callback URLs of all public addresses: each one must be registered at the
// identity provider for SSO to work on that address.
func (svc *Service) OIDCRedirectURLs() []string {
	out := []string{}
	for _, u := range svc.PublicURLs() {
		out = append(out, u+oidcCallbackPath)
	}
	return out
}

// ---------- secrets (AES-256-GCM, key file in DATA_DIR) ----------

// SecretKeyPath is the location of the AES key for stored secrets.
func (svc *Service) SecretKeyPath() string { return filepath.Join(svc.cfg.DataDir, "secret.key") }

// SecretKey loads DATA_DIR/secret.key or creates it (0600) on first use.
func (svc *Service) SecretKey() ([]byte, error) {
	svc.keyOnce.Do(func() { svc.key, svc.keyErr = secrets.LoadOrCreateKey(svc.SecretKeyPath()) })
	return svc.key, svc.keyErr
}

// EncryptSecret encrypts plain for the setting name (the name is bound as associated data).
func (svc *Service) EncryptSecret(name, plain string) (string, error) {
	key, err := svc.SecretKey()
	if err != nil {
		return "", err
	}
	return secrets.Encrypt(key, name, plain)
}

// DecryptSecret reverses EncryptSecret; it fails for a different name or key.
func (svc *Service) DecryptSecret(name, stored string) (string, error) {
	key, err := svc.SecretKey()
	if err != nil {
		return "", err
	}
	return secrets.Decrypt(key, name, stored)
}

// SecretGet returns the decrypted secret or "" (unset or undecryptable — logged, never the value).
func (svc *Service) SecretGet(name string) string {
	stored := svc.Get(name)
	if stored == "" {
		return ""
	}
	plain, err := svc.DecryptSecret(name, stored)
	if err != nil {
		log.Printf("settings: cannot decrypt %s (%v) — was secret.key replaced? Re-enter it in the admin menu.", name, err)
		return ""
	}
	return plain
}

// SecretSet stores plain encrypted under name ("" clears it).
func (svc *Service) SecretSet(q store.Querier, name, plain string) error {
	if plain == "" {
		return Set(q, name, "")
	}
	enc, err := svc.EncryptSecret(name, plain)
	if err != nil {
		return err
	}
	return Set(q, name, enc)
}

// ---------- validation helpers ----------

var (
	hostnameRe    = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$|^\[[0-9A-Fa-f:.]+\]$`)
	scopeRe       = regexp.MustCompile(`^[A-Za-z0-9_:./-]{1,64}$`)
	claimRe       = regexp.MustCompile(`^[A-Za-z0-9_:./-]{1,64}$`)
	emailDomainRe = regexp.MustCompile(`^@?[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
)

// NormalizeOrigin validates an http(s) origin (scheme + host[:port], nothing else) and returns it without a trailing slash.
func NormalizeOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 200 {
		return "", errors.New("URL too long")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errors.New("must be an http(s) URL like https://kanban.example.com")
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("must not contain a path, query or fragment")
	}
	host := strings.ToLower(u.Host)
	host = stripDefaultPort(u.Scheme, host)
	return u.Scheme + "://" + host, nil
}

// normalizeIssuer validates an OIDC issuer URL (http(s), host, optional path, no query/fragment). It is
// kept as entered: a trailing slash is part of the issuer and must match the provider's.
func normalizeIssuer(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if len(raw) > 300 {
		return "", errors.New("issuer URL too long")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errors.New("issuer must be an http(s) URL")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("issuer must not contain a query or fragment")
	}
	return raw, nil
}

func validSMTPFrom(s string) error {
	if s == "" {
		return nil
	}
	if len(s) > 200 || strings.ContainsAny(s, "\r\n") {
		return errors.New("invalid sender address")
	}
	if _, err := mail.ParseAddress(s); err != nil {
		return fmt.Errorf("invalid sender address: %v", err)
	}
	return nil
}

// oidcEnabled reports whether the legacy OIDC_* variables configure a provider.
func (c Config) oidcEnabled() bool { return c.OIDCIssuer != "" && c.OIDCClientID != "" }
