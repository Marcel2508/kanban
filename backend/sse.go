package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type Event struct {
	Type     string `json:"type"` // issue | issue_deleted | project | project_deleted | notification
	IssueKey string `json:"issue_key,omitempty"`
	ActorID  int64  `json:"actor_id"`
}

type Hub struct {
	mu       sync.Mutex
	subs     map[int64]map[chan Event]struct{} // project id → project streams
	userSubs map[int64]map[chan Event]struct{} // user id → personal streams (notifications)
	conns    map[int64]int                     // open event streams per user
	closed   bool
}

// maxStreamsPerUser bounds open SSE connections per user (many tabs are fine, thousands are not).
const maxStreamsPerUser = 30

func newHub() *Hub {
	return &Hub{subs: map[int64]map[chan Event]struct{}{}, userSubs: map[int64]map[chan Event]struct{}{}, conns: map[int64]int{}}
}

// acquire reserves a stream slot for a user; false when the per-user limit is reached.
func (h *Hub) acquire(uid int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conns == nil {
		h.conns = map[int64]int{}
	}
	if h.conns[uid] >= maxStreamsPerUser {
		return false
	}
	h.conns[uid]++
	return true
}

func (h *Hub) release(uid int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conns[uid] <= 1 {
		delete(h.conns, uid)
	} else {
		h.conns[uid]--
	}
}

func (h *Hub) subscribe(pid int64) chan Event {
	ch := make(chan Event, 32)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(ch)
		return ch
	}
	if h.subs[pid] == nil {
		h.subs[pid] = map[chan Event]struct{}{}
	}
	h.subs[pid][ch] = struct{}{}
	return ch
}

func (h *Hub) unsubscribe(pid int64, ch chan Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[pid][ch]; ok {
		delete(h.subs[pid], ch)
		close(ch)
	}
}

func (h *Hub) publish(pid int64, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[pid] {
		select {
		case ch <- e:
		default: // slow client: drop; it will refetch on the next event
		}
	}
}

func (h *Hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for pid, set := range h.subs {
		for ch := range set {
			close(ch)
		}
		delete(h.subs, pid)
	}
	for uid, set := range h.userSubs {
		for ch := range set {
			close(ch)
		}
		delete(h.userSubs, uid)
	}
}

// subscribeUser opens a personal stream for a user (e.g. notification events).
func (h *Hub) subscribeUser(uid int64) chan Event {
	ch := make(chan Event, 16)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(ch)
		return ch
	}
	if h.userSubs == nil {
		h.userSubs = map[int64]map[chan Event]struct{}{}
	}
	if h.userSubs[uid] == nil {
		h.userSubs[uid] = map[chan Event]struct{}{}
	}
	h.userSubs[uid][ch] = struct{}{}
	return ch
}

func (h *Hub) unsubscribeUser(uid int64, ch chan Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.userSubs[uid][ch]; ok {
		delete(h.userSubs[uid], ch)
		close(ch)
		if len(h.userSubs[uid]) == 0 {
			delete(h.userSubs, uid)
		}
	}
}

// publishUser sends an event to all open personal streams of one user.
func (h *Hub) publishUser(uid int64, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.userSubs[uid] {
		select {
		case ch <- e:
		default: // slow client: it refetches on the next event or focus
		}
	}
}

func (a *App) projectEvents(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !a.hub.acquire(u.ID) {
		return errStatus(429, "too_many_streams", "too many open event streams")
	}
	defer a.hub.release(u.ID)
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

	ch := a.hub.subscribe(p.ID)
	defer a.hub.unsubscribe(p.ID, ch)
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
	u, err := a.currentUser(r)
	if err != nil || u == nil {
		return false
	}
	role, err := a.roleForProjectID(u, pid)
	return err == nil && role != ""
}
