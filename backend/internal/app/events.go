package app

// Server-Sent Events: personal events (notifications) and project events (board live updates),
// combined in one stream per tab (/api/events). They live in the wiring layer because they need the hub's subscriptions
// and re-validate the caller's session on every ping.

import (
	"encoding/json"
	"fmt"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"net/http"
	"time"
)

// events serves GET /api/events?project=KEY: one stream per browser tab with the personal events
// ({type:"notification"}) and, with ?project, that project's events. Browsers allow only 6 HTTP/1.1
// connections per host across all tabs, so a tab must not hold more than one stream (plain http,
// or a proxy without HTTP/2, would otherwise stall every further request).
func (a *App) events(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var pid int64
	if key := r.URL.Query().Get("project"); key != "" {
		p, err := a.authz.Project(u, key)
		if err != nil {
			return err
		}
		pid = p.ID
	}
	return a.stream(w, r, u, true, pid)
}

// projectEvents serves GET /api/projects/{key}/events (older clients; the app uses /api/events).
func (a *App) projectEvents(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := a.authz.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	return a.stream(w, r, u, false, p.ID)
}

// userEvents serves GET /api/me/events (older clients; the app uses /api/events).
func (a *App) userEvents(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	return a.stream(w, r, u, true, 0)
}

// streamPing is how often a stream pings and re-validates the caller (shorter in tests).
var streamPing = 25 * time.Second

// stream writes the personal events (personal) and/or a project's events (pid > 0) until the client
// goes away. Every streamPing it pings and re-validates the session (and the project membership).
func (a *App) stream(w http.ResponseWriter, r *http.Request, u *domain.User, personal bool, pid int64) error {
	if !a.hub.Acquire(u.ID) {
		return httpx.NewError(429, "too_many_streams", "too many open event streams")
	}
	defer a.hub.Release(u.ID)
	rc := http.NewResponseController(w)
	// Long-lived stream: lift the server-wide read/write timeouts for this request.
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	fmt.Fprint(w, "retry: 3000\n: connected\n\n")
	if err := rc.Flush(); err != nil {
		return nil
	}

	var userCh, projectCh chan realtime.Event // nil channels never deliver
	if personal {
		userCh = a.hub.SubscribeUser(u.ID)
		defer a.hub.UnsubscribeUser(u.ID, userCh)
	}
	if pid > 0 {
		projectCh = a.hub.Subscribe(pid)
		defer a.hub.Unsubscribe(pid, projectCh)
	}
	send := func(e realtime.Event) bool {
		b, _ := json.Marshal(e)
		fmt.Fprintf(w, "data: %s\n\n", b)
		return rc.Flush() == nil
	}
	ping := time.NewTicker(streamPing)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case e, ok := <-userCh:
			if !ok || !send(e) {
				return nil
			}
		case e, ok := <-projectCh:
			if !ok || !send(e) {
				return nil
			}
		case <-ping.C:
			session, project := a.stillAllowed(r, u.ID, pid)
			if !session || (!project && !personal) {
				return nil
			}
			if !project {
				// The project is gone for this user (removed, deleted): keep the personal events and
				// tell the page, which leaves the project like on project_deleted.
				a.hub.Unsubscribe(pid, projectCh)
				projectCh, pid = nil, 0
				if !send(realtime.Event{Type: realtime.TypeProjectDeleted}) {
					return nil
				}
			}
			fmt.Fprint(w, ": ping\n\n")
			if rc.Flush() != nil {
				return nil
			}
		}
	}
}

// stillAllowed re-validates a long-lived stream: session reports whether the session/token is still
// valid (not logged out, revoked or expired) and belongs to the same active user; project whether the
// project (pid > 0) is still visible to them (always true without a project).
func (a *App) stillAllowed(r *http.Request, uid, pid int64) (session, project bool) {
	u, err := a.auth.CurrentUser(r)
	if err != nil || u == nil || u.ID != uid {
		return false, false
	}
	if pid == 0 {
		return true, true
	}
	role, err := a.authz.Role(u, pid)
	return true, err == nil && role != ""
}
