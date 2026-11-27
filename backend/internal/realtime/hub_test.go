package realtime

import (
	"testing"
	"time"
)

func TestHubPublishSubscribe(t *testing.T) {
	h := New()
	a1, a2, b := h.Subscribe(1), h.Subscribe(1), h.Subscribe(2)

	h.Publish(1, Event{Type: "issue", IssueKey: "WEB-1", ActorID: 7})
	for _, ch := range []chan Event{a1, a2} {
		select {
		case e := <-ch:
			if e.IssueKey != "WEB-1" || e.ActorID != 7 {
				t.Fatalf("event = %+v", e)
			}
		default:
			t.Fatal("subscriber of project 1 got nothing")
		}
	}
	select {
	case e := <-b:
		t.Fatalf("project 2 subscriber got %+v", e)
	default:
	}

	// Unsubscribe closes the channel; double unsubscribe is harmless.
	h.Unsubscribe(1, a1)
	if _, ok := <-a1; ok {
		t.Fatal("channel not closed after unsubscribe")
	}
	h.Unsubscribe(1, a1)

	// A slow subscriber does not block publishers.
	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			h.Publish(1, Event{Type: "issue"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("publish blocked on a full subscriber")
	}

	// closeAll closes everything; later subscriptions are closed immediately.
	h.CloseAll()
	if _, ok := <-b; ok {
		t.Fatal("closeAll did not close project 2 channel")
	}
	late := h.Subscribe(1)
	if _, ok := <-late; ok {
		t.Fatal("subscribe after closeAll returned an open channel")
	}
	h.Publish(1, Event{Type: "issue"}) // must not panic
}
