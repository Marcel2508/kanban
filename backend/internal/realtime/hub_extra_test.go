package realtime

import (
	"sync"
	"testing"
	"time"
)

func TestAcquireReleaseLimit(t *testing.T) {
	h := New()
	for i := 0; i < MaxStreamsPerUser; i++ {
		if !h.Acquire(1) {
			t.Fatalf("acquire %d refused", i)
		}
	}
	if h.Acquire(1) {
		t.Fatal("limit not enforced")
	}
	if !h.Acquire(2) {
		t.Fatal("limit must be per user")
	}
	h.Release(1)
	if !h.Acquire(1) {
		t.Fatal("slot not freed by Release")
	}
	for i := 0; i < MaxStreamsPerUser+5; i++ { // over-release is harmless
		h.Release(1)
	}
	if !h.Acquire(1) {
		t.Fatal("acquire after full release")
	}
}

func TestUserTopics(t *testing.T) {
	h := New()
	a, b, other := h.SubscribeUser(1), h.SubscribeUser(1), h.SubscribeUser(2)
	h.PublishUser(1, Event{Type: TypeNotification, ActorID: 5})
	for _, ch := range []chan Event{a, b} {
		if e := <-ch; e.Type != TypeNotification || e.ActorID != 5 {
			t.Fatalf("event %+v", e)
		}
	}
	select {
	case e := <-other:
		t.Fatalf("other user received %+v", e)
	default:
	}
	if h.UserSubscriberCount(1) != 2 {
		t.Fatal("count")
	}
	h.UnsubscribeUser(1, a)
	h.UnsubscribeUser(1, a) // idempotent
	h.UnsubscribeUser(1, b)
	if h.UserSubscriberCount(1) != 0 {
		t.Fatal("empty topic not removed")
	}
	// Project and user topics are independent even with the same id.
	p := h.Subscribe(2)
	h.PublishUser(2, Event{Type: TypeNotification})
	select {
	case e := <-p:
		t.Fatalf("project stream received user event %+v", e)
	default:
	}
}

func TestCloseAllSemantics(t *testing.T) {
	h := New()
	p, u := h.Subscribe(1), h.SubscribeUser(1)
	h.CloseAll()
	for name, ch := range map[string]chan Event{"project": p, "user": u} {
		if _, ok := <-ch; ok {
			t.Fatalf("%s stream still open after CloseAll", name)
		}
	}
	// Unsubscribing already closed channels must not panic (double close).
	h.Unsubscribe(1, p)
	h.UnsubscribeUser(1, u)
	if _, ok := <-h.SubscribeUser(3); ok {
		t.Fatal("subscription after CloseAll is open")
	}
	h.PublishUser(1, Event{})
	h.CloseAll() // idempotent
}

func TestSlowSubscriberDrops(t *testing.T) {
	h := New()
	slow := h.Subscribe(1)
	for i := 0; i < projectBuffer*3; i++ {
		h.Publish(1, Event{Type: TypeIssue})
	}
	if got := len(slow); got != projectBuffer {
		t.Fatalf("buffered %d events, want %d (rest dropped)", got, projectBuffer)
	}
}

// TestConcurrentUse is meaningful under -race.
func TestConcurrentUse(t *testing.T) {
	h := New()
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				id := int64(i % 3)
				if h.Acquire(id) {
					ch := h.Subscribe(id)
					uch := h.SubscribeUser(id)
					h.Publish(id, Event{Type: TypeIssue})
					h.PublishUser(id, Event{Type: TypeNotification})
					h.Unsubscribe(id, ch)
					h.UnsubscribeUser(id, uch)
					h.Release(id)
				}
				_ = h.SubscriberCount(id)
			}
		}(i)
	}
	time.Sleep(50 * time.Millisecond)
	close(stop)
	wg.Wait()
	for id := int64(0); id < 3; id++ {
		if h.SubscriberCount(id) != 0 || h.UserSubscriberCount(id) != 0 {
			t.Fatalf("leaked subscriptions for %d", id)
		}
		if !h.Acquire(id) {
			t.Fatalf("leaked stream slots for %d", id)
		}
	}
}

func TestPublisherInterface(t *testing.T) {
	var p Publisher = New()
	p.Publish(1, Event{})
	p.PublishUser(1, Event{})
}
