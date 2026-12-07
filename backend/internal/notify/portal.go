package notify

// E-mails to customers (portal accounts) and account e-mails (invitation, password reset).
//
// Ticket e-mails to a customer ticket's contacts go through portal_mail, a queue in the database
// (nothing is lost on a restart; failed deliveries are retried). Each event waits a moment
// (portalDelay) so that a reply and the status change that usually follows it arrive as one
// e-mail, and a reply edited or deleted right away goes out as it is then. Status changes are not
// queued by the code that moves an issue (there are many: drag & drop, panel, GitLab, lane
// deletion …) but found in issue_log by FlushPortal, which compares the ticket's lane with the
// lane its customer was last told about (issues.customer_lane_id).

import (
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/mail"
	"kanban/internal/store"
	"kanban/internal/textx"
	"log"
	"strconv"
	"strings"
	"time"
)

const (
	portalDelay       = 90 * time.Second // events wait this long before they are sent
	portalStatusQuiet = time.Minute      // a lane change is mailed once it is this old (settled)
	portalMaxAttempts = 6
	portalMaxAge      = 3 * 24 * time.Hour // unsent rows (e.g. no SMTP) are dropped after this
	portalBatch       = 100
	portalCursorKey   = "portal_log_cursor"
)

// portalRetry is the wait after the n-th failed delivery (1-based).
func portalRetry(n int) time.Duration {
	return []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour}[min(n, portalMaxAttempts)-1]
}

// Portal e-mail kinds.
const (
	PortalReceived = "received" // the customer's own new ticket arrived
	PortalOpened   = "opened"   // the team opened a ticket for the customer (or added them as contact)
	PortalReply    = "reply"    // external comment of the team (detail: comment id)
	PortalStatus   = "status"   // lane changed (detail: "old → new")
	PortalClosed   = "closed"
	PortalReopened = "reopened"
)

var portalTexts = map[string]map[string]string{
	"de": {
		"c.received": "Ihre Anfrage ist bei %s eingegangen",
		"c.opened":   "%s hat ein Ticket für Sie angelegt",
		"c.reply":    "%s hat geantwortet",
		"c.status":   "%s hat den Status geändert",
		"c.closed":   "%s hat das Ticket als erledigt markiert",
		"c.reopened": "%s hat das Ticket wieder geöffnet",
		"c.open":     "Ticket ansehen",
		"c.footer":   "Sie erhalten diese E-Mail als Ansprechpartner für Tickets bei %s.",
		"c.manage":   "E-Mail-Benachrichtigungen abbestellen",
		"c.updates":  "%d Neuigkeiten",

		"inviteSubject": "Einladung: %s",
		"inviteBody":    "Hallo %s,\n\n%s hat Sie zum Kundenportal von %s eingeladen%s. Dort sehen Sie Ihre Tickets, legen neue an und antworten dem Team.\n\nWählen Sie hier Ihr Passwort (der Link ist 14 Tage gültig):\n%s\n",
		"inviteFor":     " (für %s)",
		"resetSubject":  "Passwort zurücksetzen: %s",
		"resetBody":     "Hallo %s,\n\nfür Ihr Konto bei %s wurde ein neues Passwort angefordert. Wählen Sie es hier:\n%s\n\nDer Link ist nur kurz gültig und funktioniert einmal. Wenn Sie nichts angefordert haben, ignorieren Sie diese E-Mail einfach.\n",
		"resetBodyTeam": "Hallo %s,\n\nfür dein Konto bei %s wurde ein neues Passwort angefordert. Wähle es hier:\n%s\n\nDer Link ist nur kurz gültig und funktioniert einmal. Wenn du nichts angefordert hast, ignoriere diese E-Mail einfach.\n",
	},
	"en": {
		"c.received": "Your request has reached %s",
		"c.opened":   "%s opened a ticket for you",
		"c.reply":    "%s replied",
		"c.status":   "%s changed the status",
		"c.closed":   "%s marked the ticket as done",
		"c.reopened": "%s reopened the ticket",
		"c.open":     "View ticket",
		"c.footer":   "You receive this email as a contact for tickets at %s.",
		"c.manage":   "Unsubscribe from email notifications",
		"c.updates":  "%d updates",

		"inviteSubject": "Invitation: %s",
		"inviteBody":    "Hello %s,\n\n%s invited you to the customer portal of %s%s. There you see your tickets, open new ones and reply to the team.\n\nChoose your password here (the link is valid for 14 days):\n%s\n",
		"inviteFor":     " (for %s)",
		"resetSubject":  "Reset password: %s",
		"resetBody":     "Hello %s,\n\na new password was requested for your account at %s. Choose it here:\n%s\n\nThe link is valid for a short time and works once. If you didn't ask for it, just ignore this email.\n",
		"resetBodyTeam": "Hello %s,\n\na new password was requested for your account at %s. Choose it here:\n%s\n\nThe link is valid for a short time and works once. If you didn't ask for it, just ignore this email.\n",
	},
}

func portalTemplates(lang string) map[string]string {
	if t, ok := portalTexts[lang]; ok {
		return t
	}
	return portalTexts["de"]
}

// ---------- account e-mails ----------

// Invite e-mails an invitation link to a new customer account (auth.AccountMail).
func (svc *Service) Invite(to *domain.User, inviter, customer, link string) {
	t := portalTemplates(to.Lang)
	app := svc.Site.AppName()
	forCustomer := ""
	if customer != "" {
		forCustomer = fmt.Sprintf(t["inviteFor"], customer)
	}
	svc.Outbox.Enqueue(mail.Message{To: to.Email, Subject: fmt.Sprintf(t["inviteSubject"], app),
		Body: fmt.Sprintf(t["inviteBody"], to.Name, inviter, app, forCustomer, link)})
}

// PasswordReset e-mails a password reset link (auth.AccountMail).
func (svc *Service) PasswordReset(to *domain.User, link string) {
	t := portalTemplates(to.Lang)
	app := svc.Site.AppName()
	body := t["resetBodyTeam"]
	if to.IsCustomer() {
		body = t["resetBody"]
	}
	svc.Outbox.Enqueue(mail.Message{To: to.Email, Subject: fmt.Sprintf(t["resetSubject"], app), Body: fmt.Sprintf(body, to.Name, app, link)})
}

// ---------- ticket e-mails ----------

// queuePortal queues one event for customer account uid.
func (svc *Service) queuePortal(q store.Querier, uid, issueID int64, kind, actor, detail string) {
	now := svc.Clock.Now().UTC()
	if _, err := q.Exec(`INSERT INTO portal_mail (user_id, issue_id, kind, actor_name, detail, created_at, next_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uid, issueID, kind, textx.Truncate(actor, 120), detail, now.Format(time.RFC3339), now.Add(portalDelay).Format(time.RFC3339)); err != nil {
		log.Printf("queue portal mail for user %d: %v", uid, err)
	}
}

// contacts lists the active customer accounts that are contacts of an issue.
func (svc *Service) contacts(issueID int64) []int64 {
	rows, err := svc.DB.Query(`SELECT u.id FROM issue_contacts c JOIN users u ON u.id = c.user_id
		WHERE c.issue_id = ? AND u.customer_id IS NOT NULL AND u.is_active = 1 AND u.deleted_at IS NULL`, issueID)
	if err != nil {
		log.Printf("portal mail contacts of issue %d: %v", issueID, err)
		return nil
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// Received confirms a new ticket to the customer account that opened it.
func (svc *Service) Received(issueID, userID int64) {
	svc.queuePortal(svc.DB, userID, issueID, PortalReceived, "", "")
}

// Opened tells customer accounts that the team opened a ticket for them (issues.CustomerMail).
func (svc *Service) Opened(issueID, actorID int64, userIDs []int64) {
	actor := access.UserName(svc.DB, &actorID)
	for _, id := range userIDs {
		svc.queuePortal(svc.DB, id, issueID, PortalOpened, actor, "")
	}
}

// Replied sends the team's external comment to the ticket's contacts (issues.CustomerMail).
func (svc *Service) Replied(issueID, commentID int64) {
	for _, id := range svc.contacts(issueID) {
		svc.queuePortal(svc.DB, id, issueID, PortalReply, "", strconv.FormatInt(commentID, 10))
	}
}

// FlushPortal finds settled status changes of customer tickets and sends the due e-mails.
func (svc *Service) FlushPortal() error {
	if err := svc.detectStatusChanges(); err != nil {
		log.Printf("portal status changes: %v", err)
	}
	return svc.sendPortal()
}

// customerTicketSQL matches issue i (joined with projects p) as a customer ticket.
const customerTicketSQL = `i.customer_id IS NOT NULL AND p.is_support = 1 AND EXISTS (SELECT 1 FROM issue_types t WHERE t.id = i.type_id AND t.is_epic = 1)`

// detectStatusChanges reads the lane changes in issue_log since the last run (once they are
// portalStatusQuiet old) and queues a status e-mail for each customer ticket whose lane differs
// from the one its customer last heard of.
func (svc *Service) detectStatusChanges() error {
	var cursor int64
	if v := svcSetting(svc.DB, portalCursorKey); v != "" {
		cursor, _ = strconv.ParseInt(v, 10, 64)
	} else {
		// First run: start at the end of the log; earlier changes were never meant for customers.
		if err := svc.DB.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM issue_log`).Scan(&cursor); err != nil {
			return err
		}
		return setSetting(svc.DB, portalCursorKey, strconv.FormatInt(cursor, 10))
	}
	cutoff := svc.Clock.Now().Add(-portalStatusQuiet).UTC().Format(time.RFC3339)
	rows, err := svc.DB.Query(`SELECT id, issue_id, kind, at FROM issue_log WHERE id > ? ORDER BY id LIMIT 1000`, cursor)
	if err != nil {
		return err
	}
	touched := map[int64]bool{}
	last := cursor
	for rows.Next() {
		var id, issueID int64
		var kind, at string
		if err := rows.Scan(&id, &issueID, &kind, &at); err != nil {
			rows.Close()
			return err
		}
		if at > cutoff {
			break // not settled yet; the next run continues here
		}
		last = id
		if kind == "lane" {
			touched[issueID] = true
		}
	}
	rows.Close()
	for issueID := range touched {
		if err := svc.statusChanged(issueID); err != nil {
			log.Printf("portal status of issue %d: %v", issueID, err)
		}
	}
	if last != cursor {
		return setSetting(svc.DB, portalCursorKey, strconv.FormatInt(last, 10))
	}
	return nil
}

// statusChanged queues the status e-mail of one customer ticket if its lane changed since its
// customer was last told, and remembers the lane.
func (svc *Service) statusChanged(issueID int64) error {
	var lane int64
	var told sql.NullInt64
	var name, oldName string
	var done, wasDone bool
	err := svc.DB.QueryRow(`SELECT i.lane_id, i.customer_lane_id, l.name, l.is_done, COALESCE(ol.name, ''), COALESCE(ol.is_done, 0)
		FROM issues i JOIN projects p ON p.id = i.project_id JOIN lanes l ON l.id = i.lane_id LEFT JOIN lanes ol ON ol.id = i.customer_lane_id
		WHERE i.id = ? AND `+customerTicketSQL, issueID).Scan(&lane, &told, &name, &done, &oldName, &wasDone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // not a customer ticket (any more)
	}
	if err != nil || (told.Valid && told.Int64 == lane) {
		return err
	}
	kind := PortalStatus
	switch {
	case done && !wasDone:
		kind = PortalClosed
	case !done && wasDone:
		kind = PortalReopened
	}
	detail := name
	if oldName != "" {
		detail = oldName + " → " + name
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE issues SET customer_lane_id = ? WHERE id = ?`, lane, issueID); err != nil {
		return err
	}
	for _, uid := range svc.contacts(issueID) {
		svc.queuePortal(tx, uid, issueID, kind, "", detail)
	}
	return tx.Commit()
}

// portalRow is one queued event.
type portalRow struct {
	id, userID, issueID int64
	kind, actor, detail string
	attempts            int
}

// sendPortal sends the due events, one e-mail per account and ticket.
func (svc *Service) sendPortal() error {
	now := svc.Clock.Now().UTC()
	if _, err := svc.DB.Exec(`DELETE FROM portal_mail WHERE created_at < ?`, now.Add(-portalMaxAge).Format(time.RFC3339)); err != nil {
		return err
	}
	if !svc.Mailer.Configured() {
		return nil // rows wait (for a while) until SMTP is set up
	}
	rows, err := svc.DB.Query(`SELECT id, user_id, issue_id, kind, actor_name, detail, attempts FROM portal_mail WHERE next_at <= ? ORDER BY id LIMIT ?`,
		now.Format(time.RFC3339), portalBatch)
	if err != nil {
		return err
	}
	type group struct {
		userID, issueID int64
		rows            []portalRow
	}
	var groups []*group
	idx := map[[2]int64]*group{}
	for rows.Next() {
		var r portalRow
		if err := rows.Scan(&r.id, &r.userID, &r.issueID, &r.kind, &r.actor, &r.detail, &r.attempts); err != nil {
			rows.Close()
			return err
		}
		k := [2]int64{r.userID, r.issueID}
		g := idx[k]
		if g == nil {
			g = &group{userID: r.userID, issueID: r.issueID}
			idx[k] = g
			groups = append(groups, g)
		}
		g.rows = append(g.rows, r)
	}
	rows.Close()
	for _, g := range groups {
		msg, ok := svc.portalMessage(g.userID, g.issueID, g.rows)
		ids := make([]string, len(g.rows))
		for i, r := range g.rows {
			ids[i] = strconv.FormatInt(r.id, 10)
		}
		in := strings.Join(ids, ",") // ids from the database, not user input
		if ok {
			if err := svc.Mailer.Deliver(msg); err != nil {
				attempts := g.rows[0].attempts + 1
				if attempts >= portalMaxAttempts {
					log.Printf("portal mail to user %d about issue %d failed %d times, dropped: %v", g.userID, g.issueID, attempts, err)
				} else {
					log.Printf("portal mail to user %d about issue %d failed (attempt %d): %v", g.userID, g.issueID, attempts, err)
					_, _ = svc.DB.Exec(`UPDATE portal_mail SET attempts = ?, next_at = ? WHERE id IN (`+in+`)`,
						attempts, now.Add(portalRetry(attempts)).Format(time.RFC3339))
					continue
				}
			}
		}
		if _, err := svc.DB.Exec(`DELETE FROM portal_mail WHERE id IN (` + in + `)`); err != nil {
			return err
		}
	}
	return nil
}

// portalMessage builds the e-mail of one account about one ticket. ok is false when nothing is
// to be sent: the account is gone, opted out or no longer sees the ticket, or every event lapsed
// (a reply deleted in the meantime).
func (svc *Service) portalMessage(uid, issueID int64, rows []portalRow) (mail.Message, bool) {
	u, err := access.UserByID(svc.DB, uid)
	if err != nil || !u.IsActive || !u.IsCustomer() || !u.NotifyEmail {
		return mail.Message{}, false
	}
	var it mailItem
	var visible bool
	err = svc.DB.QueryRow(`SELECT p.key || '-' || i.number, i.title, p.name, i.project_id, p.base_url,
		i.customer_id = ? AND `+customerTicketSQL+` AND EXISTS (SELECT 1 FROM project_customers WHERE project_id = p.id AND customer_id = ?)
		FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, *u.CustomerID, *u.CustomerID, issueID).
		Scan(&it.IssueKey, &it.IssueTitle, &it.Project, &it.ProjectID, &it.BaseURL, &visible)
	if err != nil || !visible {
		return mail.Message{}, false
	}
	t := portalTemplates(u.Lang)
	base := svc.Site.ProjectURL(it.BaseURL)
	var events []eventView
	var first string
	for _, r := range rows {
		e, ok := svc.portalEvent(t, it.Project, r)
		if !ok {
			continue
		}
		if first == "" {
			first = e.line()
		}
		events = append(events, e)
	}
	if len(events) == 0 {
		return mail.Message{}, false
	}
	v := svc.newMailView(u.Lang, []mailItem{it})
	v.Issues[0].URL = base + "/portal/t/" + it.IssueKey
	v.Issues[0].Events = events
	v.OpenLabel = t["c.open"]
	v.Footer = fmt.Sprintf(t["c.footer"], it.Project)
	v.Manage, v.ManageURL = t["c.manage"], base+"/portal/profile"
	short := first
	if len(events) > 1 {
		short = fmt.Sprintf(t["c.updates"], len(events))
		first = ""
	}
	v.Subject = fmt.Sprintf("[%s] %s – %s", it.IssueKey, it.IssueTitle, short)
	v.Preheader = short
	if q := events[0].Quote; q != "" && len(events) == 1 {
		v.Preheader += ": " + textx.Truncate(strings.Join(strings.Fields(q), " "), 140)
	}
	msg := mail.Message{To: u.Email, Subject: v.Subject, Body: v.renderText(first)}
	if html, err := v.renderHTML(); err == nil {
		msg.HTML = html
	} else {
		log.Printf("render portal mail: %v", err)
	}
	return msg, true
}

// portalEvent renders one queued event; ok is false when it lapsed.
func (svc *Service) portalEvent(t map[string]string, project string, r portalRow) (eventView, bool) {
	actor := r.actor
	var quote string
	if r.kind == PortalReply {
		id, _ := strconv.ParseInt(r.detail, 10, 64)
		var body, author string
		err := svc.DB.QueryRow(`SELECT c.body, COALESCE(u.name, '') FROM comments c LEFT JOIN users u ON u.id = c.user_id
			WHERE c.id = ? AND c.issue_id = ? AND c.visibility = 'external'`, id, r.issueID).Scan(&body, &author)
		if err != nil {
			return eventView{}, false // deleted (or no longer a reply) before it went out
		}
		actor, quote = author, body
	}
	if actor == "" {
		actor = project
	}
	format := t["c."+r.kind]
	if format == "" {
		return eventView{}, false
	}
	before, after, _ := strings.Cut(format, "%s")
	e := eventView{Before: before, Actor: actor, After: after, Initials: initials(actor), AvatarBg: template.CSS(avatarColor(actor))}
	switch r.kind {
	case PortalStatus, PortalClosed, PortalReopened:
		old, nw, ok := strings.Cut(r.detail, " → ")
		if !ok {
			old, nw = "", r.detail
		}
		e.Old, e.New = old, nw
	case PortalReply:
		e.Quote, e.More = quoteText(quote)
	}
	return e, true
}

// svcSetting reads an app_settings value ("" when unset).
func svcSetting(q store.Querier, key string) string {
	var v string
	_ = q.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&v)
	return v
}

func setSetting(q store.Querier, key, value string) error {
	_, err := q.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}
