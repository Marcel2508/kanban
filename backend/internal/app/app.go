package app

import (
	"context"
	"errors"
	"io"
	"kanban/internal/mail"
	"kanban/internal/realtime"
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

// App is the application: database, live-update hub, mailer, login limiter and the HTTP router.
type App struct {
	cfg    Config
	db     *store.DB
	hub    *realtime.Hub
	mailer *mail.Mailer
	outbox mail.Outbox // where notification e-mails go (the mailer; tests record)
	limit  *loginLimiter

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
	cfg := loadConfig()
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "attachments"), 0o755); err != nil {
		log.Fatalf("data dir: %v", err)
	}
	db, err := store.Open(filepath.Join(cfg.DataDir, "kanban.db"))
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
	go app.mailer.Run()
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
		log.Printf("%s listening on :%s (app url %s, smtp configured: %v)", app.appName(), cfg.Port, app.appURL(), app.mailer.Configured())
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

// newApp wires an App; runtime settings (admin menu) are read through its accessors.
func newApp(cfg Config, db *store.DB) *App {
	a := &App{cfg: cfg, db: db, hub: realtime.New(), limit: newLoginLimiter()}
	a.mailer = mail.New(a.smtpSettings)
	a.outbox = a.mailer
	return a
}

func (a *App) cleanupLoop() {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, store.Now())
		if err := pruneNotifications(a.db); err != nil {
			log.Printf("prune notifications: %v", err)
		}
		<-t.C
	}
}

// internalHandler is the full router, used to dispatch MCP tool calls in-process.
func (a *App) internalHandler() http.Handler {
	a.routerOnce.Do(func() { a.router = a.routes() })
	return a.router
}
