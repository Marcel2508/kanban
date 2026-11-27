package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHubPublishSubscribe(t *testing.T) {
	h := newHub()
	a1, a2, b := h.subscribe(1), h.subscribe(1), h.subscribe(2)

	h.publish(1, Event{Type: "issue", IssueKey: "WEB-1", ActorID: 7})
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
	h.unsubscribe(1, a1)
	if _, ok := <-a1; ok {
		t.Fatal("channel not closed after unsubscribe")
	}
	h.unsubscribe(1, a1)

	// A slow subscriber does not block publishers.
	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			h.publish(1, Event{Type: "issue"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("publish blocked on a full subscriber")
	}

	// closeAll closes everything; later subscriptions are closed immediately.
	h.closeAll()
	if _, ok := <-b; ok {
		t.Fatal("closeAll did not close project 2 channel")
	}
	late := h.subscribe(1)
	if _, ok := <-late; ok {
		t.Fatal("subscribe after closeAll returned an open channel")
	}
	h.publish(1, Event{Type: "issue"}) // must not panic
}

func subscriberCount(h *Hub, pid int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[pid])
}

func TestProjectEventsStream(t *testing.T) {
	f := newFixture(t)

	// Non-members cannot subscribe.
	if code, _ := f.outsider.do("GET", "/api/projects/WEB/events", nil); code != 404 {
		t.Fatalf("outsider events: %d", code)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", f.srv.URL+"/api/projects/WEB/events", nil)
	res, err := f.viewer.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("events: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}

	events := make(chan Event, 16)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			line := sc.Text()
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				var e Event
				if json.Unmarshal([]byte(data), &e) == nil {
					events <- e
				}
			}
		}
		close(events)
	}()

	// Wait until the handler has subscribed.
	deadline := time.Now().Add(2 * time.Second)
	for subscriberCount(f.app.hub, f.pid) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("stream never subscribed")
		}
		time.Sleep(10 * time.Millisecond)
	}

	expect := func(typ, key string) {
		t.Helper()
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatal("stream closed")
			}
			if e.Type != typ || (key != "" && e.IssueKey != key) {
				t.Fatalf("event = %+v, want %s %s", e, typ, key)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no %s event", typ)
		}
	}

	is := f.createIssue(f.member, map[string]any{"title": "live"})
	expect("issue", is.Key)
	f.member.must("POST", "/api/issues/"+is.Key+"/move", map[string]any{"lane_id": f.lanes[1].ID}, 200, nil)
	expect("issue", is.Key)
	f.owner.must("POST", "/api/projects/WEB/lanes", map[string]any{"name": "QA"}, 201, nil)
	expect("project", "")
	f.member.must("DELETE", "/api/issues/"+is.Key, nil, 200, nil)
	expect("issue_deleted", is.Key)

	// Disconnecting unsubscribes.
	cancel()
	deadline = time.Now().Add(2 * time.Second)
	for subscriberCount(f.app.hub, f.pid) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("subscriber not removed after disconnect")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
