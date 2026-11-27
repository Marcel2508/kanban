// Package settings owns the runtime configuration: bootstrap values from the environment
// (Config), the admin-editable key/value settings with encrypted secrets, the effective
// values derived from both (public URL, upload limit, SMTP, SSO, proxy trust) and the
// branding (app name, accent color, logo). It also serves the admin settings endpoints.
package settings

import (
	"os"
	"strconv"
	"strings"
)

// Config is the bootstrap configuration from environment variables. Only PORT, DATA_DIR and
// SETUP_TOKEN are meant to be set by operators; the other variables are legacy fallbacks for
// settings that are now configured in the admin menu (see runtime.go for the effective values).
type Config struct {
	Port             string
	DataDir          string
	AppURL           string
	AppName          string
	MaxUploadMB      int64
	CookieSecure     bool
	CookieSecureMode string // COOKIE_SECURE: auto (default) | true | false
	TrustProxy       bool   // trust X-Forwarded-For / X-Real-IP (only behind a reverse proxy)

	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string
	SMTPSecurity string // starttls | tls | none

	SetupToken string // optional: required to claim a fresh instance via the setup page

	// OIDC / federated login (any OpenID Connect provider via issuer discovery).
	OIDCIssuer            string
	OIDCClientID          string
	OIDCClientSecret      string // optional for public clients (PKCE is always used)
	OIDCDisplayName       string
	OIDCScopes            []string
	OIDCDisableAutoCreate bool     // OIDC_AUTO_CREATE=false: only existing/linked users may log in
	OIDCDisableEmailLink  bool     // OIDC_LINK_BY_EMAIL=false: never link local accounts by email
	OIDCTrustEmail        bool     // OIDC_TRUST_EMAIL=true: treat email as verified when the IdP omits email_verified
	OIDCAllowedDomains    []string // lower-case email domains; empty = all
	OIDCAdminGroup        string
	OIDCGroupsClaim       string
	DisablePasswordLogin  bool // PASSWORD_LOGIN=false (only effective while OIDC is configured)
}

func envBool(key string, def bool) bool {
	switch strings.ToLower(Env(key, "")) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	}
	return def
}

func envList(key, def string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(Env(key, def), func(r rune) bool { return r == ',' || r == ' ' }) {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// Env returns the trimmed environment variable key, or def when it is unset or blank.
func Env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// LoadConfig reads the bootstrap configuration from the environment.
func LoadConfig() Config {
	c := Config{
		Port:         Env("PORT", "8080"),
		DataDir:      Env("DATA_DIR", "./data"),
		AppURL:       strings.TrimRight(Env("APP_URL", ""), "/"), // optional legacy fallback; admin setting preferred
		AppName:      Env("APP_NAME", "Kanban"),
		SMTPHost:     Env("SMTP_HOST", ""),
		SMTPUser:     Env("SMTP_USER", ""),
		SMTPPassword: Env("SMTP_PASSWORD", ""),
		SMTPFrom:     Env("SMTP_FROM", ""),
		SMTPSecurity: strings.ToLower(Env("SMTP_SECURITY", "starttls")),
		SetupToken:   Env("SETUP_TOKEN", ""),
	}
	c.SMTPPort, _ = strconv.Atoi(Env("SMTP_PORT", "587"))
	// 0 = not set via env (the admin setting or the built-in default applies, see config.go).
	c.MaxUploadMB, _ = strconv.ParseInt(Env("MAX_UPLOAD_MB", "0"), 10, 64)
	if c.MaxUploadMB < 0 {
		c.MaxUploadMB = 0
	}
	switch strings.ToLower(Env("TRUST_PROXY", "false")) {
	case "true", "1", "yes":
		c.TrustProxy = true
	}
	switch strings.ToLower(Env("COOKIE_SECURE", "auto")) {
	case "true", "1", "yes":
		c.CookieSecure, c.CookieSecureMode = true, "true"
	case "false", "0", "no":
		c.CookieSecure, c.CookieSecureMode = false, "false"
	default:
		c.CookieSecure, c.CookieSecureMode = strings.HasPrefix(c.AppURL, "https://"), "auto"
	}
	if c.SMTPFrom == "" {
		c.SMTPFrom = c.SMTPUser
	}
	c.OIDCIssuer = strings.TrimRight(Env("OIDC_ISSUER", ""), "/")
	c.OIDCClientID = Env("OIDC_CLIENT_ID", "")
	c.OIDCClientSecret = Env("OIDC_CLIENT_SECRET", "")
	c.OIDCDisplayName = Env("OIDC_DISPLAY_NAME", "SSO")
	c.OIDCScopes = envList("OIDC_SCOPES", "openid email profile")
	c.OIDCDisableAutoCreate = !envBool("OIDC_AUTO_CREATE", true)
	c.OIDCDisableEmailLink = !envBool("OIDC_LINK_BY_EMAIL", true)
	c.OIDCTrustEmail = envBool("OIDC_TRUST_EMAIL", false)
	for _, d := range envList("OIDC_ALLOWED_DOMAINS", "") {
		c.OIDCAllowedDomains = append(c.OIDCAllowedDomains, strings.ToLower(strings.TrimPrefix(d, "@")))
	}
	c.OIDCAdminGroup = Env("OIDC_ADMIN_GROUP", "")
	c.OIDCGroupsClaim = Env("OIDC_GROUPS_CLAIM", "groups")
	c.DisablePasswordLogin = !envBool("PASSWORD_LOGIN", true)
	return c
}
