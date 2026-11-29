package notify

import (
	"kanban/internal/store/storetest"
	"strings"
	"testing"
	"time"
)

func (f *fixture) queued(t *testing.T, uid int64) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM mail_queue WHERE user_id = ?`, uid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *fixture) send(t *testing.T, n Notification) {
	t.Helper()
	if err := f.svc.Send(n); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) flush(t *testing.T) {
	t.Helper()
	if err := f.svc.FlushDigests(); err != nil {
		t.Fatal(err)
	}
}

func TestDigestBundlesMailsPerUser(t *testing.T) {
	f := newFixture(t)
	f.site.digest = 5 * time.Minute
	f.send(t, Notification{Kind: "comment", IssueID: f.issue, ActorID: f.actor, Detail: "first line\nsecond", Recipients: []int64{f.mia}})
	f.clk.Advance(2 * time.Minute)
	f.send(t, Notification{Kind: "status", IssueID: f.issue, ActorID: f.actor, Detail: "To do → Done", Recipients: []int64{f.mia, f.ollie}})
	if len(f.out.msgs) != 0 || f.queued(t, f.mia) != 2 || f.queued(t, f.ollie) != 0 {
		t.Fatalf("mails %d, queued mia %d, ollie (mail off) %d", len(f.out.msgs), f.queued(t, f.mia), f.queued(t, f.ollie))
	}
	if got := f.inbox(t, f.mia); len(got) != 2 {
		t.Fatalf("in-app notifications must stay immediate: %q", got)
	}

	f.clk.Advance(2 * time.Minute) // 4 minutes after the first event
	f.flush(t)
	if len(f.out.msgs) != 0 {
		t.Fatalf("sent before the window ended: %+v", f.out.msgs)
	}
	f.clk.Advance(time.Minute)
	f.flush(t)
	if len(f.out.msgs) != 1 || f.queued(t, f.mia) != 0 {
		t.Fatalf("after the window: %d mails, %d queued", len(f.out.msgs), f.queued(t, f.mia))
	}
	m := f.out.msgs[0]
	if m.To != "mia@example.com" || m.Subject != "[WEB-7] 2 updates – Login broken" {
		t.Fatalf("subject %q to %q", m.Subject, m.To)
	}
	for _, want := range []string{"There were 2 notifications", "WEB-7: Login broken", "- actor commented on WEB-7\n> first line\n> second",
		"- actor changed the status of WEB-7: To do → Done", "Open issue: https://kanban.test/i/WEB-7"} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, m.Body)
		}
	}
	if strings.Index(m.Body, "commented") > strings.Index(m.Body, "changed the status") {
		t.Error("events not in order of occurrence")
	}
	f.flush(t)
	if len(f.out.msgs) != 1 {
		t.Fatal("digest sent twice")
	}
}

func TestDigestSeveralIssuesAndSingleEvent(t *testing.T) {
	f := newFixture(t)
	f.site.digest = time.Minute
	other := storetest.Issue(t, f.db, f.pid, f.lane, 8, "Dark mode", 2)
	f.send(t, Notification{Kind: "assigned", IssueID: f.issue, ActorID: f.actor, Recipients: []int64{f.mia}})
	f.send(t, Notification{Kind: "mention", IssueID: other, ActorID: f.actor, Detail: "@mia look", Recipients: []int64{f.mia}})
	// a single event of another user looks like an immediate mail
	f.send(t, Notification{Kind: "comment", IssueID: other, ActorID: f.mia, Detail: "on it", Recipients: []int64{f.actor}})
	f.clk.Advance(time.Minute)
	f.flush(t)
	if len(f.out.msgs) != 2 {
		t.Fatalf("mails: %+v", f.out.msgs)
	}
	byTo := map[string]string{}
	for _, m := range f.out.msgs {
		byTo[m.To] = m.Subject + "\n" + m.Body
	}
	mia := byTo["mia@example.com"]
	if !strings.HasPrefix(mia, "[Kanban] 2 notifications on 2 issues") || !strings.Contains(mia, "WEB-8: Dark mode") || !strings.Contains(mia, "> @mia look") {
		t.Fatalf("mia digest:\n%s", mia)
	}
	if !strings.HasPrefix(byTo["actor@example.com"], "[WEB-8] mia commented on WEB-8 – Dark mode") {
		t.Fatalf("single event:\n%s", byTo["actor@example.com"])
	}
}

func TestDigestRechecksRecipientAtSendTime(t *testing.T) {
	f := newFixture(t)
	f.site.digest = time.Minute
	f.send(t, Notification{Kind: "comment", IssueID: f.issue, ActorID: f.actor, Detail: "x", Recipients: []int64{f.mia, f.actor}})
	f.send(t, Notification{Kind: "comment", IssueID: f.issue, ActorID: f.mia, Detail: "y", Recipients: []int64{f.actor}})
	if _, err := f.db.Exec(`UPDATE users SET notify_email = 0 WHERE id = ?`, f.mia); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`DELETE FROM project_members WHERE user_id = ?`, f.actor); err != nil {
		t.Fatal(err)
	}
	f.clk.Advance(time.Minute)
	f.flush(t)
	if len(f.out.msgs) != 0 || f.queued(t, f.mia) != 0 || f.queued(t, f.actor) != 0 {
		t.Fatalf("mails %+v, queue mia %d actor %d", f.out.msgs, f.queued(t, f.mia), f.queued(t, f.actor))
	}
}

func TestDigestTurnedOffFlushesQueue(t *testing.T) {
	f := newFixture(t)
	f.site.digest = time.Hour
	f.send(t, Notification{Kind: "comment", IssueID: f.issue, ActorID: f.actor, Recipients: []int64{f.mia}})
	f.site.digest = 0
	f.flush(t)
	if len(f.out.msgs) != 1 || f.queued(t, f.mia) != 0 {
		t.Fatalf("pending mail not sent after turning bundling off: %+v", f.out.msgs)
	}
	f.send(t, Notification{Kind: "comment", IssueID: f.issue, ActorID: f.actor, Recipients: []int64{f.mia}})
	if len(f.out.msgs) != 2 || f.queued(t, f.mia) != 0 {
		t.Fatal("with bundling off, mails must go out at once")
	}
}

func TestDigestDropsDeletedIssues(t *testing.T) {
	f := newFixture(t)
	f.site.digest = time.Minute
	f.send(t, Notification{Kind: "comment", IssueID: f.issue, ActorID: f.actor, Recipients: []int64{f.mia}})
	if _, err := f.db.Exec(`DELETE FROM issues WHERE id = ?`, f.issue); err != nil {
		t.Fatal(err)
	}
	f.clk.Advance(time.Minute)
	f.flush(t)
	if len(f.out.msgs) != 0 || f.queued(t, f.mia) != 0 {
		t.Fatalf("mail for a deleted issue: %+v", f.out.msgs)
	}
}
