// Package realtime is the in-process pub/sub hub behind the Server-Sent Events streams:
// one topic per project (board live updates) and one per user (notifications).
//
// Publishing never blocks: a subscriber whose buffer is full misses the event and is
// expected to refetch on the next one (events only say "something changed").
package realtime

import "sync"

// Event types sent to subscribers.
const (
	TypeIssue          = "issue"           // an issue changed (IssueKey set)
	TypeIssueDeleted   = "issue_deleted"   // an issue was deleted (IssueKey set)
	TypeProject        = "project"         // project settings, lanes, members, sprints … changed
	TypeProjectDeleted = "project_deleted" // the project is gone
	TypeNotification   = "notification"    // the user's notifications changed
)

// Event is sent to stream subscribers as JSON.
type Event struct {
	Type     string `json:"type"` // one of the Type* constants
	IssueKey string `json:"issue_key,omitempty"`
	ActorID  int64  `json:"actor_id"`
}

// Publisher is the write side of the hub. Feature code should depend on this interface
// rather than on *Hub, so tests can record events.
type Publisher interface {
	// Publish sends an event to all streams of a project.
	Publish(projectID int64, e Event)
	// PublishUser sends an event to all personal streams of a user.
	PublishUser(userID int64, e Event)
}

// MaxStreamsPerUser bounds open SSE connections per user (many tabs are fine, thousands are not).
const MaxStreamsPerUser = 30

// Buffer sizes per subscription; a full buffer drops events instead of blocking.
const (
	projectBuffer = 32
	userBuffer    = 16
)

// Hub fans events out to subscribers. It is safe for concurrent use.
type Hub struct {
	mu       sync.Mutex
	projects topics        // project id → project streams
	users    topics        // user id → personal streams (notifications)
	conns    map[int64]int // open event streams per user (Acquire/Release)
	closed   bool
}

var _ Publisher = (*Hub)(nil)

// New returns an empty hub.
func New() *Hub {
	return &Hub{projects: topics{}, users: topics{}, conns: map[int64]int{}}
}

// Acquire reserves a stream slot for a user; false when MaxStreamsPerUser is reached.
// Every successful Acquire must be paired with Release.
func (h *Hub) Acquire(uid int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conns[uid] >= MaxStreamsPerUser {
		return false
	}
	h.conns[uid]++
	return true
}

// Release frees a slot reserved by Acquire.
func (h *Hub) Release(uid int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conns[uid] <= 1 {
		delete(h.conns, uid)
	} else {
		h.conns[uid]--
	}
}

// Subscribe opens a project stream. After CloseAll it returns an already closed channel.
func (h *Hub) Subscribe(pid int64) chan Event { return h.subscribe(h.projects, pid, projectBuffer) }

// Unsubscribe closes a project stream; unknown or already closed channels are ignored.
func (h *Hub) Unsubscribe(pid int64, ch chan Event) { h.unsubscribe(h.projects, pid, ch) }

// Publish sends an event to all streams of a project without blocking.
func (h *Hub) Publish(pid int64, e Event) { h.publish(h.projects, pid, e) }

// SubscribeUser opens a personal stream for a user (e.g. notification events).
func (h *Hub) SubscribeUser(uid int64) chan Event { return h.subscribe(h.users, uid, userBuffer) }

// UnsubscribeUser closes a personal stream.
func (h *Hub) UnsubscribeUser(uid int64, ch chan Event) { h.unsubscribe(h.users, uid, ch) }

// PublishUser sends an event to all personal streams of a user without blocking.
func (h *Hub) PublishUser(uid int64, e Event) { h.publish(h.users, uid, e) }

// CloseAll closes every stream (server shutdown); later subscriptions are closed at once.
func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	h.projects.closeAll()
	h.users.closeAll()
}

// SubscriberCount returns the number of open project streams (tests and diagnostics).
func (h *Hub) SubscriberCount(pid int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.projects[pid])
}

// UserSubscriberCount returns the number of open personal streams of a user.
func (h *Hub) UserSubscriberCount(uid int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.users[uid])
}

func (h *Hub) subscribe(t topics, id int64, buffer int) chan Event {
	ch := make(chan Event, buffer)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(ch)
		return ch
	}
	t.add(id, ch)
	return ch
}

func (h *Hub) unsubscribe(t topics, id int64, ch chan Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if t.remove(id, ch) {
		close(ch)
	}
}

func (h *Hub) publish(t topics, id int64, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range t[id] {
		select {
		case ch <- e:
		default: // slow subscriber: drop; it refetches on the next event
		}
	}
}

// topics maps a topic id to its subscriber channels. Not safe for concurrent use; the Hub
// guards it with its mutex.
type topics map[int64]map[chan Event]struct{}

func (t topics) add(id int64, ch chan Event) {
	if t[id] == nil {
		t[id] = map[chan Event]struct{}{}
	}
	t[id][ch] = struct{}{}
}

// remove deletes ch from the topic; it reports whether ch was subscribed.
func (t topics) remove(id int64, ch chan Event) bool {
	if _, ok := t[id][ch]; !ok {
		return false
	}
	delete(t[id], ch)
	if len(t[id]) == 0 {
		delete(t, id)
	}
	return true
}

func (t topics) closeAll() {
	for id, set := range t {
		for ch := range set {
			close(ch)
		}
		delete(t, id)
	}
}
