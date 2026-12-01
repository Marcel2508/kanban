package app

import (
	"bufio"
	"context"
	"encoding/json"
	"kanban/internal/realtime"
	"net/http"
	"strings"
	"testing"
	"time"
)

func subscriberCount(h *realtime.Hub, pid int64) int { return h.SubscriberCount(pid) }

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

	events := make(chan realtime.Event, 16)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			line := sc.Text()
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				var e realtime.Event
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

// One stream per tab: /api/events carries the personal events and, with ?project, the project's.
func TestCombinedEventStream(t *testing.T) {
	f := newFixture(t)
	if code, _ := f.client().do("GET", "/api/events", nil); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
	if code, _ := f.outsider.do("GET", "/api/events?project=WEB", nil); code != 404 {
		t.Fatalf("outsider: %d", code)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", f.srv.URL+"/api/events?project=web", nil)
	res, err := f.viewer.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("events: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	events := make(chan realtime.Event, 16)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var e realtime.Event
				if json.Unmarshal([]byte(data), &e) == nil {
					events <- e
				}
			}
		}
		close(events)
	}()
	vic := f.uid["vic"]
	waitFor(t, "stream subscribed", func() bool {
		return subscriberCount(f.app.hub, f.pid) == 1 && f.app.hub.UserSubscriberCount(vic) == 1
	})

	// A project event and a personal notification (the viewer is mentioned) arrive on the same stream.
	is := f.createIssue(f.member, map[string]any{"title": "live"})
	f.member.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "hi @vic"}, 201, nil)
	seen := map[string]bool{}
	timeout := time.After(5 * time.Second)
	for !seen["issue"] || !seen["notification"] {
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatalf("stream closed, seen %v", seen)
			}
			seen[e.Type] = true
		case <-timeout:
			t.Fatalf("missing events, seen %v", seen)
		}
	}
	// Disconnecting releases both subscriptions.
	cancel()
	waitFor(t, "subscriptions released", func() bool {
		return subscriberCount(f.app.hub, f.pid) == 0 && f.app.hub.UserSubscriberCount(vic) == 0
	})
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Losing access to the project ends only the project part of a combined stream: the page is told
// (project_deleted) and the personal events keep coming. Without ?project, only personal events come.
func TestCombinedStreamOutlivesTheProject(t *testing.T) {
	old := streamPing
	streamPing = 50 * time.Millisecond
	defer func() { streamPing = old }()
	f := newFixture(t)
	vic := f.uid["vic"]

	open := func(path string) (<-chan realtime.Event, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, "GET", f.srv.URL+path, nil)
		res, err := f.viewer.hc.Do(req)
		if err != nil || res.StatusCode != 200 {
			cancel()
			t.Fatalf("%s: %v %v", path, err, res)
		}
		events := make(chan realtime.Event, 16)
		go func() {
			defer res.Body.Close()
			sc := bufio.NewScanner(res.Body)
			for sc.Scan() {
				if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
					var e realtime.Event
					if json.Unmarshal([]byte(data), &e) == nil {
						events <- e
					}
				}
			}
			close(events)
		}()
		return events, cancel
	}

	personalOnly, cancelA := open("/api/events?project=")
	defer cancelA()
	events, cancelB := open("/api/events?project=WEB")
	defer cancelB()
	waitFor(t, "streams subscribed", func() bool {
		return subscriberCount(f.app.hub, f.pid) == 1 && f.app.hub.UserSubscriberCount(vic) == 2
	})
	f.createIssue(f.member, map[string]any{"title": "only for the project stream"})
	select {
	case e := <-personalOnly:
		t.Fatalf("personal-only stream got a project event: %+v", e)
	case <-time.After(300 * time.Millisecond):
	}
	if e := <-events; e.Type != "issue" {
		t.Fatalf("project stream event = %+v", e)
	}

	// vic loses WEB: the next ping drops the project part, the stream stays open.
	f.owner.must("DELETE", "/api/projects/WEB/members/"+itoa(vic), nil, 200, nil)
	// (the removal itself is a "project" event; the ping then finds the project gone)
	timeout := time.After(3 * time.Second)
	for gone := false; !gone; {
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatal("stream closed instead of dropping the project")
			}
			gone = e.Type == "project_deleted"
		case <-timeout:
			t.Fatal("no project_deleted after losing the project")
		}
	}
	waitFor(t, "project part released, personal part kept", func() bool {
		return subscriberCount(f.app.hub, f.pid) == 0 && f.app.hub.UserSubscriberCount(vic) == 2
	})
}
