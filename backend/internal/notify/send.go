// Package notify fans issue events out to the involved users: an in-app notification
// (bell, live via the per-user stream) for everyone, plus an e-mail for users who enabled it.
// It also serves the notification inbox API and the admin SMTP status / test e-mail endpoints.
package notify

import (
	"fmt"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/mail"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"log"
	"net/http"
	"slices"
	"strings"
)

// Notification is one event to fan out to the involved users (in-app + e-mail).
type Notification struct {
	Kind       string // assigned | status | comment | mention
	IssueID    int64
	ActorID    int64
	ActorName  string  // display name when the actor is not a user (e.g. "GitLab")
	Recipients []int64 // explicit; empty → all watchers
	Exclude    []int64
	Detail     string
}

// Site is the runtime configuration notify needs (public URL for links, SMTP status).
type Site interface {
	AppName() string
	AppURL() string
	SMTP() mail.Settings
}

// Mailer sends the admin test e-mail synchronously.
type Mailer interface {
	Configured() bool
	Deliver(msg mail.Message) error
}

// Service creates notifications and serves the inbox.
type Service struct {
	DB     *store.DB
	Auth   access.Authorizer
	Site   Site
	Outbox mail.Outbox // notification e-mails (queued)
	Mailer Mailer      // test e-mail (synchronous)
	Events realtime.Publisher
	Clock  clock.Clock
}

// issueRef is the part of an issue a notification needs.
type issueRef struct {
	ID, ProjectID int64
	Key, Title    string
}

func (svc *Service) issueInfo(q store.Querier, id int64) (*issueRef, error) {
	var r issueRef
	err := q.QueryRow(`SELECT i.id, i.project_id, p.key || '-' || i.number, i.title FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, id).
		Scan(&r.ID, &r.ProjectID, &r.Key, &r.Title)
	if err != nil {
		return nil, fmt.Errorf("notification issue %d: %w", id, err)
	}
	return &r, nil
}

// Notify sends n in the background; failures are logged, never returned, so a notification
// problem can't break the action that triggered it.
func (svc *Service) Notify(n Notification) {
	go func() {
		if err := svc.Send(n); err != nil {
			log.Printf("notify: %v", err)
		}
	}()
}

// Send fans n out synchronously (Notify runs it in the background).
func (svc *Service) Send(n Notification) error {
	issue, err := svc.issueInfo(svc.DB, n.IssueID)
	if err != nil {
		return err
	}
	actor := access.UserName(svc.DB, &n.ActorID)
	if n.ActorName != "" {
		actor = n.ActorName
	}
	recipients := n.Recipients
	if len(recipients) == 0 {
		rows, err := svc.DB.Query(`SELECT user_id FROM watchers WHERE issue_id = ?`, n.IssueID)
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
	link := svc.Site.AppURL() + "/i/" + issue.Key
	for _, rid := range recipients {
		if rid == n.ActorID || slices.Contains(n.Exclude, rid) {
			continue
		}
		u, err := access.UserByID(svc.DB, rid)
		if err != nil || !u.IsActive {
			continue
		}
		if role, _ := svc.Auth.Role(u, issue.ProjectID); role == "" {
			continue
		}
		// In-app notification: always on, independent of the e-mail preference.
		svc.add(u.ID, issue.ID, n.ActorID, actor, n.Kind, n.Detail)
		if !u.NotifyEmail {
			continue
		}
		t := mailTemplates(u.Lang)
		var line string
		switch {
		case n.Kind == "status":
			line = fmt.Sprintf(t["status"], actor, issue.Key, n.Detail)
		case t[n.Kind] != "":
			line = fmt.Sprintf(t[n.Kind], actor, issue.Key)
		default:
			line = actor + " – " + issue.Key
			if n.Detail != "" {
				line += ": " + textx.Truncate(n.Detail, 120)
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
		svc.Outbox.Enqueue(mail.Message{
			To:      u.Email,
			Subject: fmt.Sprintf("[%s] %s – %s", issue.Key, line, issue.Title),
			Body:    body.String(),
		})
	}
	return nil
}

// ---------- admin endpoints ----------

// SMTPStatus reports the effective SMTP configuration (no secrets).
func (svc *Service) SMTPStatus(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s := svc.Site.SMTP()
	httpx.WriteJSON(w, 200, map[string]any{
		"configured": s.Configured(),
		"host":       s.Host,
		"port":       s.Port,
		"from":       s.From,
		"security":   s.Security,
		"user":       s.User,
		"app_url":    svc.Site.AppURL(),
	})
	return nil
}

// TestEmail sends a test e-mail to the given (or the admin's own) address.
func (svc *Service) TestEmail(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		To string `json:"to"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.To == "" {
		in.To = u.Email
	}
	if !svc.Mailer.Configured() {
		return httpx.NewError(400, "smtp_not_configured", "SMTP is not configured (Administration → E-Mail)")
	}
	t := mailTemplates(u.Lang)
	err := svc.Mailer.Deliver(mail.Message{To: in.To, Subject: svc.Site.AppName() + ": " + t["test"], Body: t["testbody"] + "\n\n" + svc.Site.AppURL() + "\n"})
	if err != nil {
		return httpx.NewError(502, "smtp_failed", err.Error())
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}
