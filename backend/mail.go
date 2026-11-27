package main

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"log"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type mailMsg struct {
	To      string
	Subject string
	Body    string
}

type Mailer struct {
	cfg    Config
	queue  chan mailMsg
	wg     sync.WaitGroup
	mu     sync.RWMutex // guards closed; enqueue must never send on a closed queue
	closed bool
}

func newMailer(cfg Config) *Mailer {
	return &Mailer{cfg: cfg, queue: make(chan mailMsg, 500)}
}

func (m *Mailer) configured() bool { return m.cfg.SMTPHost != "" && m.cfg.SMTPFrom != "" }

func (m *Mailer) run() {
	m.wg.Add(1)
	defer m.wg.Done()
	for msg := range m.queue {
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			if err = m.deliver(msg); err == nil {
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

func (m *Mailer) stop() {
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

func (m *Mailer) enqueue(msg mailMsg) {
	if !m.configured() {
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

func (m *Mailer) deliver(msg mailMsg) error {
	from, err := mail.ParseAddress(m.cfg.SMTPFrom)
	if err != nil {
		return fmt.Errorf("invalid SMTP_FROM: %w", err)
	}
	host := m.cfg.SMTPHost
	addr := net.JoinHostPort(host, strconv.Itoa(m.cfg.SMTPPort))
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	if m.cfg.SMTPSecurity == "tls" {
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
	if m.cfg.SMTPSecurity == "starttls" {
		if err := c.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if m.cfg.SMTPUser != "" {
		if err := c.Auth(smtp.PlainAuth("", m.cfg.SMTPUser, m.cfg.SMTPPassword, host)); err != nil {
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
	if _, err := wc.Write(m.build(from, msg)); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func (m *Mailer) build(from *mail.Address, msg mailMsg) []byte {
	if from.Name == "" {
		from = &mail.Address{Name: m.cfg.AppName, Address: from.Address}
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

// ---------- notifications ----------

type notification struct {
	Kind       string // assigned | status | comment | mention
	IssueID    int64
	ActorID    int64
	Recipients []int64 // explicit; empty → all watchers
	Exclude    []int64
	Detail     string
}

var mailTexts = map[string]map[string]string{
	"de": {
		"assigned": "%s hat dir %s zugewiesen",
		"status":   "%s hat den Status von %s geändert: %s",
		"comment":  "%s hat %s kommentiert",
		"mention":  "%s hat dich in %s erwähnt",
		"open":     "Ticket öffnen",
		"footer":   "Du erhältst diese E-Mail, weil du an diesem Ticket beteiligt bist. Benachrichtigungen kannst du in deinem Profil abschalten.",
		"test":     "Test-E-Mail",
		"testbody": "Wenn du diese E-Mail liest, funktioniert der SMTP-Versand.",
	},
	"en": {
		"assigned": "%s assigned %s to you",
		"status":   "%s changed the status of %s: %s",
		"comment":  "%s commented on %s",
		"mention":  "%s mentioned you in %s",
		"open":     "Open issue",
		"footer":   "You receive this email because you are involved in this issue. You can turn off notifications in your profile.",
		"test":     "Test email",
		"testbody": "If you can read this, SMTP delivery works.",
	},
}

func (a *App) notify(n notification) {
	go func() {
		if err := a.sendNotification(n); err != nil {
			log.Printf("notify: %v", err)
		}
	}()
}

func (a *App) sendNotification(n notification) error {
	issue, err := a.issueByID(a.db, n.IssueID)
	if err != nil {
		return err
	}
	actor := userName(a.db, &n.ActorID)
	recipients := n.Recipients
	if len(recipients) == 0 {
		rows, err := a.db.Query(`SELECT user_id FROM watchers WHERE issue_id = ?`, n.IssueID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				recipients = append(recipients, id)
			}
		}
		rows.Close()
	}
	link := a.cfg.AppURL + "/i/" + issue.Key
	for _, rid := range recipients {
		if rid == n.ActorID || slices.Contains(n.Exclude, rid) {
			continue
		}
		u, err := a.userByID(a.db, rid)
		if err != nil || !u.IsActive || !u.NotifyEmail {
			continue
		}
		if role, _ := a.roleForProjectID(u, issue.ProjectID); role == "" {
			continue
		}
		t := mailTexts[u.Lang]
		if t == nil {
			t = mailTexts["de"]
		}
		var line string
		if n.Kind == "status" {
			line = fmt.Sprintf(t["status"], actor, issue.Key, n.Detail)
		} else {
			line = fmt.Sprintf(t[n.Kind], actor, issue.Key)
		}
		var body strings.Builder
		body.WriteString(line + "\n\n")
		body.WriteString(issue.Key + ": " + issue.Title + "\n")
		if (n.Kind == "comment" || n.Kind == "mention") && n.Detail != "" {
			body.WriteString("\n")
			for _, l := range strings.Split(n.Detail, "\n") {
				body.WriteString("> " + l + "\n")
			}
		}
		body.WriteString("\n" + t["open"] + ": " + link + "\n\n-- \n" + t["footer"] + "\n")
		a.mailer.enqueue(mailMsg{
			To:      u.Email,
			Subject: fmt.Sprintf("[%s] %s – %s", issue.Key, line, issue.Title),
			Body:    body.String(),
		})
	}
	return nil
}

// ---------- admin endpoints ----------

func (a *App) smtpStatus(w http.ResponseWriter, r *http.Request, u *User) error {
	writeJSON(w, 200, map[string]any{
		"configured": a.mailer.configured(),
		"host":       a.cfg.SMTPHost,
		"port":       a.cfg.SMTPPort,
		"from":       a.cfg.SMTPFrom,
		"security":   a.cfg.SMTPSecurity,
		"user":       a.cfg.SMTPUser,
		"app_url":    a.cfg.AppURL,
	})
	return nil
}

func (a *App) testEmail(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		To string `json:"to"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.To == "" {
		in.To = u.Email
	}
	if !a.mailer.configured() {
		return errStatus(400, "smtp_not_configured", "SMTP is not configured (set SMTP_HOST and SMTP_FROM)")
	}
	t := mailTexts[u.Lang]
	if t == nil {
		t = mailTexts["de"]
	}
	err := a.mailer.deliver(mailMsg{To: in.To, Subject: a.cfg.AppName + ": " + t["test"], Body: t["testbody"] + "\n\n" + a.cfg.AppURL + "\n"})
	if err != nil {
		return errStatus(502, "smtp_failed", err.Error())
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}
