package notify

import (
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/mail"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/store/storetest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSite struct{ digest time.Duration }

func (fakeSite) AppName() string { return "Kanban" }
func (fakeSite) AppURL() string  { return "https://kanban.test" }
func (fakeSite) ProjectURL(stored string) string {
	if stored != "" {
		return stored
	}
	return "https://kanban.test"
}
func (fakeSite) SMTP() mail.Settings          { return mail.Settings{Host: "smtp.test", From: "kanban@test"} }
func (s *fakeSite) MailDigest() time.Duration { return s.digest }
func (fakeSite) Accent() string               { return "" }

type recOutbox struct {
	mu   sync.Mutex
	msgs []mail.Message
}

func (o *recOutbox) Enqueue(m mail.Message) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.msgs = append(o.msgs, m)
}

type recEvents struct {
	mu   sync.Mutex
	user map[int64][]realtime.Event
}

func (e *recEvents) Publish(int64, realtime.Event) {}
func (e *recEvents) PublishUser(uid int64, ev realtime.Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.user[uid] = append(e.user[uid], ev)
}

type fixture struct {
	db                                *store.DB
	svc                               *Service
	out                               *recOutbox
	ev                                *recEvents
	clk                               *clock.Fake
	site                              *fakeSite
	pid, lane                         int64
	issue                             int64
	actor, mia, ollie, outsider, gone int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := storetest.Open(t)
	pid, lane := storetest.Project(t, db, "WEB")
	f := &fixture{db: db, out: &recOutbox{}, site: &fakeSite{}, ev: &recEvents{user: map[int64][]realtime.Event{}},
		clk: clock.NewFake(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC))}
	f.actor = storetest.User(t, db, "actor", false)
	f.mia = storetest.User(t, db, "mia", false)
	f.ollie = storetest.User(t, db, "ollie", false)
	f.outsider = storetest.User(t, db, "outsider", false)
	f.gone = storetest.User(t, db, "gone", false)
	for _, uid := range []int64{f.actor, f.mia, f.ollie, f.gone} {
		storetest.Member(t, db, pid, uid, "member")
	}
	if _, err := db.Exec(`UPDATE users SET notify_email = 0 WHERE id = ?`, f.ollie); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE users SET is_active = 0 WHERE id = ?`, f.gone); err != nil {
		t.Fatal(err)
	}
	f.issue = storetest.Issue(t, db, pid, lane, 7, "Login broken", 1)
	f.pid, f.lane = pid, lane
	f.svc = &Service{DB: db, Auth: access.Checker{DB: db}, Site: f.site, Outbox: f.out, Events: f.ev, Clock: f.clk}
	return f
}

func (f *fixture) inbox(t *testing.T, uid int64) []string {
	t.Helper()
	rows, err := f.db.Query(`SELECT kind || ':' || detail || ':' || created_at FROM notifications WHERE user_id = ? ORDER BY id`, uid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func TestSendFansOutToVisibleRecipients(t *testing.T) {
	f := newFixture(t)
	err := f.svc.Send(Notification{Kind: "comment", IssueID: f.issue, ActorID: f.actor, Detail: "looks good\nship it",
		Recipients: []int64{f.actor, f.mia, f.ollie, f.outsider, f.gone}})
	if err != nil {
		t.Fatal(err)
	}
	want := "comment:looks good\nship it:2026-03-01T12:00:00Z"
	if got := f.inbox(t, f.mia); len(got) != 1 || got[0] != want {
		t.Fatalf("mia inbox: %q", got)
	}
	if got := f.inbox(t, f.ollie); len(got) != 1 {
		t.Fatalf("ollie (e-mail off) still gets the in-app notification: %q", got)
	}
	for name, uid := range map[string]int64{"actor": f.actor, "outsider": f.outsider, "inactive": f.gone} {
		if got := f.inbox(t, uid); len(got) != 0 {
			t.Errorf("%s notified: %q", name, got)
		}
	}
	if len(f.ev.user[f.mia]) != 1 || f.ev.user[f.mia][0].Type != realtime.TypeNotification || len(f.ev.user[f.outsider]) != 0 {
		t.Fatalf("live events: %v", f.ev.user)
	}
	if len(f.out.msgs) != 1 || f.out.msgs[0].To != "mia@example.com" {
		t.Fatalf("mails: %+v", f.out.msgs)
	}
	m := f.out.msgs[0]
	if !strings.Contains(m.Subject, "[WEB-7]") || !strings.Contains(m.Body, "> ship it") || !strings.Contains(m.Body, "https://kanban.test/i/WEB-7") {
		t.Fatalf("mail content: %+v", m)
	}
}

func TestSendDefaultsToWatchersAndHonoursExclude(t *testing.T) {
	f := newFixture(t)
	for _, uid := range []int64{f.mia, f.ollie} {
		if _, err := f.db.Exec(`INSERT INTO watchers (issue_id, user_id) VALUES (?, ?)`, f.issue, uid); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.svc.Send(Notification{Kind: "status", IssueID: f.issue, ActorName: "GitLab", Detail: "To do → Done", Exclude: []int64{f.ollie}}); err != nil {
		t.Fatal(err)
	}
	if got := f.inbox(t, f.mia); len(got) != 1 || !strings.HasPrefix(got[0], "status:To do → Done") {
		t.Fatalf("mia: %q", got)
	}
	if got := f.inbox(t, f.ollie); len(got) != 0 {
		t.Fatalf("excluded watcher notified: %q", got)
	}
	if len(f.out.msgs) != 1 || !strings.Contains(f.out.msgs[0].Subject, "GitLab") {
		t.Fatalf("mail: %+v", f.out.msgs)
	}
}

func TestSendUnknownIssue(t *testing.T) {
	f := newFixture(t)
	if err := f.svc.Send(Notification{Kind: "comment", IssueID: 999, ActorID: f.actor, Recipients: []int64{f.mia}}); err == nil {
		t.Fatal("no error for a missing issue")
	}
}

func TestPruneUsesGivenTime(t *testing.T) {
	f := newFixture(t)
	if err := f.svc.Send(Notification{Kind: "comment", IssueID: f.issue, ActorID: f.actor, Recipients: []int64{f.mia}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE notifications SET read_at = created_at`); err != nil {
		t.Fatal(err)
	}
	created := f.clk.Now()
	if err := Prune(f.db, created.Add(notificationRetention-time.Hour)); err != nil || len(f.inbox(t, f.mia)) != 1 {
		t.Fatalf("pruned too early: %v", err)
	}
	if err := Prune(f.db, created.Add(notificationRetention+time.Hour)); err != nil || len(f.inbox(t, f.mia)) != 0 {
		t.Fatalf("read notification kept past retention: %v", err)
	}
}
