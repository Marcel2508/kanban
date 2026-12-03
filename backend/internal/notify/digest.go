package notify

// Notification e-mails: built per recipient, either at once or bundled. With a bundling
// window (admin setting, Site.MailDigest) events are queued in mail_queue and FlushDigests
// sends one e-mail per user once their oldest queued event is older than the window. The
// queue lives in the database, so a restart or deploy loses nothing.

import (
	"database/sql"
	"fmt"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/mail"
	"kanban/internal/textx"
	"log"
	"strings"
	"time"
)

// mailItem is one event in a notification e-mail.
type mailItem struct {
	IssueKey, IssueTitle, Project string
	ProjectID                     int64
	BaseURL                       string // the project's stored address (resolved by Site.ProjectURL when rendering)
	Actor, Kind, Detail           string
}

// line is the one-sentence summary of an event ("Anna commented on WEB-7").
func (it mailItem) line(t map[string]string) string {
	switch {
	case it.Kind == "status":
		return fmt.Sprintf(t["status"], it.Actor, it.IssueKey, it.Detail)
	case t[it.Kind] != "":
		return fmt.Sprintf(t[it.Kind], it.Actor, it.IssueKey)
	}
	line := it.Actor + " – " + it.IssueKey
	if it.Detail != "" {
		line += ": " + textx.Truncate(it.Detail, 120)
	}
	return line
}

// quoted reports whether the event's detail is quoted below its line (comment text).
func (it mailItem) quoted() bool {
	return (it.Kind == "comment" || it.Kind == "mention") && it.Detail != ""
}

// buildMail renders the e-mail (plain text + HTML) for one or more events, items in order of
// occurrence. A single event looks exactly like an immediate notification.
func (svc *Service) buildMail(u *domain.User, items []mailItem) mail.Message {
	t := mailTemplates(u.Lang)
	v := svc.newMailView(u.Lang, items)
	var first string
	switch {
	case len(items) == 1:
		it := items[0]
		first = it.line(t)
		e := v.Issues[0].Events[0]
		short := e.line()
		v.Subject = fmt.Sprintf("[%s] %s – %s", it.IssueKey, it.IssueTitle, short)
		v.Preheader = short
		if e.Quote != "" {
			v.Preheader += ": " + textx.Truncate(strings.Join(strings.Fields(e.Quote), " "), 140)
		}
	case len(v.Issues) == 1:
		is := v.Issues[0]
		v.Subject = fmt.Sprintf("[%s] %s – %s", is.Key, is.Title, fmt.Sprintf(t["digestOne"], len(items)))
		v.Preheader = v.Intro
	default:
		v.Subject = fmt.Sprintf("[%s] %s", svc.Site.AppName(), fmt.Sprintf(t["digestMany"], len(items), len(v.Issues)))
		v.Preheader = v.Intro
	}
	msg := mail.Message{To: u.Email, Subject: v.Subject, Body: v.renderText(first)}
	html, err := v.renderHTML()
	if err != nil {
		log.Printf("render notification mail: %v", err) // plain text still goes out
	} else {
		msg.HTML = html
	}
	return msg
}

// FlushDigests sends the bundled e-mails that are due: for every user whose oldest queued
// event is at least the bundling window old (all of them when bundling is off). Recipients,
// their e-mail preference and project access are checked again at sending time.
func (svc *Service) FlushDigests() error {
	now := svc.Clock.Now()
	cutoff := now.Add(-svc.Site.MailDigest()).UTC().Format(time.RFC3339)
	rows, err := svc.DB.Query(`SELECT user_id FROM mail_queue GROUP BY user_id HAVING MIN(created_at) <= ?`, cutoff)
	if err != nil {
		return err
	}
	var users []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			users = append(users, id)
		}
	}
	rows.Close()
	for _, uid := range users {
		if err := svc.flushUser(uid); err != nil {
			log.Printf("notification digest for user %d: %v", uid, err)
		}
	}
	return nil
}

// flushUser takes all queued events of one user out of the queue and sends them as one e-mail.
func (svc *Service) flushUser(uid int64) error {
	var items []mailItem
	err := svc.DB.Tx(func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT p.key || '-' || i.number, i.title, p.name, i.project_id, p.base_url, q.actor_name, q.kind, q.detail
			FROM mail_queue q JOIN issues i ON i.id = q.issue_id JOIN projects p ON p.id = i.project_id
			WHERE q.user_id = ? ORDER BY q.created_at, q.id`, uid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it mailItem
			if err := rows.Scan(&it.IssueKey, &it.IssueTitle, &it.Project, &it.ProjectID, &it.BaseURL, &it.Actor, &it.Kind, &it.Detail); err != nil {
				return err
			}
			items = append(items, it)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM mail_queue WHERE user_id = ?`, uid)
		return err
	})
	if err != nil {
		return err
	}
	u, err := access.UserByID(svc.DB, uid)
	if err != nil || !u.IsActive || !u.NotifyEmail {
		return nil
	}
	visible := items[:0]
	roles := map[int64]string{}
	for _, it := range items {
		role, ok := roles[it.ProjectID]
		if !ok {
			role, _ = svc.Auth.Role(u, it.ProjectID)
			roles[it.ProjectID] = role
		}
		if role != "" {
			visible = append(visible, it)
		}
	}
	if len(visible) > 0 {
		svc.Outbox.Enqueue(svc.buildMail(u, visible))
	}
	return nil
}
