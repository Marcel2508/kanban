package app

import (
	"bufio"
	"context"
	"encoding/json"
	"kanban/internal/domain"
	"kanban/internal/notify"
	"kanban/internal/realtime"
	"net/http"
	"strings"
	"testing"
	"time"
)

type notifList struct {
	Unread  int                       `json:"unread"`
	Items   []domain.NotificationItem `json:"items"`
	HasMore bool                      `json:"has_more"`
}

func listNotifs(t *testing.T, c *client, query string) notifList {
	t.Helper()
	var l notifList
	c.must("GET", "/api/notifications"+query, nil, 200, &l)
	return l
}

// waitNotifs polls until the client has at least n notifications (they are created asynchronously).
func waitNotifs(t *testing.T, c *client, n int) notifList {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		l := listNotifs(t, c, "")
		if len(l.Items) >= n {
			return l
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected %d notifications, got %d: %+v", n, len(l.Items), l.Items)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func kindsOf(items []domain.NotificationItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Kind
	}
	return out
}

// settle gives async notification goroutines time to finish before asserting absence.
func settle() { time.Sleep(150 * time.Millisecond) }

func TestNotificationsCreatedOnEvents(t *testing.T) {
	f := newFixture(t)
	// In-app notifications are independent of the e-mail preference.
	f.member.must("PATCH", "/api/me", map[string]any{"notify_email": false}, 200, nil)

	// Assign on create → "assigned" for mia, nothing for the actor (admin).
	is := f.createIssue(f.admin, map[string]any{"title": "Fix login", "assignee_id": f.uid["mia"]})
	l := waitNotifs(t, f.member, 1)
	if l.Items[0].Kind != "assigned" || l.Items[0].IssueKey != is.Key || l.Items[0].ActorName != "Admin" || l.Unread != 1 {
		t.Fatalf("assigned notification = %+v (unread %d)", l.Items[0], l.Unread)
	}
	if l.Items[0].IssueTitle != "Fix login" || l.Items[0].ProjectKey != "WEB" || l.Items[0].ActorID == nil || *l.Items[0].ActorID != f.uid["admin"] {
		t.Fatalf("notification fields = %+v", l.Items[0])
	}
	settle()
	if got := listNotifs(t, f.admin, ""); len(got.Items) != 0 {
		t.Fatalf("actor got notifications: %+v", got.Items)
	}

	// Comment by owner mentioning mia: mia gets only "mention" (no duplicate "comment"),
	// the reporter (admin, a watcher) gets "comment", the actor nothing.
	f.owner.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "@mia please check"}, 201, nil)
	l = waitNotifs(t, f.member, 2)
	if l.Items[0].Kind != "mention" || !strings.Contains(l.Items[0].Detail, "please check") {
		t.Fatalf("mention = %+v", l.Items[0])
	}
	adm := waitNotifs(t, f.admin, 1)
	if adm.Items[0].Kind != "comment" || adm.Items[0].ActorName != "Ollie" {
		t.Fatalf("admin comment notification = %+v", adm.Items[0])
	}
	settle()
	if got := listNotifs(t, f.member, ""); len(got.Items) != 2 {
		t.Fatalf("mia should have exactly assigned+mention, got %v", kindsOf(got.Items))
	}
	if got := listNotifs(t, f.owner, ""); len(got.Items) != 0 {
		t.Fatalf("commenting actor got notifications: %v", kindsOf(got.Items))
	}

	// Status change by mia → watchers (admin, ollie) get "status" with "old → new"; mia not.
	f.member.must("PATCH", "/api/issues/"+is.Key, map[string]any{"lane_id": f.lanes[1].ID}, 200, nil)
	adm = waitNotifs(t, f.admin, 2)
	if adm.Items[0].Kind != "status" || !strings.Contains(adm.Items[0].Detail, "→") {
		t.Fatalf("status notification = %+v", adm.Items[0])
	}
	waitNotifs(t, f.owner, 1)
	settle()
	if got := listNotifs(t, f.member, ""); len(got.Items) != 2 {
		t.Fatalf("status actor got a notification: %v", kindsOf(got.Items))
	}

	// Long details are truncated.
	long := strings.Repeat("x", 2000)
	f.owner.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "@mia " + long}, 201, nil)
	l = waitNotifs(t, f.member, 3)
	if n := len([]rune(l.Items[0].Detail)); n > notify.DetailMax+1 {
		t.Fatalf("detail not truncated: %d runes", n)
	}
}

func TestNotificationsGenericKindAndActorName(t *testing.T) {
	f := newFixture(t)
	is := f.createIssue(f.admin, map[string]any{"title": "MR target", "assignee_id": f.uid["mia"]})
	waitNotifs(t, f.member, 1)
	// A non-user actor (e.g. the GitLab integration) with a future kind.
	if err := f.app.notify.Send(notify.Notification{Kind: "gitlab_mr", IssueID: is.ID, ActorName: "GitLab", Detail: "!12 merged", Recipients: []int64{f.uid["mia"]}}); err != nil {
		t.Fatal(err)
	}
	l := listNotifs(t, f.member, "")
	if l.Items[0].Kind != "gitlab_mr" || l.Items[0].ActorName != "GitLab" || l.Items[0].ActorID != nil || l.Items[0].Detail != "!12 merged" {
		t.Fatalf("generic notification = %+v", l.Items[0])
	}
}

func TestNotificationsHiddenWithoutProjectAccess(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.admin, map[string]any{"title": "A", "assignee_id": f.uid["mia"]})
	waitNotifs(t, f.member, 1)

	f.admin.must("DELETE", "/api/projects/WEB/members/"+itoa(f.uid["mia"]), nil, 200, nil)
	if l := listNotifs(t, f.member, ""); len(l.Items) != 0 || l.Unread != 0 {
		t.Fatalf("notifications visible after losing access: %+v", l)
	}
	// Restored access → visible again (rows were filtered, not deleted).
	f.admin.must("PUT", "/api/projects/WEB/members/"+itoa(f.uid["mia"]), map[string]any{"role": "member"}, 200, nil)
	if l := listNotifs(t, f.member, ""); len(l.Items) != 1 || l.Unread != 1 {
		t.Fatalf("notifications after re-adding: %+v", l)
	}

	// Deleting the issue removes its notifications.
	l := listNotifs(t, f.member, "")
	f.admin.must("DELETE", "/api/issues/"+l.Items[0].IssueKey, nil, 200, nil)
	if l := listNotifs(t, f.member, ""); len(l.Items) != 0 {
		t.Fatalf("notifications of deleted issue still listed: %+v", l.Items)
	}

	// Unauthenticated access is rejected.
	if code, _ := f.client().do("GET", "/api/notifications", nil); code != 401 {
		t.Fatalf("unauthenticated list: %d", code)
	}
}

func TestNotificationsPaginationAndReadState(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 5; i++ {
		f.createIssue(f.admin, map[string]any{"title": "Issue " + itoa(int64(i)), "assignee_id": f.uid["mia"]})
	}
	all := waitNotifs(t, f.member, 5)
	if all.Unread != 5 {
		t.Fatalf("unread = %d", all.Unread)
	}
	// Newest first.
	for i := 1; i < len(all.Items); i++ {
		if all.Items[i].ID >= all.Items[i-1].ID {
			t.Fatal("not sorted newest first")
		}
	}

	page1 := listNotifs(t, f.member, "?limit=2")
	if len(page1.Items) != 2 || !page1.HasMore {
		t.Fatalf("page1 = %+v", page1)
	}
	page2 := listNotifs(t, f.member, "?limit=2&before="+itoa(page1.Items[1].ID))
	if len(page2.Items) != 2 || page2.Items[0].ID >= page1.Items[1].ID {
		t.Fatalf("page2 = %+v", page2)
	}
	for _, q := range []string{"?limit=0", "?limit=x", "?before=abc"} {
		if code, _ := f.member.do("GET", "/api/notifications"+q, nil); code != 400 {
			t.Fatalf("%s: %d, want 400", q, code)
		}
	}
	if l := listNotifs(t, f.member, "?limit=100000"); len(l.Items) != 5 {
		t.Fatalf("limit cap: %d", len(l.Items))
	}

	// Mark two as read.
	var res struct {
		Unread int `json:"unread"`
	}
	f.member.must("POST", "/api/notifications/read", map[string]any{"ids": []int64{all.Items[0].ID, all.Items[1].ID}}, 200, &res)
	if res.Unread != 3 {
		t.Fatalf("unread after mark = %d", res.Unread)
	}
	if l := listNotifs(t, f.member, "?unread=1"); len(l.Items) != 3 {
		t.Fatalf("unread filter = %d", len(l.Items))
	}
	if l := listNotifs(t, f.member, ""); !l.Items[0].Read || l.Items[2].Read {
		t.Fatalf("read flags wrong: %+v", l.Items)
	}

	// Another user cannot mark mia's notifications.
	f.owner.must("POST", "/api/notifications/read", map[string]any{"ids": []int64{all.Items[2].ID}}, 200, nil)
	f.owner.must("POST", "/api/notifications/read", map[string]any{"all": true}, 200, nil)
	if l := listNotifs(t, f.member, ""); l.Unread != 3 {
		t.Fatalf("foreign mark-read affected mia: unread %d", l.Unread)
	}

	// Validation.
	if code, data := f.member.do("POST", "/api/notifications/read", map[string]any{}); code != 400 {
		t.Fatalf("empty body: %d %s", code, data)
	}
	ids := make([]int64, notify.MarkReadMaxIDs+1)
	if code, _ := f.member.do("POST", "/api/notifications/read", map[string]any{"ids": ids}); code != 400 {
		t.Fatalf("too many ids: %d", code)
	}

	// Mark all.
	f.member.must("POST", "/api/notifications/read", map[string]any{"all": true}, 200, &res)
	if res.Unread != 0 {
		t.Fatalf("unread after all = %d", res.Unread)
	}
}

func TestNotificationsUserEventStream(t *testing.T) {
	f := newFixture(t)

	if code, _ := f.client().do("GET", "/api/me/events", nil); code != 401 {
		t.Fatalf("unauthenticated stream: %d", code)
	}

	open := func(c *client) (<-chan realtime.Event, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, "GET", f.srv.URL+"/api/me/events", nil)
		if c.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+c.bearer)
		}
		res, err := c.hc.Do(req)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
			cancel()
			t.Fatalf("stream: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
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
	waitSubscribed := func(uid int64, n int) {
		deadline := time.Now().Add(2 * time.Second)
		for {
			got := f.app.hub.UserSubscriberCount(uid)
			if got >= n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("user %d: %d streams subscribed, want %d", uid, got, n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	expect := func(ch <-chan realtime.Event) {
		t.Helper()
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatal("stream closed")
			}
			if e.Type != "notification" {
				t.Fatalf("event = %+v", e)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no notification event")
		}
	}

	// Cookie session stream for mia and a token stream for ollie.
	miaEvents, cancelMia := open(f.member)
	defer cancelMia()
	token := newToken(t, f.owner, "bell")
	ollieEvents, cancelOllie := open(f.bearerClient(token))
	defer cancelOllie()
	waitSubscribed(f.uid["mia"], 1)
	waitSubscribed(f.uid["ollie"], 1)

	// Assigning mia notifies only mia's stream.
	f.createIssue(f.admin, map[string]any{"title": "Live", "assignee_id": f.uid["mia"]})
	expect(miaEvents)
	select {
	case e := <-ollieEvents:
		t.Fatalf("ollie received mia's event: %+v", e)
	case <-time.After(200 * time.Millisecond):
	}

	// Marking read pings the user's own streams (other tabs refresh).
	f.member.must("POST", "/api/notifications/read", map[string]any{"all": true}, 200, nil)
	expect(miaEvents)

	// Closing the stream unsubscribes.
	cancelMia()
	deadline := time.Now().Add(2 * time.Second)
	for {
		got := f.app.hub.UserSubscriberCount(f.uid["mia"])
		if got == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("stream not unsubscribed after disconnect")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPruneNotifications(t *testing.T) {
	f := newFixture(t)
	is := f.createIssue(f.admin, map[string]any{"title": "Prune"})
	db := f.app.db
	old := time.Now().UTC().Add(-100 * 24 * time.Hour).Format(time.RFC3339)
	recent := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	ins := func(uid int64, created string, read bool) {
		var readAt any
		if read {
			readAt = created
		}
		if _, err := db.Exec(`INSERT INTO notifications (user_id, issue_id, kind, read_at, created_at) VALUES (?, ?, 'comment', ?, ?)`, uid, is.ID, readAt, created); err != nil {
			t.Fatal(err)
		}
	}
	mia, ollie := f.uid["mia"], f.uid["ollie"]
	ins(mia, old, true)     // deleted: read and older than retention
	ins(mia, old, false)    // kept: unread
	ins(mia, recent, true)  // kept: recent
	ins(mia, recent, false) // kept
	for i := 0; i < notify.PerUserCap+10; i++ {
		ins(ollie, recent, false)
	}
	if err := notify.Prune(db, time.Now()); err != nil {
		t.Fatal(err)
	}
	count := func(uid int64) (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ?`, uid).Scan(&n)
		return
	}
	if n := count(mia); n != 3 {
		t.Fatalf("mia: %d notifications after prune, want 3", n)
	}
	if n := count(ollie); n != notify.PerUserCap {
		t.Fatalf("ollie: %d notifications after prune, want %d", n, notify.PerUserCap)
	}
	// The newest ones survive the cap.
	var minID, maxID int64
	_ = db.QueryRow(`SELECT MIN(id), MAX(id) FROM notifications WHERE user_id = ?`, ollie).Scan(&minID, &maxID)
	if maxID-minID+1 != notify.PerUserCap {
		t.Fatalf("cap kept wrong rows: %d..%d", minID, maxID)
	}
}
