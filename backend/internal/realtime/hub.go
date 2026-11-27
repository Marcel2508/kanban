// Package realtime is the in-process pub/sub hub behind the Server-Sent Events streams:
// one channel set per project (board live updates) and per user (notifications).
package realtime

import (
	"sync"
)

// Event is sent to stream subscribers as JSON.
type Event struct {
	Type     string `json:"type"` // issue | issue_deleted | project | project_deleted | notification
	IssueKey string `json:"issue_key,omitempty"`
	ActorID  int64  `json:"actor_id"`
}

// Hub fans events out to subscribers. Slow subscribers drop events instead of blocking publishers.
type Hub struct {
	mu       sync.Mutex
	subs     map[int64]map[chan Event]struct{} // project id → project streams
	userSubs map[int64]map[chan Event]struct{} // user id → personal streams (notifications)
	conns    map[int64]int                     // open event streams per user
	closed   bool
}

// MaxStreamsPerUser bounds open SSE connections per user (many tabs are fine, thousands are not).
const MaxStreamsPerUser = 30

// New returns an empty hub.
func New() *Hub {
	return &Hub{subs: map[int64]map[chan Event]struct{}{}, userSubs: map[int64]map[chan Event]struct{}{}, conns: map[int64]int{}}
}

// acquire reserves a stream slot for a user; false when the per-user limit is reached.
func (h *Hub) Acquire(uid int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conns == nil {
		h.conns = map[int64]int{}
	}
	if h.conns[uid] >= MaxStreamsPerUser {
		return false
	}
	h.conns[uid]++
	return true
}

func (h *Hub) Release(uid int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conns[uid] <= 1 {
		delete(h.conns, uid)
	} else {
		h.conns[uid]--
	}
}

func (h *Hub) Subscribe(pid int64) chan Event {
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

func (h *Hub) Unsubscribe(pid int64, ch chan Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[pid][ch]; ok {
		delete(h.subs[pid], ch)
		close(ch)
	}
}

func (h *Hub) Publish(pid int64, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[pid] {
		select {
		case ch <- e:
		default: // slow client: drop; it will refetch on the next event
		}
	}
}

func (h *Hub) CloseAll() {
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
func (h *Hub) SubscribeUser(uid int64) chan Event {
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

func (h *Hub) UnsubscribeUser(uid int64, ch chan Event) {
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
func (h *Hub) PublishUser(uid int64, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.userSubs[uid] {
		select {
		case ch <- e:
		default: // slow client: it refetches on the next event or focus
		}
	}
}

// SubscriberCount returns the number of open project streams (for tests and diagnostics).
func (h *Hub) SubscriberCount(pid int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[pid])
}

// UserSubscriberCount returns the number of open personal streams of a user.
func (h *Hub) UserSubscriberCount(uid int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.userSubs[uid])
}
