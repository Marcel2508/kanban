package app

import (
	"bufio"
	"kanban/internal/mail"
	"kanban/internal/notify"
	"kanban/internal/settings"
	"net"
	"sort"

	"strings"
	"sync"
	"testing"
	"time"
)

// recordingOutbox captures notification e-mails instead of sending them.
type recordingOutbox struct {
	mu   sync.Mutex
	msgs []mail.Message
}

func (o *recordingOutbox) Enqueue(m mail.Message) {
	o.mu.Lock()
	o.msgs = append(o.msgs, m)
	o.mu.Unlock()
}

// recordMail routes the app's notification mail into a recorder and turns bundling off,
// so every notification is mailed at once (digests: TestMailDigestEndToEnd).
func recordMail(f *fixture) *recordingOutbox {
	o := &recordingOutbox{}
	f.app.notify.Outbox = o
	if err := settings.Set(f.app.db, "email.digest_minutes", "0"); err != nil {
		f.t.Fatal(err)
	}
	return o
}

// drain returns and clears the recorded messages.
func drain(o *recordingOutbox) []mail.Message {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.msgs
	o.msgs = nil
	return out
}

func recipients(msgs []mail.Message) []string {
	var out []string
	for _, m := range msgs {
		out = append(out, strings.TrimSuffix(m.To, "@example.com"))
	}
	sort.Strings(out)
	return out
}

func TestNotificationRecipients(t *testing.T) {
	f := newFixture(t, func(c *settings.Config) {
		c.SMTPHost = "smtp.invalid"
		c.SMTPFrom = "Kanban <kanban@example.com>"
	})
	// Nothing in this setup triggers notifications (no assignee, no comments).
	is := f.createIssue(f.member, map[string]any{"title": "Watched"}) // mia watches
	f.owner.must("POST", "/api/issues/"+is.Key+"/watch", map[string]any{}, 200, nil)
	f.viewer.must("POST", "/api/issues/"+is.Key+"/watch", map[string]any{}, 200, nil)
	f.admin.must("POST", "/api/issues/"+is.Key+"/watch", map[string]any{}, 200, nil)
	f.viewer.must("PATCH", "/api/me", map[string]any{"notify_email": false}, 200, nil)
	f.owner.must("PATCH", "/api/me", map[string]any{"lang": "de"}, 200, nil)
	time.Sleep(50 * time.Millisecond)
	out := recordMail(f)

	send := func(n notify.Notification) []mail.Message {
		t.Helper()
		n.IssueID = is.ID
		if err := f.app.notify.Send(n); err != nil {
			t.Fatal(err)
		}
		return drain(out)
	}
	join := func(s []string) string { return strings.Join(s, ",") }

	// Comment: actor, opted-out and excluded (mentioned) users get nothing.
	msgs := send(notify.Notification{Kind: "comment", ActorID: f.uid["mia"], Detail: "hello\nworld", Exclude: []int64{f.uid["admin"]}})
	if got := join(recipients(msgs)); got != "ollie" {
		t.Fatalf("comment recipients = %s", got)
	}
	if !strings.Contains(msgs[0].Subject, "[WEB-1] Watched – Mia hat kommentiert") || !strings.Contains(msgs[0].Body, "> hello\n> world") ||
		!strings.Contains(msgs[0].Body, "http://kanban.test/i/WEB-1") {
		t.Fatalf("german comment mail = %+v", msgs[0])
	}

	// Mention: explicit recipients only, still respecting opt-out.
	msgs = send(notify.Notification{Kind: "mention", ActorID: f.uid["mia"], Recipients: []int64{f.uid["vic"], f.uid["admin"]}, Detail: "@admin"})
	if got := join(recipients(msgs)); got != "admin" || !strings.Contains(msgs[0].Subject, "Mia mentioned you") {
		t.Fatalf("mention = %s %+v", got, msgs)
	}

	// Status change by ollie → all other opted-in watchers.
	msgs = send(notify.Notification{Kind: "status", ActorID: f.uid["ollie"], Detail: "To Do → Done"})
	if got := join(recipients(msgs)); got != "admin,mia" || !strings.Contains(msgs[0].Subject, "To Do → Done") {
		t.Fatalf("status = %s %+v", got, msgs)
	}

	// Watchers who lost project access are skipped.
	f.admin.must("DELETE", "/api/projects/WEB/members/"+itoa(f.uid["ollie"]), nil, 200, nil)
	msgs = send(notify.Notification{Kind: "comment", ActorID: f.uid["mia"], Detail: "x"})
	if got := join(recipients(msgs)); got != "admin" {
		t.Fatalf("after removal = %s", got)
	}

	// Deactivated users are skipped.
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["mia"]), map[string]any{"is_active": false}, 200, nil)
	msgs = send(notify.Notification{Kind: "assigned", ActorID: f.uid["admin"], Recipients: []int64{f.uid["mia"]}})
	if len(msgs) != 0 {
		t.Fatalf("deactivated user mailed: %+v", msgs)
	}
}

// End-to-end through the HTTP API: a comment with a mention produces exactly one mail per person.
func TestCommentMentionMailsOnce(t *testing.T) {
	f := newFixture(t, func(c *settings.Config) {
		c.SMTPHost = "smtp.invalid"
		c.SMTPFrom = "kanban@example.com"
	})
	out := recordMail(f)
	is := f.createIssue(f.member, map[string]any{"title": "x"})
	f.owner.must("POST", "/api/issues/"+is.Key+"/watch", map[string]any{}, 200, nil)
	f.member.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "@ollie and @vic look"}, 201, nil)

	var msgs []mail.Message
	deadline := time.Now().Add(2 * time.Second)
	for len(msgs) < 2 && time.Now().Before(deadline) {
		msgs = append(msgs, drain(out)...)
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	msgs = append(msgs, drain(out)...)
	if got := strings.Join(recipients(msgs), ","); got != "ollie,vic" {
		t.Fatalf("recipients = %s", got)
	}
	for _, m := range msgs {
		if !strings.Contains(m.Subject, "mentioned you") {
			t.Errorf("%s got %q, want mention mail", m.To, m.Subject)
		}
	}
}

// fakeSMTP is a minimal SMTP server capturing one message per connection.
type fakeSMTP struct {
	ln   net.Listener
	mu   sync.Mutex
	rcpt []string
	data []string
}

func startFakeSMTP(t *testing.T) *fakeSMTP {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTP{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

func (s *fakeSMTP) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *fakeSMTP) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	w := func(l string) { conn.Write([]byte(l + "\r\n")) }
	w("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			w("250-fake")
			w("250 8BITMIME")
		case strings.HasPrefix(cmd, "MAIL FROM"):
			w("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO"):
			s.mu.Lock()
			s.rcpt = append(s.rcpt, strings.Trim(strings.TrimSpace(line[8:]), "<>"))
			s.mu.Unlock()
			w("250 ok")
		case cmd == "DATA":
			w("354 go ahead")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data = append(s.data, b.String())
			s.mu.Unlock()
			w("250 queued")
		case cmd == "QUIT":
			w("221 bye")
			return
		default:
			w("250 ok")
		}
	}
}

func TestDeliverAndTestEmail(t *testing.T) {
	// Not configured → endpoint refuses.
	f0 := newFixture(t)
	code, data := f0.admin.do("POST", "/api/admin/test-email", map[string]any{})
	if code != 400 || errCode(data) != "smtp_not_configured" {
		t.Fatalf("unconfigured test mail: %d %s", code, data)
	}

	srv := startFakeSMTP(t)
	f := newFixture(t, func(c *settings.Config) {
		c.SMTPHost = "127.0.0.1"
		c.SMTPPort = srv.port()
		c.SMTPSecurity = "none"
		c.SMTPFrom = "Kanban <kanban@example.com>"
	})

	if err := f.app.mailer.Deliver(mail.Message{To: "x@example.com", Subject: "Hi ✓", Body: "body"}); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	f.admin.must("POST", "/api/admin/test-email", map[string]any{"to": "ops@example.com"}, 200, nil)
	// Default recipient is the admin themselves.
	f.admin.must("POST", "/api/admin/test-email", map[string]any{}, 200, nil)

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if got := strings.Join(srv.rcpt, ","); got != "x@example.com,ops@example.com,admin@example.com" {
		t.Fatalf("rcpts = %s", got)
	}
	if !strings.Contains(srv.data[0], "Subject: =?utf-8?q?Hi_=E2=9C=93?=") {
		t.Fatalf("data = %q", srv.data[0])
	}
	// the test e-mail comes with its HTML version, so admins see how e-mails look in their client
	if !strings.Contains(srv.data[1], "multipart/alternative") || !strings.Contains(srv.data[1], "Content-Type: text/html") {
		t.Fatalf("test e-mail without HTML: %q", srv.data[1])
	}

	// Broken From address fails cleanly.
	bad := mail.New(func() mail.Settings {
		return mail.Settings{Host: "127.0.0.1", Port: srv.port(), From: "not an address", Security: "none"}
	})
	if err := bad.Deliver(mail.Message{To: "x@example.com"}); err == nil {
		t.Fatal("invalid From accepted")
	}
	// Unreachable server → 502 from the endpoint.
	f2 := newFixture(t, func(c *settings.Config) {
		c.SMTPHost = "127.0.0.1"
		c.SMTPPort = closedPort(t)
		c.SMTPFrom = "kanban@example.com"
	})
	code, data = f2.admin.do("POST", "/api/admin/test-email", map[string]any{})
	if code != 502 || errCode(data) != "smtp_failed" {
		t.Fatalf("unreachable smtp: %d %s", code, data)
	}
}

func closedPort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

// With the default bundling window, notifications are queued and sent as one digest
// once the window has passed; the window is an admin setting on the Email tab.
func TestMailDigestEndToEnd(t *testing.T) {
	f := newFixture(t, func(c *settings.Config) {
		c.SMTPHost = "smtp.invalid"
		c.SMTPFrom = "kanban@example.com"
	})
	var cfg struct {
		DigestMinutes int `json:"digest_minutes"`
	}
	f.admin.must("GET", "/api/admin/settings/email", nil, 200, &cfg)
	if cfg.DigestMinutes != settings.DefaultMailDigestMinutes {
		t.Fatalf("default digest = %d", cfg.DigestMinutes)
	}
	out := &recordingOutbox{}
	f.app.notify.Outbox = out
	is := f.createIssue(f.member, map[string]any{"title": "x"})
	f.owner.must("POST", "/api/issues/"+is.Key+"/watch", map[string]any{}, 200, nil)
	f.member.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "one"}, 201, nil)
	f.member.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "two"}, 201, nil)
	waitQueued := func(n int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		var got int
		for time.Now().Before(deadline) {
			f.app.db.QueryRow(`SELECT COUNT(*) FROM mail_queue`).Scan(&got)
			if got == n {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("queued %d, want %d", got, n)
	}
	waitQueued(2)
	if err := f.app.notify.FlushDigests(); err != nil {
		t.Fatal(err)
	}
	if msgs := drain(out); len(msgs) != 0 {
		t.Fatalf("sent inside the window: %+v", msgs)
	}
	// an admin turns bundling off: what is queued goes out with the next flush
	f.admin.must("PUT", "/api/admin/settings/email", map[string]any{"host": "smtp.invalid", "from": "kanban@example.com", "digest_minutes": 0}, 200, &cfg)
	if cfg.DigestMinutes != 0 {
		t.Fatalf("digest after save = %d", cfg.DigestMinutes)
	}
	if err := f.app.notify.FlushDigests(); err != nil {
		t.Fatal(err)
	}
	msgs := drain(out)
	if len(msgs) != 1 || msgs[0].To != "ollie@example.com" || !strings.Contains(msgs[0].Subject, "2 updates") ||
		!strings.Contains(msgs[0].Body, "> one") || !strings.Contains(msgs[0].Body, "> two") {
		t.Fatalf("digest = %+v", msgs)
	}
	f.admin.must("PUT", "/api/admin/settings/email", map[string]any{"host": "smtp.invalid", "from": "kanban@example.com", "digest_minutes": -1}, 400, nil)
}
