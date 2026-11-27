package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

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
	switch strings.ToLower(env(key, "")) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	}
	return def
}

func envList(key, def string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(env(key, def), func(r rune) bool { return r == ',' || r == ' ' }) {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func loadConfig() Config {
	c := Config{
		Port:         env("PORT", "8080"),
		DataDir:      env("DATA_DIR", "./data"),
		AppURL:       strings.TrimRight(env("APP_URL", ""), "/"), // optional legacy fallback; admin setting preferred
		AppName:      env("APP_NAME", "Kanban"),
		SMTPHost:     env("SMTP_HOST", ""),
		SMTPUser:     env("SMTP_USER", ""),
		SMTPPassword: env("SMTP_PASSWORD", ""),
		SMTPFrom:     env("SMTP_FROM", ""),
		SMTPSecurity: strings.ToLower(env("SMTP_SECURITY", "starttls")),
		SetupToken:   env("SETUP_TOKEN", ""),
	}
	c.SMTPPort, _ = strconv.Atoi(env("SMTP_PORT", "587"))
	// 0 = not set via env (the admin setting or the built-in default applies, see config.go).
	c.MaxUploadMB, _ = strconv.ParseInt(env("MAX_UPLOAD_MB", "0"), 10, 64)
	if c.MaxUploadMB < 0 {
		c.MaxUploadMB = 0
	}
	switch strings.ToLower(env("TRUST_PROXY", "false")) {
	case "true", "1", "yes":
		c.TrustProxy = true
	}
	switch strings.ToLower(env("COOKIE_SECURE", "auto")) {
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
	c.OIDCIssuer = strings.TrimRight(env("OIDC_ISSUER", ""), "/")
	c.OIDCClientID = env("OIDC_CLIENT_ID", "")
	c.OIDCClientSecret = env("OIDC_CLIENT_SECRET", "")
	c.OIDCDisplayName = env("OIDC_DISPLAY_NAME", "SSO")
	c.OIDCScopes = envList("OIDC_SCOPES", "openid email profile")
	c.OIDCDisableAutoCreate = !envBool("OIDC_AUTO_CREATE", true)
	c.OIDCDisableEmailLink = !envBool("OIDC_LINK_BY_EMAIL", true)
	c.OIDCTrustEmail = envBool("OIDC_TRUST_EMAIL", false)
	for _, d := range envList("OIDC_ALLOWED_DOMAINS", "") {
		c.OIDCAllowedDomains = append(c.OIDCAllowedDomains, strings.ToLower(strings.TrimPrefix(d, "@")))
	}
	c.OIDCAdminGroup = env("OIDC_ADMIN_GROUP", "")
	c.OIDCGroupsClaim = env("OIDC_GROUPS_CLAIM", "groups")
	c.DisablePasswordLogin = !envBool("PASSWORD_LOGIN", true)
	return c
}

type App struct {
	cfg    Config
	db     *DB
	hub    *Hub
	mailer *Mailer
	limit  *loginLimiter

	routerOnce sync.Once
	router     http.Handler
}

func main() {
	// `kanban` / `kanban serve` start the server; other subcommands (import, export, …) live in import_cli.go.
	os.Exit(runCommand(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// runServer is the HTTP server (the default command).
func runServer() {
	cfg := loadConfig()
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "attachments"), 0o755); err != nil {
		log.Fatalf("data dir: %v", err)
	}
	db, err := openDB(filepath.Join(cfg.DataDir, "kanban.db"))
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer db.Close()

	app := newApp(cfg, db)
	if _, err := app.secretKey(); err != nil { // create DATA_DIR/secret.key on first start
		log.Fatalf("secret key: %v", err)
	}
	if needed, err := app.setupNeeded(); err == nil && needed {
		if cfg.SetupToken == "" {
			log.Printf("WARNING: no users yet - the first visitor can create the admin account. Set SETUP_TOKEN to protect the setup page.")
		} else {
			log.Printf("setup pending: the setup page requires SETUP_TOKEN")
		}
	}
	go app.mailer.run()
	go app.cleanupLoop()

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           app.internalHandler(),
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       10 * time.Minute, // bounds slow request bodies (uploads); SSE lifts it per request
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	go func() {
		log.Printf("%s listening on :%s (app url %s, smtp configured: %v)", app.appName(), cfg.Port, app.appURL(), app.mailer.configured())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("shutting down")
	app.hub.closeAll()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	app.mailer.stop()
}

// newApp wires an App; runtime settings (admin menu) are read through its accessors.
func newApp(cfg Config, db *DB) *App {
	a := &App{cfg: cfg, db: db, hub: newHub(), mailer: newMailer(cfg), limit: newLoginLimiter()}
	a.mailer.conf = a.smtpSettings
	return a
}

func (a *App) cleanupLoop() {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, nowStr())
		if err := pruneNotifications(a.db); err != nil {
			log.Printf("prune notifications: %v", err)
		}
		<-t.C
	}
}
