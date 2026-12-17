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
	"time"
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

// Site is the runtime configuration notify needs (public addresses for links, SMTP status,
// bundling window for notification e-mails, accent color for their HTML version).
type Site interface {
	AppName() string
	AppURL() string
	ProjectURL(stored string) string // address of a project's links (its base_url, else AppURL)
	SMTP() mail.Settings
	MailDigest() time.Duration // 0: send every e-mail at once
	Accent() string            // theme accent ("#rrggbb"), "" = built-in default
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
	ID, ProjectID                int64
	Key, Title, Project, BaseURL string
}

func (svc *Service) issueInfo(q store.Querier, id int64) (*issueRef, error) {
	var r issueRef
	err := q.QueryRow(`SELECT i.id, i.project_id, p.key || '-' || i.number, i.title, p.name, p.base_url FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, id).
		Scan(&r.ID, &r.ProjectID, &r.Key, &r.Title, &r.Project, &r.BaseURL)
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
		it := mailItem{IssueKey: issue.Key, IssueTitle: issue.Title, Project: issue.Project, BaseURL: issue.BaseURL, Actor: actor, Kind: n.Kind, Detail: n.Detail}
		if svc.Site.MailDigest() > 0 {
			if _, err := svc.DB.Exec(`INSERT INTO mail_queue (user_id, issue_id, actor_name, kind, detail, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				u.ID, issue.ID, textx.Truncate(actor, 120), textx.Truncate(n.Kind, 40), textx.Truncate(n.Detail, textx.MaxComment), clock.Stamp(svc.Clock)); err != nil {
				log.Printf("queue notification mail for user %d: %v", u.ID, err)
			}
			continue
		}
		svc.Outbox.Enqueue(svc.buildMail(u, []mailItem{it}))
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
	v := svc.baseView(u.Lang)
	v.Subject = v.AppName + ": " + t["test"]
	v.Preheader = t["testbody"]
	v.Footer = fmt.Sprintf(accountText(u, "footer"), v.AppName)
	v.Action = &actionView{Title: t["test"], Lead: []string{t["testbody"]}, Button: fmt.Sprintf(t["openIn"], v.AppName), URL: svc.Site.AppURL()}
	err := svc.Mailer.Deliver(v.message(in.To, ""))
	if err != nil {
		return httpx.NewError(502, "smtp_failed", err.Error())
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}
