// Package app wires the kanban server: it builds the feature services (auth, projects,
// planning, issues, notify, gitlab, settings, import/export) on one database, mounts their
// handlers on the router and runs the HTTP server and the command line.
package app

import (
	"context"
	"errors"
	"io"
	"kanban/internal/access"
	"kanban/internal/auth"
	"kanban/internal/blob"
	"kanban/internal/clock"
	"kanban/internal/gitlab"
	"kanban/internal/importer/writer"
	"kanban/internal/issues"
	"kanban/internal/mail"
	"kanban/internal/notify"
	"kanban/internal/planning"
	"kanban/internal/portal"
	"kanban/internal/projects"
	"kanban/internal/ratelimit"
	"kanban/internal/realtime"
	"kanban/internal/settings"
	"kanban/internal/store"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// App is the wired application: shared infrastructure plus one service per feature.
type App struct {
	cfg    settings.Config
	db     *store.DB
	hub    *realtime.Hub
	mailer *mail.Mailer
	clock  clock.Clock
	authz  access.Authorizer

	settings *settings.Service
	auth     *auth.Service
	projects *projects.Service
	planning *planning.Service
	issues   *issues.Service
	notify   *notify.Service
	gitlab   *gitlab.Service
	imports  *writer.Writer
	portal   *portal.Service

	routerOnce    sync.Once
	router        http.Handler
	routePatterns []string
}

// Main runs the kanban command line (server by default) and returns the process exit code.
// `kanban` / `kanban serve` start the server; other subcommands (import, export, …) live in import_cli.go.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runCommand(args, stdin, stdout, stderr)
}

// runServer is the HTTP server (the default command).
func runServer() {
	cfg := settings.LoadConfig()
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "attachments"), 0o755); err != nil {
		log.Fatalf("data dir: %v", err)
	}
	db, err := store.Open(filepath.Join(cfg.DataDir, "kanban.db"))
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer db.Close()

	app := newApp(cfg, db)
	if _, err := app.settings.SecretKey(); err != nil { // create DATA_DIR/secret.key on first start
		log.Fatalf("secret key: %v", err)
	}
	if needed, err := app.auth.SetupNeeded(); err == nil && needed {
		if cfg.SetupToken == "" {
			log.Printf("WARNING: no users yet - the first visitor can create the admin account. Set SETUP_TOKEN to protect the setup page.")
		} else {
			log.Printf("setup pending: the setup page requires SETUP_TOKEN")
		}
	}
	app.mailer.Start()
	go app.cleanupLoop()
	go app.digestLoop()

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           app.internalHandler(),
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       10 * time.Minute, // bounds slow request bodies (uploads); SSE lifts it per request
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	go func() {
		log.Printf("%s listening on :%s (app url %s, smtp configured: %v)", app.settings.AppName(), cfg.Port, app.settings.AppURL(), app.mailer.Configured())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("shutting down")
	app.hub.CloseAll()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	app.mailer.Stop()
}

// newApp wires all services on db. Runtime settings (admin menu) are read through
// the settings service on every use, so changes apply without a restart.
func newApp(cfg settings.Config, db *store.DB) *App {
	clk := clock.System{}
	hub := realtime.New()
	attachments := blob.Dir{Root: filepath.Join(cfg.DataDir, "attachments")}
	branding := blob.Dir{Root: filepath.Join(cfg.DataDir, "branding")}
	limiter := ratelimit.New(auth.LimiterWindow, clk)
	authz := access.Checker{DB: db}

	st := settings.New(cfg, db, branding)
	mailer := mail.New(st.SMTP)

	a := &App{cfg: cfg, db: db, hub: hub, mailer: mailer, clock: clk, authz: authz, settings: st}
	a.notify = &notify.Service{DB: db, Auth: authz, Site: st, Outbox: mailer, Mailer: mailer, Events: hub, Clock: clk}
	a.auth = &auth.Service{DB: db, Auth: authz, Site: st, Mailer: mailer, Events: hub, Clock: clk, Limiter: limiter}
	a.projects = &projects.Service{DB: db, Site: st, Auth: authz, Events: hub, Attachments: attachments}
	a.planning = &planning.Service{DB: db, Auth: authz, Events: hub, Clock: clk}
	a.issues = &issues.Service{DB: db, Auth: authz, Events: linkedEvents{hub, db}, Attachments: attachments, Limits: st, Notifier: a.notify, Clock: clk}
	a.auth.Assignments = a.issues
	a.auth.AccountMail = a.notify
	a.issues.CustomerMail = a.notify
	a.portal = &portal.Service{DB: db, Issues: a.issues, Events: linkedEvents{hub, db}, Mail: a.notify, Clock: clk, Limiter: limiter}
	a.gitlab = &gitlab.Service{DB: db, Auth: authz, Issues: a.issues, Site: st, Notifier: a.notify, Events: linkedEvents{hub, db}, Clock: clk, Limiter: limiter}
	a.imports = &writer.Writer{DB: db, Auth: authz, Site: st, Events: hub, Attachments: attachments, Clock: clk}
	return a
}

// cleanupLoop removes expired sessions and old notifications, hourly.
func (a *App) cleanupLoop() {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, clock.Stamp(a.clock))
		_, _ = a.db.Exec(`DELETE FROM user_tokens WHERE expires_at < ?`, clock.Stamp(a.clock))
		if err := notify.Prune(a.db, a.clock.Now()); err != nil {
			log.Printf("prune notifications: %v", err)
		}
		<-t.C
	}
}

// digestLoop sends bundled notification e-mails once they are due (see notify.FlushDigests).
func (a *App) digestLoop() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for range t.C {
		if err := a.notify.FlushDigests(); err != nil {
			log.Printf("notification digests: %v", err)
		}
		if err := a.notify.FlushPortal(); err != nil {
			log.Printf("customer e-mails: %v", err)
		}
	}
}

// internalHandler is the full router, used to dispatch MCP tool calls in-process.
func (a *App) internalHandler() http.Handler {
	a.routerOnce.Do(func() { a.router = a.routes() })
	return a.router
}
