package app

// Server-Sent Events: the per-project stream (board live updates) and the per-user stream
// (notifications). They live in the wiring layer because they need the hub's subscriptions
// and re-validate the caller's session on every ping.

import (
	"encoding/json"
	"fmt"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"net/http"
	"time"
)

// projectEvents serves GET /api/projects/{key}/events.
func (a *App) projectEvents(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := a.authz.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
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

	ch := a.hub.Subscribe(p.ID)
	defer a.hub.Unsubscribe(p.ID, ch)
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case e, ok := <-ch:
			if !ok {
				return nil
			}
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", b)
			if rc.Flush() != nil {
				return nil
			}
		case <-ping.C:
			// Stop streaming when the user was removed from the project or deactivated.
			if !a.stillAllowed(r, p.ID) {
				return nil
			}
			fmt.Fprint(w, ": ping\n\n")
			if rc.Flush() != nil {
				return nil
			}
		}
	}
}

// stillAllowed re-validates a long-lived stream: the session/token must still be valid
// (not logged out, revoked or expired), the user active, and the project still visible.
func (a *App) stillAllowed(r *http.Request, pid int64) bool {
	u, err := a.auth.CurrentUser(r)
	if err != nil || u == nil {
		return false
	}
	role, err := a.authz.Role(u, pid)
	return err == nil && role != ""
}

// userEvents serves GET /api/me/events, the personal stream ({type:"notification"}).
func (a *App) userEvents(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	if !a.hub.Acquire(u.ID) {
		return httpx.NewError(429, "too_many_streams", "too many open event streams")
	}
	defer a.hub.Release(u.ID)
	rc := http.NewResponseController(w)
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

	ch := a.hub.SubscribeUser(u.ID)
	defer a.hub.UnsubscribeUser(u.ID, ch)
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case e, ok := <-ch:
			if !ok {
				return nil
			}
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", b)
			if rc.Flush() != nil {
				return nil
			}
		case <-ping.C:
			// The session/token must still be valid and belong to the same active user.
			if cu, err := a.auth.CurrentUser(r); err != nil || cu == nil || cu.ID != u.ID {
				return nil
			}
			fmt.Fprint(w, ": ping\n\n")
			if rc.Flush() != nil {
				return nil
			}
		}
	}
}
