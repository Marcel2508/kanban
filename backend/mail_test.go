package main

import (
	"bufio"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"sort"

	"strings"
	"sync"
	"testing"
	"time"
)

func TestMailBuild(t *testing.T) {
	m := newMailer(Config{AppName: "Kanban", SMTPFrom: "k@example.com"})
	from, _ := mail.ParseAddress("k@example.com")
	raw := m.build(from, mailMsg{To: "u@example.com", Subject: "[WEB-1] Größe – ✓ done", Body: "Zeile 1 äöü\nZeile 2 " + strings.Repeat("x", 120)})

	if !strings.Contains(string(raw), "\r\n\r\n") {
		t.Fatal("no CRLF header/body separator")
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	subj, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subj != "[WEB-1] Größe – ✓ done" {
		t.Fatalf("subject = %q (%v), raw %q", subj, err, msg.Header.Get("Subject"))
	}
	fromHdr, err := mail.ParseAddress(msg.Header.Get("From"))
	if err != nil || fromHdr.Name != "Kanban" || fromHdr.Address != "k@example.com" {
		t.Fatalf("from = %+v (%v)", fromHdr, err)
	}
	for k, v := range map[string]string{
		"To": "u@example.com", "MIME-Version": "1.0", "Content-Type": "text/plain; charset=utf-8",
		"Content-Transfer-Encoding": "quoted-printable", "Auto-Submitted": "auto-generated",
	} {
		if got := msg.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if id := msg.Header.Get("Message-Id"); !strings.HasSuffix(id, "@example.com>") {
		t.Errorf("Message-ID = %q", id)
	}
	body, _ := io.ReadAll(quotedprintable.NewReader(msg.Body))
	want := "Zeile 1 äöü\r\nZeile 2 " + strings.Repeat("x", 120)
	if string(body) != want {
		t.Fatalf("body = %q", body)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Fatal("line exceeds SMTP limit")
		}
	}
}

// drain empties the mailer queue without delivering.
func drain(m *Mailer) []mailMsg {
	var out []mailMsg
	for {
		select {
		case msg := <-m.queue:
			out = append(out, msg)
		default:
			return out
		}
	}
}

func recipients(msgs []mailMsg) []string {
	var out []string
	for _, m := range msgs {
		out = append(out, strings.TrimSuffix(m.To, "@example.com"))
	}
	sort.Strings(out)
	return out
}

func TestNotificationRecipients(t *testing.T) {
	f := newFixture(t, func(c *Config) {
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
	drain(f.app.mailer)

	send := func(n notification) []mailMsg {
		t.Helper()
		n.IssueID = is.ID
		if err := f.app.sendNotification(n); err != nil {
			t.Fatal(err)
		}
		return drain(f.app.mailer)
	}
	join := func(s []string) string { return strings.Join(s, ",") }

	// Comment: actor, opted-out and excluded (mentioned) users get nothing.
	msgs := send(notification{Kind: "comment", ActorID: f.uid["mia"], Detail: "hello\nworld", Exclude: []int64{f.uid["admin"]}})
	if got := join(recipients(msgs)); got != "ollie" {
		t.Fatalf("comment recipients = %s", got)
	}
	if !strings.Contains(msgs[0].Subject, "hat WEB-1 kommentiert") || !strings.Contains(msgs[0].Body, "> hello\n> world") ||
		!strings.Contains(msgs[0].Body, "http://kanban.test/i/WEB-1") {
		t.Fatalf("german comment mail = %+v", msgs[0])
	}

	// Mention: explicit recipients only, still respecting opt-out.
	msgs = send(notification{Kind: "mention", ActorID: f.uid["mia"], Recipients: []int64{f.uid["vic"], f.uid["admin"]}, Detail: "@admin"})
	if got := join(recipients(msgs)); got != "admin" || !strings.Contains(msgs[0].Subject, "Mia mentioned you in WEB-1") {
		t.Fatalf("mention = %s %+v", got, msgs)
	}

	// Status change by ollie → all other opted-in watchers.
	msgs = send(notification{Kind: "status", ActorID: f.uid["ollie"], Detail: "To Do → Done"})
	if got := join(recipients(msgs)); got != "admin,mia" || !strings.Contains(msgs[0].Subject, "To Do → Done") {
		t.Fatalf("status = %s %+v", got, msgs)
	}

	// Watchers who lost project access are skipped.
	f.admin.must("DELETE", "/api/projects/WEB/members/"+itoa(f.uid["ollie"]), nil, 200, nil)
	msgs = send(notification{Kind: "comment", ActorID: f.uid["mia"], Detail: "x"})
	if got := join(recipients(msgs)); got != "admin" {
		t.Fatalf("after removal = %s", got)
	}

	// Deactivated users are skipped.
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["mia"]), map[string]any{"is_active": false}, 200, nil)
	msgs = send(notification{Kind: "assigned", ActorID: f.uid["admin"], Recipients: []int64{f.uid["mia"]}})
	if len(msgs) != 0 {
		t.Fatalf("deactivated user mailed: %+v", msgs)
	}
}

// End-to-end through the HTTP API: a comment with a mention produces exactly one mail per person.
func TestCommentMentionMailsOnce(t *testing.T) {
	f := newFixture(t, func(c *Config) {
		c.SMTPHost = "smtp.invalid"
		c.SMTPFrom = "kanban@example.com"
	})
	is := f.createIssue(f.member, map[string]any{"title": "x"})
	f.owner.must("POST", "/api/issues/"+is.Key+"/watch", map[string]any{}, 200, nil)
	f.member.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "@ollie and @vic look"}, 201, nil)

	var msgs []mailMsg
	deadline := time.Now().Add(2 * time.Second)
	for len(msgs) < 2 && time.Now().Before(deadline) {
		msgs = append(msgs, drain(f.app.mailer)...)
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	msgs = append(msgs, drain(f.app.mailer)...)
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
	f := newFixture(t, func(c *Config) {
		c.SMTPHost = "127.0.0.1"
		c.SMTPPort = srv.port()
		c.SMTPSecurity = "none"
		c.SMTPFrom = "Kanban <kanban@example.com>"
	})

	if err := f.app.mailer.deliver(mailMsg{To: "x@example.com", Subject: "Hi ✓", Body: "body"}); err != nil {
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

	// Broken From address fails cleanly.
	bad := newMailer(Config{SMTPHost: "127.0.0.1", SMTPPort: srv.port(), SMTPFrom: "not an address", SMTPSecurity: "none"})
	if err := bad.deliver(mailMsg{To: "x@example.com"}); err == nil {
		t.Fatal("invalid From accepted")
	}
	// Unreachable server → 502 from the endpoint.
	f2 := newFixture(t, func(c *Config) {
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
