package main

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
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

const (
	keyAppURL      = "general.app_url"
	keyMaxUploadMB = "general.max_upload_mb"
	keyTrustProxy  = "security.trust_proxy"

	keyEmailSaved   = "email.saved"
	keySMTPHost     = "email.smtp_host"
	keySMTPPort     = "email.smtp_port"
	keySMTPSecurity = "email.smtp_security"
	keySMTPUser     = "email.smtp_user"
	keySMTPPassword = "email.smtp_password" // encrypted
	keySMTPFrom     = "email.smtp_from"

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

	defaultMaxUploadMB = 25
	maxMaxUploadMB     = 1024
)

// ---------- general ----------

// appURL is the public base URL (no trailing slash) used for links, redirects and cookies.
func (a *App) appURL() string {
	if v := a.settingGet(keyAppURL); v != "" {
		return v
	}
	if a.cfg.AppURL != "" {
		return strings.TrimRight(a.cfg.AppURL, "/")
	}
	port := a.cfg.Port
	if port == "" {
		port = "8080"
	}
	return "http://localhost:" + port
}

// appURLConfigured reports whether a public URL was set (admin setting or APP_URL).
func (a *App) appURLConfigured() bool {
	return a.settingGet(keyAppURL) != "" || a.cfg.AppURL != ""
}

func (a *App) maxUploadMB() int64 {
	if n, err := strconv.ParseInt(a.settingGet(keyMaxUploadMB), 10, 64); err == nil && n > 0 {
		return n
	}
	if a.cfg.MaxUploadMB > 0 {
		return a.cfg.MaxUploadMB
	}
	return defaultMaxUploadMB
}

// trustProxyHeaders is a process-wide override (tests); the admin setting is the normal switch.
var trustProxyHeaders bool

func (a *App) trustProxy() bool {
	if trustProxyHeaders {
		return true
	}
	return a.settingGetBool(keyTrustProxy, a.cfg.TrustProxy)
}

// cookieSecure: Secure cookies whenever the public URL is https (COOKIE_SECURE=true/false still overrides).
func (a *App) cookieSecure() bool {
	switch a.cfg.CookieSecureMode {
	case "false":
		return false
	case "true":
		return true
	}
	return a.cfg.CookieSecure || strings.HasPrefix(a.appURL(), "https://")
}

// ---------- e-mail ----------

type smtpConf struct {
	Host, Security, User, Password, From, AppName string
	Port                                          int
}

func (s smtpConf) configured() bool { return s.Host != "" && s.From != "" }

func (a *App) smtpSettings() smtpConf {
	s := smtpConf{AppName: a.appName()}
	if a.settingGet(keyEmailSaved) == "" {
		s.Host, s.Port, s.Security = a.cfg.SMTPHost, a.cfg.SMTPPort, a.cfg.SMTPSecurity
		s.User, s.Password, s.From = a.cfg.SMTPUser, a.cfg.SMTPPassword, a.cfg.SMTPFrom
	} else {
		s.Host = a.settingGet(keySMTPHost)
		s.Port, _ = strconv.Atoi(a.settingGet(keySMTPPort))
		s.Security = a.settingGet(keySMTPSecurity)
		s.User = a.settingGet(keySMTPUser)
		s.Password = a.secretGet(keySMTPPassword)
		s.From = a.settingGet(keySMTPFrom)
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

// ---------- SSO / OIDC ----------

type ssoConf struct {
	Enabled                              bool
	Issuer, ClientID, ClientSecret       string
	DisplayName, AdminGroup, GroupsClaim string
	Scopes, AllowedDomains               []string
	AutoCreate, LinkByEmail, TrustEmail  bool
	PasswordLogin                        bool
}

// active: SSO is switched on and complete enough to start a login.
func (s ssoConf) active() bool { return s.Enabled && s.Issuer != "" && s.ClientID != "" }

// passwordRestricted: password login limited to admins (break-glass). Only while SSO is active,
// so a misconfiguration can never lock everyone out.
func (s ssoConf) passwordRestricted() bool { return !s.PasswordLogin && s.active() }

func (s ssoConf) fingerprint(redirect string) string {
	return strings.Join([]string{s.Issuer, s.ClientID, s.ClientSecret, strings.Join(s.Scopes, " "), redirect}, "\x00")
}

func splitList(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func (a *App) ssoSettings() ssoConf {
	var s ssoConf
	if a.settingGet(keySSOSaved) == "" {
		c := a.cfg
		s = ssoConf{
			Enabled: c.oidcEnabled(), Issuer: c.OIDCIssuer, ClientID: c.OIDCClientID, ClientSecret: c.OIDCClientSecret,
			DisplayName: c.OIDCDisplayName, AdminGroup: c.OIDCAdminGroup, GroupsClaim: c.OIDCGroupsClaim,
			Scopes: c.OIDCScopes, AllowedDomains: c.OIDCAllowedDomains,
			AutoCreate: !c.OIDCDisableAutoCreate, LinkByEmail: !c.OIDCDisableEmailLink, TrustEmail: c.OIDCTrustEmail,
			PasswordLogin: !c.DisablePasswordLogin,
		}
	} else {
		s = ssoConf{
			Enabled:        a.settingGetBool(keySSOEnabled, false),
			Issuer:         a.settingGet(keySSOIssuer),
			ClientID:       a.settingGet(keySSOClientID),
			ClientSecret:   a.secretGet(keySSOClientSecret),
			DisplayName:    a.settingGet(keySSODisplayName),
			AdminGroup:     a.settingGet(keySSOAdminGroup),
			GroupsClaim:    a.settingGet(keySSOGroupsClaim),
			Scopes:         splitList(a.settingGet(keySSOScopes)),
			AllowedDomains: splitList(a.settingGet(keySSOAllowedDomains)),
			AutoCreate:     a.settingGetBool(keySSOAutoCreate, true),
			LinkByEmail:    a.settingGetBool(keySSOLinkByEmail, true),
			TrustEmail:     a.settingGetBool(keySSOTrustEmail, false),
			PasswordLogin:  a.settingGetBool(keySSOPasswordLogin, true),
		}
	}
	s.Issuer = strings.TrimRight(s.Issuer, "/")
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

func (a *App) oidcRedirectURL() string { return a.appURL() + "/api/auth/oidc/callback" }

// ---------- secrets (AES-256-GCM, key file in DATA_DIR) ----------

const secretPrefix = "enc:v1:"

type secretKeyHolder struct {
	once sync.Once
	key  []byte
	err  error
}

// secretKeys is per data dir, so several apps (tests) can coexist in one process.
var secretKeys sync.Map // dataDir → *secretKeyHolder

func (a *App) secretKeyPath() string { return filepath.Join(a.cfg.DataDir, "secret.key") }

// secretKey loads DATA_DIR/secret.key or creates it (0600) on first use.
func (a *App) secretKey() ([]byte, error) {
	v, _ := secretKeys.LoadOrStore(a.secretKeyPath(), &secretKeyHolder{})
	h := v.(*secretKeyHolder)
	h.once.Do(func() { h.key, h.err = loadOrCreateKey(a.secretKeyPath()) })
	return h.key, h.err
}

func loadOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(key) != 32 {
			return nil, errors.New("secret.key is corrupt (expected 64 hex characters)")
		}
		return key, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) { // created concurrently
		return loadOrCreateKey(path)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.WriteString(hex.EncodeToString(key) + "\n"); err != nil {
		return nil, err
	}
	return key, nil
}

func (a *App) encryptSecret(name, plain string) (string, error) {
	key, err := a.secretKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	// The setting name is authenticated data: a ciphertext can't be moved to another key.
	out := gcm.Seal(nonce, nonce, []byte(plain), []byte(name))
	return secretPrefix + base64.StdEncoding.EncodeToString(out), nil
}

func (a *App) decryptSecret(name, stored string) (string, error) {
	if !strings.HasPrefix(stored, secretPrefix) {
		return "", errors.New("not an encrypted value")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, secretPrefix))
	if err != nil {
		return "", err
	}
	key, err := a.secretKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(name))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// secretGet returns the decrypted secret or "" (unset or undecryptable — logged, never the value).
func (a *App) secretGet(name string) string {
	stored := a.settingGet(name)
	if stored == "" {
		return ""
	}
	plain, err := a.decryptSecret(name, stored)
	if err != nil {
		log.Printf("settings: cannot decrypt %s (%v) — was secret.key replaced? Re-enter it in the admin menu.", name, err)
		return ""
	}
	return plain
}

func (a *App) secretSet(q querier, name, plain string) error {
	if plain == "" {
		return settingSet(q, name, "")
	}
	enc, err := a.encryptSecret(name, plain)
	if err != nil {
		return err
	}
	return settingSet(q, name, enc)
}

// ---------- validation helpers ----------

var (
	hostnameRe    = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$|^\[[0-9A-Fa-f:.]+\]$`)
	scopeRe       = regexp.MustCompile(`^[A-Za-z0-9_:./-]{1,64}$`)
	claimRe       = regexp.MustCompile(`^[A-Za-z0-9_:./-]{1,64}$`)
	emailDomainRe = regexp.MustCompile(`^@?[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
)

// normalizeOrigin validates an http(s) origin (scheme + host[:port], nothing else) and returns it without a trailing slash.
func normalizeOrigin(raw string) (string, error) {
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
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// normalizeIssuer validates an OIDC issuer URL (http(s), host, optional path, no query/fragment).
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
	return strings.TrimRight(raw, "/"), nil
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
