// Package mail is the SMTP transport: settings, message rendering and a background queue.
// What to send and to whom is decided by the notification code in the app package.
package mail

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Settings is the SMTP configuration (admin menu → E-Mail).
type Settings struct {
	Host, Security, User, Password, From, AppName string
	Port                                          int
}

// Configured reports whether host and sender are set.
func (s Settings) Configured() bool { return s.Host != "" && s.From != "" }

// Message is a plain-text e-mail.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Mailer delivers messages through SMTP. Enqueued messages are sent by Run in the
// background (3 attempts); Deliver sends synchronously (test e-mails).
type Mailer struct {
	conf   func() Settings // runtime settings, read on every delivery
	queue  chan Message
	wg     sync.WaitGroup
	mu     sync.RWMutex // guards closed; enqueue must never send on a closed queue
	closed bool
}

// New returns a mailer that reads its SMTP settings from conf on every delivery.
func New(conf func() Settings) *Mailer {
	return &Mailer{conf: conf, queue: make(chan Message, 500)}
}

// settings returns the SMTP configuration in effect right now.
func (m *Mailer) settings() Settings { return m.conf() }

// Configured reports whether SMTP host and sender are set.
func (m *Mailer) Configured() bool { return m.settings().Configured() }

// Run delivers queued messages until Stop is called.
func (m *Mailer) Run() {
	m.wg.Add(1)
	defer m.wg.Done()
	for msg := range m.queue {
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			if err = m.Deliver(msg); err == nil {
				break
			}
			if attempt < 2 {
				time.Sleep(time.Duration(attempt+1) * 5 * time.Second)
			}
		}
		if err != nil {
			log.Printf("mail to %s failed: %v", msg.To, err)
		}
	}
}

// Stop closes the queue and waits (max. 10 s) for queued messages.
func (m *Mailer) Stop() {
	m.mu.Lock()
	if !m.closed {
		m.closed = true
		close(m.queue)
	}
	m.mu.Unlock()
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}

// Enqueue queues a message for background delivery; it is dropped (and logged) when SMTP
// is not configured, the mailer is stopped or the queue is full.
func (m *Mailer) Enqueue(msg Message) {
	if !m.Configured() {
		log.Printf("smtp not configured, skipping mail to %s: %s", msg.To, msg.Subject)
		return
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		log.Printf("mailer stopped, dropping mail to %s", msg.To)
		return
	}
	select {
	case m.queue <- msg:
	default:
		log.Printf("mail queue full, dropping mail to %s", msg.To)
	}
}

// Deliver sends a message synchronously with the current settings.
func (m *Mailer) Deliver(msg Message) error {
	return m.DeliverWith(m.settings(), msg)
}

// DeliverWith sends a message synchronously with explicit settings.
func (m *Mailer) DeliverWith(s Settings, msg Message) error {
	if !s.Configured() {
		return errors.New("SMTP is not configured")
	}
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return fmt.Errorf("invalid sender address: %w", err)
	}
	host := s.Host
	addr := net.JoinHostPort(host, strconv.Itoa(s.Port))
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	if s.Security == "tls" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if s.Security == "starttls" {
		if err := c.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if s.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.User, s.Password, host)); err != nil {
			return fmt.Errorf("auth: %w", err)
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(msg.To); err != nil {
		return err
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(m.BuildWith(s.AppName, from, msg)); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// Build renders the RFC 5322 message (quoted-printable body, encoded subject).
func (m *Mailer) Build(from *mail.Address, msg Message) []byte {
	return m.BuildWith(m.settings().AppName, from, msg)
}

// BuildWith renders a message; appName is used as From display name when the address has none.
func (m *Mailer) BuildWith(appName string, from *mail.Address, msg Message) []byte {
	if from.Name == "" {
		from = &mail.Address{Name: appName, Address: from.Address}
	}
	domain := "localhost"
	if i := strings.LastIndex(from.Address, "@"); i >= 0 {
		domain = from.Address[i+1:]
	}
	var b bytes.Buffer
	h := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	h("From", from.String())
	h("To", msg.To)
	h("Subject", mime.QEncoding.Encode("utf-8", msg.Subject))
	h("Date", time.Now().Format(time.RFC1123Z))
	h("Message-ID", fmt.Sprintf("<%s@%s>", randomHex(12), domain))
	h("MIME-Version", "1.0")
	h("Content-Type", "text/plain; charset=utf-8")
	h("Content-Transfer-Encoding", "quoted-printable")
	h("Auto-Submitted", "auto-generated")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	qp.Write([]byte(strings.ReplaceAll(msg.Body, "\n", "\r\n")))
	qp.Close()
	return b.Bytes()
}

// Outbox accepts messages for background delivery. *Mailer implements it; tests can record.
type Outbox interface {
	Enqueue(Message)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
