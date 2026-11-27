package app

import (
	"fmt"
	"kanban/internal/mail"
	"log"
	"net/http"
	"slices"
	"strings"
)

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
		a.outbox.Enqueue(mail.Message{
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
		"configured": s.Configured(),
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
	if !a.mailer.Configured() {
		return errStatus(400, "smtp_not_configured", "SMTP is not configured (Administration → E-Mail)")
	}
	t := mailTexts[u.Lang]
	if t == nil {
		t = mailTexts["de"]
	}
	err := a.mailer.Deliver(mail.Message{To: in.To, Subject: a.appName() + ": " + t["test"], Body: t["testbody"] + "\n\n" + a.appURL() + "\n"})
	if err != nil {
		return errStatus(502, "smtp_failed", err.Error())
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}
