package mail

import (
	"errors"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTransport records sends and fails the first `failures` attempts.
type fakeTransport struct {
	mu       sync.Mutex
	failures int
	calls    int
	sent     []string // recipients of successful sends
	raw      [][]byte
}

func (f *fakeTransport) Send(_ Settings, _, to string, msg []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failures > 0 {
		f.failures--
		return errors.New("temporary failure")
	}
	f.sent = append(f.sent, to)
	f.raw = append(f.raw, msg)
	return nil
}

func (f *fakeTransport) snapshot() (calls int, sent []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, append([]string(nil), f.sent...)
}

var okSettings = Settings{Host: "smtp.example.com", Port: 587, From: "Kanban <k@example.com>", AppName: "Kanban"}

func testMailer(t *testing.T, ft *fakeTransport, queue int) *Mailer {
	t.Helper()
	m := newMailer(func() Settings { return okSettings }, ft, queue)
	m.retryDelay = func(int) time.Duration { return time.Millisecond }
	return m
}

func TestQueueRetriesAndStopDrains(t *testing.T) {
	ft := &fakeTransport{failures: 2} // first message needs 3 attempts
	m := testMailer(t, ft, 10)
	m.Start()
	m.Enqueue(Message{To: "a@example.com", Subject: "1"})
	m.Enqueue(Message{To: "b@example.com", Subject: "2"})
	m.Stop() // waits until the queue is drained
	calls, sent := ft.snapshot()
	if calls != 4 || strings.Join(sent, ",") != "a@example.com,b@example.com" {
		t.Fatalf("calls %d, sent %v", calls, sent)
	}
	// After Stop, Enqueue drops silently (no panic on the closed queue); Stop is idempotent.
	m.Enqueue(Message{To: "c@example.com"})
	m.Stop()
	if _, sent := ft.snapshot(); len(sent) != 2 {
		t.Fatalf("message accepted after Stop: %v", sent)
	}
}

func TestQueueGivesUpAfterAttempts(t *testing.T) {
	ft := &fakeTransport{failures: 100}
	m := testMailer(t, ft, 10)
	m.Start()
	m.Enqueue(Message{To: "a@example.com"})
	m.Stop()
	if calls, sent := ft.snapshot(); calls != 3 || len(sent) != 0 {
		t.Fatalf("calls %d sent %v, want 3 attempts and no delivery", calls, sent)
	}
}

func TestEnqueueDropsWithoutBlocking(t *testing.T) {
	ft := &fakeTransport{}
	m := testMailer(t, ft, 1) // Run not started: the queue holds one message
	done := make(chan struct{})
	go func() {
		m.Enqueue(Message{To: "a@example.com"})
		m.Enqueue(Message{To: "b@example.com"}) // queue full → dropped, must not block
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Enqueue blocked on a full queue")
	}
	if len(m.queue) != 1 {
		t.Fatalf("queue length %d", len(m.queue))
	}

	unconfigured := newMailer(func() Settings { return Settings{} }, ft, 10)
	unconfigured.Enqueue(Message{To: "x@example.com"})
	if len(unconfigured.queue) != 0 || unconfigured.Configured() {
		t.Fatal("unconfigured mailer accepted a message")
	}
}

func TestDeliverValidation(t *testing.T) {
	ft := &fakeTransport{}
	m := testMailer(t, ft, 1)
	cases := []struct {
		name string
		s    Settings
		to   string
		want string
	}{
		{"not configured", Settings{}, "a@example.com", "not configured"},
		{"bad sender", Settings{Host: "h", From: "not an address"}, "a@example.com", "invalid sender"},
		{"header injection in recipient", okSettings, "a@example.com\r\nBcc: evil@example.com", "invalid recipient"},
		{"empty recipient", okSettings, "", "invalid recipient"},
	}
	for _, c := range cases {
		if err := m.DeliverWith(c.s, Message{To: c.to}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	if calls, _ := ft.snapshot(); calls != 0 {
		t.Fatalf("transport called %d times for invalid input", calls)
	}
	if err := m.Deliver(Message{To: "Anna <anna@example.com>", Subject: "hi", Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, sent := ft.snapshot(); len(sent) != 1 || sent[0] != "anna@example.com" {
		t.Fatalf("recipient not normalised: %v", sent)
	}
}

func TestRenderHeaderInjection(t *testing.T) {
	from, _ := mail.ParseAddress("k@example.com")
	raw := string(render("Kanban\r\nX-Evil: 1", from, Message{
		To:      "a@example.com\r\nBcc: evil@example.com",
		Subject: "Hello\r\nBcc: evil@example.com",
		Body:    "line\r\nBcc: not a header",
	}, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
	head := raw[:strings.Index(raw, "\r\n\r\n")]
	for _, line := range strings.Split(head, "\r\n") {
		name := line[:strings.Index(line, ":")]
		switch name {
		case "From", "To", "Subject", "Date", "Message-ID", "MIME-Version", "Content-Type", "Content-Transfer-Encoding", "Auto-Submitted":
		default:
			t.Errorf("unexpected header line %q", line)
		}
	}
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" || msg.Header.Get("X-Evil") != "" {
		t.Fatal("header injected")
	}
	if got := msg.Header.Get("Date"); got != "Fri, 02 Jan 2026 03:04:05 +0000" {
		t.Errorf("Date = %q", got)
	}
	if strings.Contains(raw, "\r\r\n") {
		t.Error("CRLF in body was doubled")
	}
}
