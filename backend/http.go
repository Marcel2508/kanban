package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

type apiError struct {
	Status int
	Code   string
	Msg    string
}

func (e *apiError) Error() string { return e.Code + ": " + e.Msg }

func errStatus(status int, code, msg string) *apiError {
	return &apiError{Status: status, Code: code, Msg: msg}
}

var (
	errNotFound  = errStatus(404, "not_found", "not found")
	errForbidden = errStatus(403, "forbidden", "forbidden")
)

func badRequest(msg string) *apiError { return errStatus(400, "validation", msg) }

// Size limits for free-text fields (runes).
const (
	maxDescription = 100_000
	maxComment     = 50_000
	maxShortText   = 120 // names of projects, lanes, sprints
	maxMediumText  = 5_000
)

// tooLong returns a 400 when s exceeds max runes.
func tooLong(s string, max int, field string) error {
	if utf8.RuneCountInString(s) > max {
		return errStatus(400, "too_long", fmt.Sprintf("%s is too long (max %d characters)", field, max))
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func writeErr(w http.ResponseWriter, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		writeJSON(w, ae.Status, map[string]string{"error": ae.Code, "message": ae.Msg})
		return
	}
	log.Printf("internal error: %v", err)
	writeJSON(w, 500, map[string]string{"error": "internal", "message": "internal server error"})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	if err := dec.Decode(v); err != nil {
		return badRequest("invalid json body")
	}
	return nil
}

func pathInt(r *http.Request, name string) (int64, error) {
	v, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, errNotFound
	}
	return v, nil
}

// handler returns an error; the wrapper renders it.
type handlerFn func(w http.ResponseWriter, r *http.Request, u *User) error

func (a *App) authed(h handlerFn) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := a.currentUser(r)
		if err != nil {
			writeErr(w, err)
			return
		}
		if u == nil {
			writeErr(w, errStatus(401, "unauthorized", "login required"))
			return
		}
		if err := h(w, r, u); err != nil {
			writeErr(w, err)
		}
	}
}

func (a *App) admin(h handlerFn) http.HandlerFunc {
	return a.authed(func(w http.ResponseWriter, r *http.Request, u *User) error {
		if !u.IsAdmin {
			return errForbidden
		}
		return h(w, r, u)
	})
}

func (a *App) public(h func(w http.ResponseWriter, r *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			writeErr(w, err)
		}
	}
}

// csrfGuard requires a custom header on state-changing API requests. Browsers
// cannot attach it cross-origin without a CORS preflight, which we never allow.
func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Bearer-token requests carry no ambient credentials, so CSRF does not apply.
		// Webhooks authenticate with their own shared secret and carry no cookies.
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/api/webhooks/") && bearerToken(r) == "" {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
			default:
				if r.Header.Get("X-Requested-With") == "" {
					writeErr(w, errStatus(403, "csrf", "missing X-Requested-With header"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// appCSP is the Content-Security-Policy for the app. Scripts only from our origin;
// 'unsafe-inline' styles are needed by the drag & drop library's injected <style> tags.
// Images are limited to our origin (no tracking pixels via Markdown).
const appCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; media-src 'self'; " +
	"object-src 'none'; frame-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"

func securityHeaders(next http.Handler) http.Handler {
	return securityHeadersWith(func() bool { return false }, next)
}

func securityHeadersWith(hsts func() bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", appCSP)
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		if hsts() {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) routes() http.Handler {
	m := http.NewServeMux()

	// setup & auth
	m.HandleFunc("GET /api/setup", a.public(a.getSetup))
	m.HandleFunc("GET /api/theme", a.public(a.getTheme))
	m.HandleFunc("GET /api/theme/logo", a.public(a.serveLogo))
	m.HandleFunc("POST /api/setup", a.public(a.postSetup))
	m.HandleFunc("POST /api/auth/login", a.public(a.login))
	m.HandleFunc("POST /api/auth/logout", a.public(a.logout))
	m.HandleFunc("GET /api/me", a.authed(a.getMe))
	m.HandleFunc("PATCH /api/me", a.authed(a.patchMe))
	m.HandleFunc("POST /api/me/password", a.authed(a.changePassword))

	// users
	m.HandleFunc("GET /api/users", a.authed(a.listUsers))
	m.HandleFunc("POST /api/users", a.admin(a.createUser))
	m.HandleFunc("PATCH /api/users/{id}", a.admin(a.updateUser))
	m.HandleFunc("GET /api/users/{id}/projects", a.admin(a.userProjects))

	// admin
	m.HandleFunc("GET /api/admin/smtp", a.admin(a.smtpStatus))
	m.HandleFunc("POST /api/admin/test-email", a.admin(a.testEmail))
	m.HandleFunc("PUT /api/admin/theme", a.admin(a.updateTheme))
	m.HandleFunc("POST /api/admin/theme/logo", a.admin(a.uploadLogo))
	m.HandleFunc("DELETE /api/admin/theme/logo", a.admin(a.deleteLogo))
	m.HandleFunc("GET /api/admin/settings/general", a.admin(a.getGeneralSettings))
	m.HandleFunc("PUT /api/admin/settings/general", a.admin(a.putGeneralSettings))
	m.HandleFunc("GET /api/admin/settings/email", a.admin(a.getEmailSettings))
	m.HandleFunc("PUT /api/admin/settings/email", a.admin(a.putEmailSettings))
	m.HandleFunc("GET /api/admin/settings/sso", a.admin(a.getSSOSettings))
	m.HandleFunc("PUT /api/admin/settings/sso", a.admin(a.putSSOSettings))
	m.HandleFunc("POST /api/admin/settings/sso/test", a.admin(a.testSSO))
	m.HandleFunc("GET /api/admin/settings/security", a.admin(a.getSecuritySettings))
	m.HandleFunc("PUT /api/admin/settings/security", a.admin(a.putSecuritySettings))

	// projects
	m.HandleFunc("GET /api/projects", a.authed(a.listProjects))
	m.HandleFunc("POST /api/projects", a.admin(a.createProject))
	m.HandleFunc("GET /api/projects/{key}", a.authed(a.getProject))
	m.HandleFunc("PATCH /api/projects/{key}", a.authed(a.updateProject))
	m.HandleFunc("DELETE /api/projects/{key}", a.admin(a.deleteProject))
	m.HandleFunc("GET /api/projects/{key}/events", a.authed(a.projectEvents))

	m.HandleFunc("POST /api/projects/{key}/lanes", a.authed(a.createLane))
	m.HandleFunc("PUT /api/projects/{key}/lanes/order", a.authed(a.orderLanes))
	m.HandleFunc("PATCH /api/lanes/{id}", a.authed(a.updateLane))
	m.HandleFunc("DELETE /api/lanes/{id}", a.authed(a.deleteLane))

	m.HandleFunc("PUT /api/projects/{key}/members/{userId}", a.authed(a.setMember))
	m.HandleFunc("DELETE /api/projects/{key}/members/{userId}", a.authed(a.removeMember))

	m.HandleFunc("POST /api/projects/{key}/sprints", a.authed(a.createSprint))
	m.HandleFunc("PATCH /api/sprints/{id}", a.authed(a.updateSprint))
	m.HandleFunc("POST /api/sprints/{id}/start", a.authed(a.startSprint))
	m.HandleFunc("POST /api/sprints/{id}/complete", a.authed(a.completeSprint))
	m.HandleFunc("DELETE /api/sprints/{id}", a.authed(a.deleteSprint))

	m.HandleFunc("POST /api/projects/{key}/versions", a.authed(a.createVersion))
	m.HandleFunc("PATCH /api/versions/{id}", a.authed(a.updateVersion))
	m.HandleFunc("DELETE /api/versions/{id}", a.authed(a.deleteVersion))

	// issues
	m.HandleFunc("GET /api/projects/{key}/issues", a.authed(a.listIssues))
	m.HandleFunc("POST /api/projects/{key}/issues", a.authed(a.createIssue))
	m.HandleFunc("GET /api/issues/{key}", a.authed(a.getIssue))
	m.HandleFunc("PATCH /api/issues/{key}", a.authed(a.updateIssue))
	m.HandleFunc("DELETE /api/issues/{key}", a.authed(a.deleteIssue))
	m.HandleFunc("POST /api/issues/{key}/move", a.authed(a.moveIssue))
	m.HandleFunc("POST /api/issues/{key}/watch", a.authed(a.watchIssue))
	m.HandleFunc("DELETE /api/issues/{key}/watch", a.authed(a.unwatchIssue))
	m.HandleFunc("POST /api/issues/{key}/comments", a.authed(a.createComment))
	m.HandleFunc("PATCH /api/comments/{id}", a.authed(a.updateComment))
	m.HandleFunc("DELETE /api/comments/{id}", a.authed(a.deleteComment))
	m.HandleFunc("POST /api/issues/{key}/attachments", a.authed(a.uploadAttachment))
	m.HandleFunc("GET /api/attachments/{id}", a.authed(a.downloadAttachment))
	m.HandleFunc("DELETE /api/attachments/{id}", a.authed(a.deleteAttachment))

	m.HandleFunc("GET /api/search", a.authed(a.search))

	// issue links
	m.HandleFunc("GET /api/projects/{key}/links", a.authed(a.listProjectLinks))
	m.HandleFunc("POST /api/issues/{key}/links", a.authed(a.createLink))
	m.HandleFunc("DELETE /api/links/{id}", a.authed(a.deleteLink))

	// in-app notifications
	m.HandleFunc("GET /api/notifications", a.authed(a.listNotifications))
	m.HandleFunc("POST /api/notifications/read", a.authed(a.markNotificationsRead))
	m.HandleFunc("GET /api/me/events", a.authed(a.userEvents))

	// GitLab integration
	m.HandleFunc("GET /api/projects/{key}/gitlab", a.authed(a.getGitLabSettings))
	m.HandleFunc("PUT /api/projects/{key}/gitlab", a.authed(a.updateGitLabSettings))
	m.HandleFunc("POST /api/projects/{key}/gitlab/secret", a.authed(a.rotateGitLabSecret))
	m.HandleFunc("GET /api/issues/{key}/refs", a.authed(a.listIssueRefs))
	m.HandleFunc("POST /api/webhooks/gitlab/{key}", a.public(a.gitlabWebhook)) // authenticated by X-Gitlab-Token

	// OIDC login
	m.HandleFunc("GET /api/auth/oidc/config", a.public(a.oidcConfig))
	m.HandleFunc("GET /api/auth/oidc/start", a.public(a.oidcStart))
	m.HandleFunc("GET /api/auth/oidc/callback", a.public(a.oidcCallback))

	// API tokens & MCP (AI agents)
	m.HandleFunc("GET /api/me/tokens", a.authed(a.listTokens))
	m.HandleFunc("POST /api/me/tokens", a.authed(a.createToken))
	m.HandleFunc("DELETE /api/me/tokens/{id}", a.authed(a.deleteToken))
	m.HandleFunc("/mcp", a.mcpHandler)

	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, errNotFound)
	})
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := a.db.Ping(); err != nil {
			http.Error(w, "db down", 503)
			return
		}
		w.Write([]byte("ok"))
	})
	m.Handle("/", spaHandler())

	return securityHeadersWith(func() bool { return strings.HasPrefix(a.appURL(), "https://") }, csrfGuard(m))
}

// spaHandler serves the embedded React build and falls back to index.html.
func spaHandler() http.Handler {
	dist, err := fs.Sub(webFS, "web/dist")
	if err != nil {
		log.Fatalf("embedded web: %v", err)
	}
	fileServer := http.FileServer(http.FS(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if f, err := dist.Open(p); err == nil {
			st, _ := f.Stat()
			f.Close()
			if st != nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		idx, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			http.Error(w, "frontend not built", 404)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(idx)
	})
}
