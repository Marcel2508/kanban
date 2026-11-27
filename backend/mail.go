package main

import (
	"bytes"
	"crypto/tls"
	"errors"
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
	conf   func() smtpConf // runtime settings (admin menu); nil = use cfg
	queue  chan mailMsg
	wg     sync.WaitGroup
	mu     sync.RWMutex // guards closed; enqueue must never send on a closed queue
	closed bool
}

func newMailer(cfg Config) *Mailer {
	return &Mailer{cfg: cfg, queue: make(chan mailMsg, 500)}
}

// settings returns the SMTP configuration in effect right now.
func (m *Mailer) settings() smtpConf {
	if m.conf != nil {
		return m.conf()
	}
	s := smtpConf{Host: m.cfg.SMTPHost, Port: m.cfg.SMTPPort, Security: m.cfg.SMTPSecurity, User: m.cfg.SMTPUser,
		Password: m.cfg.SMTPPassword, From: m.cfg.SMTPFrom, AppName: m.cfg.AppName}
	if s.From == "" {
		s.From = s.User
	}
	return s
}

func (m *Mailer) configured() bool { return m.settings().configured() }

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
	return m.deliverWith(m.settings(), msg)
}

func (m *Mailer) deliverWith(s smtpConf, msg mailMsg) error {
	if !s.configured() {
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
	if _, err := wc.Write(m.buildWith(s.AppName, from, msg)); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func (m *Mailer) build(from *mail.Address, msg mailMsg) []byte {
	return m.buildWith(m.settings().AppName, from, msg)
}

func (m *Mailer) buildWith(appName string, from *mail.Address, msg mailMsg) []byte {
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

// ---------- notifications ----------

type notification struct {
	Kind       string // assigned | status | comment | mention
	IssueID    int64
	ActorID    int64
	ActorName  string  // display name when the actor is not a user (e.g. "GitLab")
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
	if n.ActorName != "" {
		actor = n.ActorName
	}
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
	link := a.appURL() + "/i/" + issue.Key
	for _, rid := range recipients {
		if rid == n.ActorID || slices.Contains(n.Exclude, rid) {
			continue
		}
		u, err := a.userByID(a.db, rid)
		if err != nil || !u.IsActive {
			continue
		}
		if role, _ := a.roleForProjectID(u, issue.ProjectID); role == "" {
			continue
		}
		// In-app notification: always on, independent of the e-mail preference.
		a.addNotification(u.ID, issue.ID, n.ActorID, actor, n.Kind, n.Detail)
		if !u.NotifyEmail {
			continue
		}
		t := mailTexts[u.Lang]
		if t == nil {
			t = mailTexts["de"]
		}
		var line string
		switch {
		case n.Kind == "status":
			line = fmt.Sprintf(t["status"], actor, issue.Key, n.Detail)
		case t[n.Kind] != "":
			line = fmt.Sprintf(t[n.Kind], actor, issue.Key)
		default:
			line = actor + " – " + issue.Key
			if n.Detail != "" {
				line += ": " + truncateRunes(n.Detail, 120)
			}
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
	s := a.smtpSettings()
	writeJSON(w, 200, map[string]any{
		"configured": s.configured(),
		"host":       s.Host,
		"port":       s.Port,
		"from":       s.From,
		"security":   s.Security,
		"user":       s.User,
		"app_url":    a.appURL(),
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
		return errStatus(400, "smtp_not_configured", "SMTP is not configured (Administration → E-Mail)")
	}
	t := mailTexts[u.Lang]
	if t == nil {
		t = mailTexts["de"]
	}
	err := a.mailer.deliver(mailMsg{To: in.To, Subject: a.appName() + ": " + t["test"], Body: t["testbody"] + "\n\n" + a.appURL() + "\n"})
	if err != nil {
		return errStatus(502, "smtp_failed", err.Error())
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}
