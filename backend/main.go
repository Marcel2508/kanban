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
	Port         string
	DataDir      string
	AppURL       string
	AppName      string
	MaxUploadMB  int64
	CookieSecure bool
	TrustProxy   bool // trust X-Forwarded-For / X-Real-IP (only behind a reverse proxy)

	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string
	SMTPSecurity string // starttls | tls | none

	SetupToken string // optional: required to claim a fresh instance via the setup page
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
		AppURL:       strings.TrimRight(env("APP_URL", "http://localhost:8080"), "/"),
		AppName:      env("APP_NAME", "Kanban"),
		SMTPHost:     env("SMTP_HOST", ""),
		SMTPUser:     env("SMTP_USER", ""),
		SMTPPassword: env("SMTP_PASSWORD", ""),
		SMTPFrom:     env("SMTP_FROM", ""),
		SMTPSecurity: strings.ToLower(env("SMTP_SECURITY", "starttls")),
		SetupToken:   env("SETUP_TOKEN", ""),
	}
	c.SMTPPort, _ = strconv.Atoi(env("SMTP_PORT", "587"))
	c.MaxUploadMB, _ = strconv.ParseInt(env("MAX_UPLOAD_MB", "25"), 10, 64)
	if c.MaxUploadMB <= 0 {
		c.MaxUploadMB = 25
	}
	switch strings.ToLower(env("TRUST_PROXY", "false")) {
	case "true", "1", "yes":
		c.TrustProxy = true
	}
	switch strings.ToLower(env("COOKIE_SECURE", "auto")) {
	case "true", "1", "yes":
		c.CookieSecure = true
	case "false", "0", "no":
		c.CookieSecure = false
	default:
		c.CookieSecure = strings.HasPrefix(c.AppURL, "https://")
	}
	if c.SMTPFrom == "" {
		c.SMTPFrom = c.SMTPUser
	}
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
	cfg := loadConfig()
	trustProxyHeaders = cfg.TrustProxy
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "attachments"), 0o755); err != nil {
		log.Fatalf("data dir: %v", err)
	}
	db, err := openDB(filepath.Join(cfg.DataDir, "kanban.db"))
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer db.Close()

	app := &App{
		cfg:    cfg,
		db:     db,
		hub:    newHub(),
		mailer: newMailer(cfg),
		limit:  newLoginLimiter(),
	}
	if needed, err := app.setupNeeded(); err == nil && needed {
		if cfg.SetupToken == "" {
			log.Printf("WARNING: no users yet - the first visitor of %s can create the admin account. Set SETUP_TOKEN to protect the setup page.", cfg.AppURL)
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
		log.Printf("%s listening on :%s (app url %s, smtp configured: %v)", cfg.AppName, cfg.Port, cfg.AppURL, app.mailer.configured())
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

func (a *App) cleanupLoop() {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, nowStr())
		<-t.C
	}
}
