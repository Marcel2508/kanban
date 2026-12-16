package app

import (
	"io/fs"
	"kanban/internal/auth"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/mcp"
	"kanban/web"
	"log"
	"net/http"
	"path"
	"strings"
)

// signedIn requires a logged-in user (session cookie or Bearer token) of the kinds allowed:
// team accounts, customer (external) accounts or both. A user who must change the password an
// admin set reaches only the routes wrapped with self until they did.
func (a *App) signedIn(team, customers, passwordChange bool, h httpx.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := a.auth.CurrentUser(r)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		if u == nil {
			httpx.WriteError(w, httpx.NewError(401, "unauthorized", "login required"))
			return
		}
		if (u.IsCustomer() && !customers) || (!u.IsCustomer() && !team) {
			// Customer accounts only reach the portal; the team's routes don't exist for them.
			httpx.WriteError(w, httpx.ErrNotFound)
			return
		}
		if u.MustChangePassword && !passwordChange {
			httpx.WriteError(w, httpx.NewError(403, "password_change_required", "choose a new password first"))
			return
		}
		if err := h(w, r, u); err != nil {
			httpx.WriteError(w, err)
		}
	}
}

// authed requires a logged-in team account. Customer (external) accounts get 404: every team route
// is closed to them, whatever the handler checks.
func (a *App) authed(h httpx.Handler) http.HandlerFunc { return a.signedIn(true, false, false, h) }

// self requires a logged-in team or customer account (own profile, password); it also serves a
// user who must change their password first.
func (a *App) self(h httpx.Handler) http.HandlerFunc { return a.signedIn(true, true, true, h) }

// customer requires a logged-in customer account (the portal API).
func (a *App) customer(h httpx.Handler) http.HandlerFunc { return a.signedIn(false, true, false, h) }

// admin requires a logged-in global admin.
func (a *App) admin(h httpx.Handler) http.HandlerFunc {
	return a.authed(func(w http.ResponseWriter, r *http.Request, u *domain.User) error {
		if !u.IsAdmin {
			return httpx.ErrForbidden
		}
		return h(w, r, u)
	})
}

// public serves a handler without authentication (it authenticates itself, if at all).
func public(h httpx.PublicHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			httpx.WriteError(w, err)
		}
	}
}

// csrfGuard requires a custom header on state-changing API requests. Browsers
// cannot attach it cross-origin without a CORS preflight, which we never allow.
func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Bearer-token requests carry no ambient credentials, so CSRF does not apply.
		// Webhooks and one-time upload links authenticate with their own secret and ignore cookies.
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/api/webhooks/") &&
			!strings.HasPrefix(r.URL.Path, "/api/uploads/") && auth.BearerToken(r) == "" {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
			default:
				if r.Header.Get("X-Requested-With") == "" {
					httpx.WriteError(w, httpx.NewError(403, "csrf", "missing X-Requested-With header"))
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

// securityHeaders sets the browser hardening headers; hsts reports whether to send HSTS
// (the public address the request came in on is https).
func securityHeaders(hsts func(*http.Request) bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", appCSP)
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		if hsts(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// routeRecorder registers handlers on a ServeMux and remembers every pattern, so tests can
// check that each route is classified (see the security suite).
type routeRecorder struct {
	mux      *http.ServeMux
	patterns []string
}

// HandleFunc registers h for pattern and records the pattern.
func (r *routeRecorder) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
	r.mux.HandleFunc(pattern, h)
}

// Handle registers h for pattern and records the pattern.
func (r *routeRecorder) Handle(pattern string, h http.Handler) {
	r.patterns = append(r.patterns, pattern)
	r.mux.Handle(pattern, h)
}

// RoutePatterns returns all registered route patterns (e.g. "GET /api/me", "/mcp").
func (a *App) RoutePatterns() []string {
	a.internalHandler()
	return append([]string(nil), a.routePatterns...)
}

func (a *App) routes() http.Handler {
	m := &routeRecorder{mux: http.NewServeMux()}
	defer func() { a.routePatterns = m.patterns }()

	// setup & auth
	m.HandleFunc("GET /api/setup", public(a.auth.GetSetup))
	m.HandleFunc("GET /api/theme", public(a.settings.GetTheme))
	m.HandleFunc("GET /api/theme/logo", public(a.settings.ServeLogo))
	m.HandleFunc("GET /manifest.webmanifest", public(a.settings.ServeManifest)) // add to home screen
	m.HandleFunc("POST /api/setup", public(a.auth.PostSetup))
	m.HandleFunc("POST /api/auth/login", public(a.auth.Login))
	m.HandleFunc("POST /api/auth/logout", public(a.auth.Logout))
	m.HandleFunc("POST /api/auth/password/forgot", public(a.auth.ForgotPassword))
	m.HandleFunc("POST /api/auth/password/token", public(a.auth.CheckPasswordToken))
	m.HandleFunc("POST /api/auth/password/reset", public(a.auth.ResetPassword))
	m.HandleFunc("GET /api/me", a.self(a.auth.GetMe))
	m.HandleFunc("PATCH /api/me", a.self(a.auth.PatchMe))
	m.HandleFunc("POST /api/me/password", a.self(a.auth.ChangePassword))

	// users
	m.HandleFunc("GET /api/users", a.authed(a.auth.ListUsers))
	m.HandleFunc("POST /api/users", a.admin(a.auth.CreateUser))
	m.HandleFunc("PATCH /api/users/{id}", a.admin(a.auth.UpdateUser))
	m.HandleFunc("DELETE /api/users/{id}", a.admin(a.auth.DeleteUser))
	m.HandleFunc("GET /api/users/{id}/projects", a.admin(a.auth.UserProjects))
	m.HandleFunc("POST /api/users/{id}/invite", a.authed(a.auth.ResendInvite))
	m.HandleFunc("POST /api/users/{id}/password-reset", a.admin(a.auth.AdminPasswordReset))

	// customers (companies using the portal)
	m.HandleFunc("GET /api/customers", a.admin(a.auth.ListCustomers))
	m.HandleFunc("POST /api/customers", a.admin(a.auth.CreateCustomer))
	m.HandleFunc("PATCH /api/customers/{id}", a.admin(a.auth.UpdateCustomer))
	m.HandleFunc("GET /api/customers/{id}/accounts", a.authed(a.auth.ListCustomerAccounts))
	m.HandleFunc("POST /api/customers/{id}/accounts", a.authed(a.auth.InviteAccount))

	// admin
	m.HandleFunc("GET /api/admin/smtp", a.admin(a.notify.SMTPStatus))
	m.HandleFunc("POST /api/admin/test-email", a.admin(a.notify.TestEmail))
	m.HandleFunc("PUT /api/admin/theme", a.admin(a.settings.UpdateTheme))
	m.HandleFunc("POST /api/admin/theme/logo", a.admin(a.settings.UploadLogo))
	m.HandleFunc("DELETE /api/admin/theme/logo", a.admin(a.settings.DeleteLogo))
	m.HandleFunc("GET /api/admin/settings/general", a.admin(a.settings.GetGeneral))
	m.HandleFunc("PUT /api/admin/settings/general", a.admin(a.settings.PutGeneral))
	m.HandleFunc("GET /api/admin/settings/email", a.admin(a.settings.GetEmail))
	m.HandleFunc("PUT /api/admin/settings/email", a.admin(a.settings.PutEmail))
	m.HandleFunc("GET /api/admin/settings/sso", a.admin(a.settings.GetSSO))
	m.HandleFunc("PUT /api/admin/settings/sso", a.admin(a.settings.PutSSO))
	m.HandleFunc("POST /api/admin/settings/sso/test", a.admin(a.settings.TestSSO))
	m.HandleFunc("GET /api/admin/settings/security", a.admin(a.settings.GetSecurity))
	m.HandleFunc("PUT /api/admin/settings/security", a.admin(a.settings.PutSecurity))

	// projects
	m.HandleFunc("GET /api/projects", a.authed(a.projects.List))
	m.HandleFunc("POST /api/projects", a.admin(a.projects.Create))
	m.HandleFunc("GET /api/projects/{key}", a.authed(a.projects.Get))
	m.HandleFunc("PATCH /api/projects/{key}", a.authed(a.projects.Update))
	m.HandleFunc("DELETE /api/projects/{key}", a.admin(a.projects.Delete))
	m.HandleFunc("GET /api/projects/{key}/events", a.authed(a.projectEvents))

	m.HandleFunc("POST /api/projects/{key}/lanes", a.authed(a.projects.CreateLane))
	m.HandleFunc("PUT /api/projects/{key}/lanes/order", a.authed(a.projects.OrderLanes))
	m.HandleFunc("PATCH /api/lanes/{id}", a.authed(a.projects.UpdateLane))
	m.HandleFunc("DELETE /api/lanes/{id}", a.authed(a.projects.DeleteLane))

	m.HandleFunc("PUT /api/projects/{key}/members/{userId}", a.authed(a.projects.SetMember))
	m.HandleFunc("DELETE /api/projects/{key}/members/{userId}", a.authed(a.projects.RemoveMember))
	m.HandleFunc("POST /api/projects/{key}/customers", a.authed(a.projects.AddCustomer))
	m.HandleFunc("DELETE /api/projects/{key}/customers/{customerId}", a.authed(a.projects.RemoveCustomer))

	m.HandleFunc("POST /api/projects/{key}/sprints", a.authed(a.planning.CreateSprint))
	m.HandleFunc("PATCH /api/sprints/{id}", a.authed(a.planning.UpdateSprint))
	m.HandleFunc("POST /api/sprints/{id}/start", a.authed(a.planning.StartSprint))
	m.HandleFunc("POST /api/sprints/{id}/complete", a.authed(a.planning.CompleteSprint))
	m.HandleFunc("DELETE /api/sprints/{id}", a.authed(a.planning.DeleteSprint))

	m.HandleFunc("POST /api/projects/{key}/issue-types", a.authed(a.planning.CreateType))
	m.HandleFunc("PATCH /api/issue-types/{id}", a.authed(a.planning.UpdateType))
	m.HandleFunc("DELETE /api/issue-types/{id}", a.authed(a.planning.DeleteType))
	m.HandleFunc("POST /api/projects/{key}/labels", a.authed(a.planning.CreateLabel))
	m.HandleFunc("PATCH /api/labels/{id}", a.authed(a.planning.UpdateLabel))
	m.HandleFunc("DELETE /api/labels/{id}", a.authed(a.planning.DeleteLabel))
	m.HandleFunc("POST /api/projects/{key}/versions", a.authed(a.planning.CreateVersion))
	m.HandleFunc("PATCH /api/versions/{id}", a.authed(a.planning.UpdateVersion))
	m.HandleFunc("DELETE /api/versions/{id}", a.authed(a.planning.DeleteVersion))

	// issues
	m.HandleFunc("GET /api/projects/{key}/issues", a.authed(a.issues.List))
	m.HandleFunc("POST /api/projects/{key}/issues", a.authed(a.issues.Create))
	m.HandleFunc("GET /api/issues/{key}", a.authed(a.issues.Get))
	m.HandleFunc("PATCH /api/issues/{key}", a.authed(a.issues.Update))
	m.HandleFunc("DELETE /api/issues/{key}", a.authed(a.issues.Delete))
	m.HandleFunc("POST /api/issues/{key}/move", a.authed(a.issues.Move))
	m.HandleFunc("POST /api/issues/{key}/clone", a.authed(a.issues.Clone))
	m.HandleFunc("POST /api/issues/{key}/watch", a.authed(a.issues.Watch))
	m.HandleFunc("DELETE /api/issues/{key}/watch", a.authed(a.issues.Unwatch))
	m.HandleFunc("POST /api/issues/{key}/comments", a.authed(a.issues.CreateComment))
	m.HandleFunc("PATCH /api/comments/{id}", a.authed(a.issues.UpdateComment))
	m.HandleFunc("DELETE /api/comments/{id}", a.authed(a.issues.DeleteComment))
	m.HandleFunc("POST /api/issues/{key}/attachments", a.authed(a.issues.UploadAttachment))
	m.HandleFunc("POST /api/issues/{key}/upload-link", a.authed(a.issues.CreateUploadLink))
	m.HandleFunc("POST /api/uploads/{ticket}", public(a.issues.UploadViaLink)) // the one-time link is the credential
	m.HandleFunc("GET /api/attachments/{id}", a.authed(a.issues.DownloadAttachment))
	m.HandleFunc("DELETE /api/attachments/{id}", a.authed(a.issues.DeleteAttachment))
	m.HandleFunc("PATCH /api/attachments/{id}", a.authed(a.issues.SetAttachmentExternal))
	m.HandleFunc("GET /api/issues/{key}/portal", a.authed(a.portal.Preview))
	m.HandleFunc("POST /api/attachments/{id}/download-link", a.authed(a.issues.CreateDownloadLink))
	m.HandleFunc("GET /api/downloads/{ticket}", public(a.issues.DownloadViaLink)) // the one-time link is the credential

	m.HandleFunc("GET /api/search", a.authed(a.issues.Search))

	// customer portal (customer accounts only)
	m.HandleFunc("GET /api/portal/projects", a.customer(a.portal.Projects))
	m.HandleFunc("GET /api/portal/tickets", a.customer(a.portal.List))
	m.HandleFunc("POST /api/portal/projects/{key}/tickets", a.customer(a.portal.Create))
	m.HandleFunc("GET /api/portal/tickets/{key}", a.customer(a.portal.Get))
	m.HandleFunc("POST /api/portal/tickets/{key}/comments", a.customer(a.portal.Reply))
	m.HandleFunc("POST /api/portal/tickets/{key}/close", a.customer(a.portal.Close))
	m.HandleFunc("POST /api/portal/tickets/{key}/attachments", a.customer(a.portal.Upload))
	m.HandleFunc("GET /api/portal/attachments/{id}", a.customer(a.portal.Download))

	// project export / import (one ZIP file per project)
	m.HandleFunc("GET /api/projects/{key}/export", a.authed(a.imports.ExportProject))
	m.HandleFunc("POST /api/admin/import", a.admin(a.imports.ImportProject))

	// issue links
	m.HandleFunc("GET /api/projects/{key}/links", a.authed(a.issues.ListLinks))
	m.HandleFunc("POST /api/issues/{key}/links", a.authed(a.issues.CreateLink))
	m.HandleFunc("PATCH /api/links/{id}", a.authed(a.issues.UpdateLink))
	m.HandleFunc("DELETE /api/links/{id}", a.authed(a.issues.DeleteLink))

	// in-app notifications
	m.HandleFunc("GET /api/notifications", a.authed(a.notify.List))
	m.HandleFunc("POST /api/notifications/read", a.authed(a.notify.MarkRead))
	m.HandleFunc("GET /api/me/events", a.authed(a.userEvents))
	m.HandleFunc("GET /api/events", a.authed(a.events))

	// GitLab integration
	m.HandleFunc("GET /api/projects/{key}/gitlab", a.authed(a.gitlab.GetSettings))
	m.HandleFunc("PUT /api/projects/{key}/gitlab", a.authed(a.gitlab.UpdateSettings))
	m.HandleFunc("POST /api/projects/{key}/gitlab/secret", a.authed(a.gitlab.RotateSecret))
	m.HandleFunc("GET /api/issues/{key}/refs", a.authed(a.gitlab.ListIssueRefs))
	m.HandleFunc("POST /api/webhooks/gitlab/{key}", public(a.gitlab.Webhook)) // authenticated by X-Gitlab-Token

	// OIDC login
	m.HandleFunc("GET /api/auth/oidc/config", public(a.auth.OIDCConfig))
	m.HandleFunc("GET /api/auth/oidc/start", public(a.auth.OIDCStart))
	m.HandleFunc("GET /api/auth/oidc/callback", public(a.auth.OIDCCallback))

	// API tokens & MCP (AI agents)
	m.HandleFunc("GET /api/me/tokens", a.authed(a.auth.ListTokens))
	m.HandleFunc("POST /api/me/tokens", a.authed(a.auth.CreateToken))
	m.HandleFunc("DELETE /api/me/tokens/{id}", a.authed(a.auth.DeleteToken))
	m.Handle("/mcp", mcp.New(mcpBackend{a}))

	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, httpx.ErrNotFound)
	})
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := a.db.Ping(); err != nil {
			http.Error(w, "db down", 503)
			return
		}
		w.Write([]byte("ok"))
	})
	m.Handle("/", spaHandler())

	return securityHeaders(func(r *http.Request) bool { return strings.HasPrefix(a.settings.RequestURL(r), "https://") }, csrfGuard(m.mux))
}

// spaHandler serves the embedded React build and falls back to index.html.
func spaHandler() http.Handler {
	dist, err := fs.Sub(web.Dist, "dist")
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
