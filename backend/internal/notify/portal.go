package notify

// E-mails to customers (portal accounts) and account e-mails (invitation, password reset).
//
// Ticket e-mails to a customer ticket's contacts go through portal_mail, a queue in the database:
// nothing is lost on a restart, failed deliveries are retried. Every event waits portalDelay, and
// all queued events of an account and ticket go out together once one of them is due, so a reply
// and the status change that usually follows it arrive as one e-mail, and a reply edited or
// deleted right away goes out as it is then.
//
// Status changes are not queued by the code that moves an issue (drag & drop, panel, GitLab, lane
// deletion …) but found in issue_log, which triggers write. Each run of FlushPortal handles the
// lane changes the previous run saw (so quick moves settle first) and compares the ticket's lane
// with the one its customer last heard of (issues.customer_lane_id).

import (
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/mail"
	"kanban/internal/store"
	"kanban/internal/textx"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	portalDelay       = 2 * time.Minute // events wait this long before they are sent
	portalMaxAttempts = 6
	portalMaxAge      = 3 * 24 * time.Hour  // unsent rows (e.g. no SMTP) are dropped after this
	portalBatch       = 100                 // account/ticket pairs per run
	portalCursorKey   = "portal_log_cursor" // issue_log handled up to this id
	portalSeenKey     = "portal_log_seen"   // highest issue_log id the previous run saw
	laneSep           = "\n"                // between the old and the new lane name of a status event
	waitingLane       = "\x00"              // stands for the "waiting for customer" lane in a status event
)

// portalRetry is the wait after the n-th failed delivery (1-based).
func portalRetry(n int) time.Duration {
	waits := []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}
	return waits[min(n, len(waits))-1]
}

// Portal e-mail kinds.
const (
	PortalReceived = "received" // the customer's own new ticket arrived
	PortalOpened   = "opened"   // the team opened a ticket for the customer
	PortalAdded    = "added"    // the team made the account a contact of a ticket
	PortalReply    = "reply"    // external comment of the team (detail: comment id)
	PortalStatus   = "status"   // lane changed (detail: old and new lane, laneSep between)
	PortalWaiting  = "waiting"  // moved to the "waiting for customer" lane (detail as status)
	PortalClosed   = "closed"
	PortalReopened = "reopened"
)

var portalTexts = map[string]map[string]string{
	"de": {
		"c.received":    "Wir haben Ihr Ticket erhalten",
		"c.opened":      "%s hat ein Ticket für Sie angelegt",
		"c.added":       "%s hat Sie zu diesem Ticket hinzugefügt",
		"c.reply":       "%s hat geantwortet",
		"c.status":      "Der Status hat sich geändert",
		"c.waiting":     "Wir benötigen Ihre Antwort",
		"c.waitingLane": "Wartet auf Ihre Antwort",
		"c.closed":      "Das Ticket ist erledigt",
		"c.reopened":    "Das Ticket wurde wieder geöffnet",
		"c.open":        "Ticket ansehen",
		"c.answer":      "Im Portal antworten",
		"c.footer":      "Sie erhalten diese E-Mail, weil Sie Ansprechpartner für dieses Ticket sind.",
		"c.manage":      "E-Mail-Benachrichtigungen abbestellen",
		"c.updates":     "%d Neuigkeiten",
		"c.team":        "Das Team",

		"inviteSubject":       "Ihr Zugang zum Kundenportal von %s",
		"inviteBody":          "Hallo %s,\n\n%s hat Sie%s zum Kundenportal von %s eingeladen.\n\nWählen Sie hier Ihr Passwort (der Link ist 14 Tage gültig):\n%s\n\nSie melden sich mit Ihrer E-Mail-Adresse an.\n",
		"inviteFor":           " für %s",
		"resetSubject":        "Passwort zurücksetzen: %s",
		"resetBody":           "Hallo %s,\n\nfür Ihr Konto bei %s wurde ein neues Passwort angefordert. Wählen Sie es hier:\n%s\n\nDer Link ist zwei Stunden gültig und kann nur einmal verwendet werden. Wenn Sie nichts angefordert haben, ignorieren Sie diese E-Mail einfach.\n",
		"resetBodyTeam":       "Hallo %s,\n\nfür dein Konto bei %s wurde ein neues Passwort angefordert. Wähle es hier:\n%s\n\nDer Link ist zwei Stunden gültig und kann nur einmal verwendet werden. Wenn du nichts angefordert hast, ignoriere diese E-Mail einfach.\n",
		"resetByBody":         "Hallo %s,\n\n%s hat dir einen Link geschickt, mit dem du ein neues Passwort für dein Konto bei %s wählst:\n%s\n\nDer Link ist zwei Stunden gültig und kann nur einmal verwendet werden. Bis dahin gilt dein bisheriges Passwort.\n",
		"resetByBodyCustomer": "Hallo %s,\n\n%s hat Ihnen einen Link geschickt, mit dem Sie ein neues Passwort für Ihr Konto bei %s wählen:\n%s\n\nDer Link ist zwei Stunden gültig und kann nur einmal verwendet werden. Bis dahin gilt Ihr bisheriges Passwort.\n",
		"inviteTeamSubject":   "Dein Zugang zu %s",
		"inviteTeamBody":      "Hallo %s,\n\n%s hat dich zu %s eingeladen.\n\nWähle hier dein Passwort (der Link ist 14 Tage gültig):\n%s\n\nDu meldest dich mit deiner E-Mail-Adresse oder deinem Benutzernamen (%s) an.\n",
	},
	"en": {
		"c.received":    "We have received your ticket",
		"c.opened":      "%s opened a ticket for you",
		"c.added":       "%s added you to this ticket",
		"c.reply":       "%s replied",
		"c.status":      "The status changed",
		"c.waiting":     "We need your reply",
		"c.waitingLane": "Waiting for your reply",
		"c.closed":      "The ticket is done",
		"c.reopened":    "The ticket was reopened",
		"c.open":        "View ticket",
		"c.answer":      "Reply in the portal",
		"c.footer":      "You're receiving this email because you're a contact for this ticket.",
		"c.manage":      "Unsubscribe from email notifications",
		"c.updates":     "%d updates",
		"c.team":        "The team",

		"inviteSubject":     "Your access to the %s customer portal",
		"inviteBody":        "Hello %s,\n\n%s invited you%s to the %s customer portal.\n\nChoose your password here (the link is valid for 14 days):\n%s\n\nYou sign in with your email address.\n",
		"inviteFor":         " for %s",
		"resetSubject":      "Reset password: %s",
		"resetBody":         "Hello %s,\n\nA new password was requested for your account at %s. Choose it here:\n%s\n\nThe link is valid for two hours and can only be used once. If you didn't ask for it, just ignore this email.\n",
		"resetByBody":       "Hello %s,\n\n%s sent you a link to choose a new password for your account at %s:\n%s\n\nThe link is valid for two hours and can only be used once. Until then your current password keeps working.\n",
		"inviteTeamSubject": "Your access to %s",
		"inviteTeamBody":    "Hello %s,\n\n%s invited you to %s.\n\nChoose your password here (the link is valid for 14 days):\n%s\n\nYou sign in with your email address or your username (%s).\n",
	},
}

func portalTemplates(lang string) map[string]string {
	if t, ok := portalTexts[lang]; ok {
		return t
	}
	return portalTexts["de"]
}

// ---------- account e-mails ----------

// Invite e-mails an invitation link to a new account (auth.AccountMail).
func (svc *Service) Invite(to *domain.User, inviter, customer, link string) {
	t := portalTemplates(to.Lang)
	app := svc.Site.AppName()
	if !to.IsCustomer() {
		svc.Outbox.Enqueue(mail.Message{To: to.Email, Subject: fmt.Sprintf(t["inviteTeamSubject"], app),
			Body: fmt.Sprintf(t["inviteTeamBody"], to.Name, inviter, app, link, to.Username)})
		return
	}
	forCustomer := ""
	if customer != "" {
		forCustomer = fmt.Sprintf(t["inviteFor"], customer)
	}
	svc.Outbox.Enqueue(mail.Message{To: to.Email, Subject: fmt.Sprintf(t["inviteSubject"], app),
		Body: fmt.Sprintf(t["inviteBody"], to.Name, inviter, forCustomer, app, link)})
}

// PasswordReset e-mails a password reset link (auth.AccountMail); by is the admin who sent it, ""
// when the user asked for it.
func (svc *Service) PasswordReset(to *domain.User, by, link string) {
	t := portalTemplates(to.Lang)
	app := svc.Site.AppName()
	subject := fmt.Sprintf(t["resetSubject"], app)
	if by != "" {
		body := t["resetByBody"]
		if b := t["resetByBodyCustomer"]; b != "" && to.IsCustomer() {
			body = b // German: "Sie" for customers
		}
		svc.Outbox.Enqueue(mail.Message{To: to.Email, Subject: subject, Body: fmt.Sprintf(body, to.Name, by, app, link)})
		return
	}
	body := t["resetBody"]
	if b := t["resetBodyTeam"]; b != "" && !to.IsCustomer() {
		body = b // German: "du" for the team
	}
	svc.Outbox.Enqueue(mail.Message{To: to.Email, Subject: subject, Body: fmt.Sprintf(body, to.Name, app, link)})
}

// ---------- ticket e-mails ----------

// queuePortal queues one event for customer account uid.
func (svc *Service) queuePortal(q store.Querier, uid, issueID int64, kind, actor, detail string) error {
	now := svc.Clock.Now().UTC()
	_, err := q.Exec(`INSERT INTO portal_mail (user_id, issue_id, kind, actor_name, detail, created_at, next_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uid, issueID, kind, textx.Truncate(actor, 120), detail, now.Format(time.RFC3339), now.Add(portalDelay).Format(time.RFC3339))
	return err
}

// queueAll queues an event for several accounts; failures are logged (the action that caused the
// event is done already).
func (svc *Service) queueAll(uids []int64, issueID int64, kind, actor, detail string) {
	for _, uid := range uids {
		if err := svc.queuePortal(svc.DB, uid, issueID, kind, actor, detail); err != nil {
			log.Printf("queue portal mail for user %d: %v", uid, err)
		}
	}
}

// contacts lists the active customer accounts that are contacts of an issue.
func contacts(q store.Querier, issueID int64) ([]int64, error) {
	return store.IDs(q, `SELECT u.id FROM issue_contacts c JOIN users u ON u.id = c.user_id
		WHERE c.issue_id = ? AND u.customer_id IS NOT NULL AND u.is_active = 1 AND u.deleted_at IS NULL`, issueID)
}

// Received confirms a new ticket to the customer account that opened it.
func (svc *Service) Received(issueID, userID int64) {
	svc.queueAll([]int64{userID}, issueID, PortalReceived, "", "")
}

// Opened tells customer accounts that the team opened a ticket for them (issues.CustomerMail).
func (svc *Service) Opened(issueID, actorID int64, userIDs []int64) {
	svc.queueAll(userIDs, issueID, PortalOpened, access.UserName(svc.DB, &actorID), "")
}

// Added tells customer accounts that the team made them contacts of a ticket (issues.CustomerMail).
func (svc *Service) Added(issueID, actorID int64, userIDs []int64) {
	svc.queueAll(userIDs, issueID, PortalAdded, access.UserName(svc.DB, &actorID), "")
}

// Replied sends the team's external comment to the ticket's contacts (issues.CustomerMail).
func (svc *Service) Replied(issueID, commentID int64) {
	ids, err := contacts(svc.DB, issueID)
	if err != nil {
		log.Printf("portal mail contacts of issue %d: %v", issueID, err)
		return
	}
	svc.queueAll(ids, issueID, PortalReply, "", strconv.FormatInt(commentID, 10))
}

// FlushPortal finds settled status changes of customer tickets and sends the due e-mails.
func (svc *Service) FlushPortal() error {
	if err := svc.detectStatusChanges(); err != nil {
		log.Printf("portal status changes: %v", err)
	}
	return svc.sendPortal()
}

// setting reads an app_settings value; ok is false when it is not set.
func setting(q store.Querier, key string) (int64, bool, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil, err
}

func setSetting(q store.Querier, key string, v int64) error {
	_, err := q.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, strconv.FormatInt(v, 10))
	return err
}

// detectStatusChanges handles the lane changes in issue_log that the previous run saw (so they had
// a run's time to settle): for each customer ticket among them it queues a status e-mail if its
// lane (or whether that lane is done) differs from what its customer last heard of. A ticket that
// fails is logged and skipped: its next change is mailed again.
func (svc *Service) detectStatusChanges() error {
	var last int64
	if err := svc.DB.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM issue_log`).Scan(&last); err != nil {
		return err
	}
	cursor, ok, err := setting(svc.DB, portalCursorKey)
	if err != nil {
		return err
	}
	if !ok { // first run: earlier changes were never meant for customers
		if err := setSetting(svc.DB, portalCursorKey, last); err != nil {
			return err
		}
		return setSetting(svc.DB, portalSeenKey, last)
	}
	seen, _, err := setting(svc.DB, portalSeenKey)
	if err != nil {
		return err
	}
	if seen > cursor {
		issues, err := store.IDs(svc.DB, `SELECT DISTINCT i.id FROM issue_log g JOIN issues i ON i.id = g.issue_id
			JOIN projects p ON p.id = i.project_id WHERE g.kind = 'lane' AND g.id > ? AND g.id <= ? AND `+access.CustomerTicketSQL, cursor, seen)
		if err != nil {
			return err
		}
		for _, id := range issues {
			if err := svc.statusChanged(id); err != nil {
				log.Printf("portal status of issue %d: %v", id, err)
			}
		}
		if err := setSetting(svc.DB, portalCursorKey, seen); err != nil {
			return err
		}
	}
	return setSetting(svc.DB, portalSeenKey, last)
}

// statusChanged queues the status e-mail of one customer ticket if its lane, or whether that lane
// is done, changed since its customer was last told, and remembers both.
func (svc *Service) statusChanged(issueID int64) error {
	var lane int64
	var told sql.NullInt64
	var name, oldName string
	var done, wasDone, waiting, wasWaiting bool
	err := svc.DB.QueryRow(`SELECT i.lane_id, i.customer_lane_id, l.name, l.is_done, COALESCE(ol.name, ''),
			COALESCE(i.customer_done, ol.is_done, 0), i.lane_id IS p.waiting_lane_id, i.customer_lane_id IS p.waiting_lane_id
		FROM issues i JOIN projects p ON p.id = i.project_id JOIN lanes l ON l.id = i.lane_id LEFT JOIN lanes ol ON ol.id = i.customer_lane_id
		WHERE i.id = ? AND `+access.CustomerTicketSQL, issueID).Scan(&lane, &told, &name, &done, &oldName, &wasDone, &waiting, &wasWaiting)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // not a customer ticket (any more)
	}
	if err != nil || (told.Valid && told.Int64 == lane && done == wasDone) {
		return err
	}
	kind := PortalStatus
	switch {
	case done && !wasDone:
		kind = PortalClosed
	case !done && wasDone:
		kind = PortalReopened
	case waiting:
		kind = PortalWaiting
	}
	if waiting {
		name = waitingLane
	}
	if wasWaiting && told.Valid {
		oldName = waitingLane
	}
	to, err := contacts(svc.DB, issueID)
	if err != nil {
		return err
	}
	return svc.DB.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE issues SET customer_lane_id = ?, customer_done = ? WHERE id = ?`, lane, done, issueID); err != nil {
			return err
		}
		for _, uid := range to {
			if err := svc.queuePortal(tx, uid, issueID, kind, "", oldName+laneSep+name); err != nil {
				return err
			}
		}
		return nil
	})
}

// portalRow is one queued event.
type portalRow struct {
	id, userID, issueID int64
	kind, actor, detail string
	attempts            int
}

// sendPortal sends, for every account and ticket with a due event, one e-mail with all their
// queued events.
func (svc *Service) sendPortal() error {
	now := svc.Clock.Now().UTC()
	if _, err := svc.DB.Exec(`DELETE FROM portal_mail WHERE created_at < ?`, now.Add(-portalMaxAge).Format(time.RFC3339)); err != nil {
		return err
	}
	if !svc.Mailer.Configured() {
		return nil // rows wait (for a while) until SMTP is set up
	}
	pairs, err := store.ScanAll(svc.DB, func(s store.Scanner) ([2]int64, error) {
		var p [2]int64
		err := s.Scan(&p[0], &p[1])
		return p, err
	}, `SELECT user_id, issue_id FROM portal_mail GROUP BY user_id, issue_id HAVING MIN(next_at) <= ? LIMIT ?`, now.Format(time.RFC3339), portalBatch)
	if err != nil {
		return err
	}
	for _, pair := range pairs {
		rows, err := store.ScanAll(svc.DB, func(s store.Scanner) (portalRow, error) {
			var r portalRow
			err := s.Scan(&r.id, &r.userID, &r.issueID, &r.kind, &r.actor, &r.detail, &r.attempts)
			return r, err
		}, `SELECT id, user_id, issue_id, kind, actor_name, detail, attempts FROM portal_mail WHERE user_id = ? AND issue_id = ? ORDER BY id`, pair[0], pair[1])
		if err != nil {
			return err
		}
		if err := svc.sendGroup(now, rows); err != nil {
			return err
		}
	}
	return nil
}

// sendGroup sends one account's queued events about one ticket: delivered or lapsed rows go, a
// failure is retried later (up to portalMaxAttempts).
func (svc *Service) sendGroup(now time.Time, rows []portalRow) error {
	ids := make([]string, len(rows))
	attempts := 0
	for i, r := range rows {
		ids[i] = strconv.FormatInt(r.id, 10)
		attempts = max(attempts, r.attempts)
	}
	in := strings.Join(ids, ",") // ids from the database, not user input
	uid, issueID := rows[0].userID, rows[0].issueID
	msg, ok, err := svc.portalMessage(uid, issueID, rows)
	if err == nil && ok {
		err = svc.Mailer.Deliver(msg)
	}
	if err != nil {
		attempts++
		if attempts < portalMaxAttempts {
			log.Printf("portal mail to user %d about issue %d failed (attempt %d): %v", uid, issueID, attempts, err)
			_, err := svc.DB.Exec(`UPDATE portal_mail SET attempts = ?, next_at = ? WHERE id IN (`+in+`)`, attempts, now.Add(portalRetry(attempts)).Format(time.RFC3339))
			return err
		}
		log.Printf("portal mail to user %d about issue %d failed %d times, dropped: %v", uid, issueID, attempts, err)
	}
	_, err = svc.DB.Exec(`DELETE FROM portal_mail WHERE id IN (` + in + `)`)
	return err
}

// portalMessage builds the e-mail of one account about one ticket. ok is false when there is
// nothing to send: the account is gone, opted out or no longer sees the ticket, or every event
// lapsed (a reply deleted in the meantime).
func (svc *Service) portalMessage(uid, issueID int64, rows []portalRow) (mail.Message, bool, error) {
	u, err := access.UserByID(svc.DB, uid)
	if errors.Is(err, httpx.ErrNotFound) {
		return mail.Message{}, false, nil
	}
	if err != nil {
		return mail.Message{}, false, err
	}
	if !u.IsActive || !u.IsCustomer() || !u.NotifyEmail {
		return mail.Message{}, false, nil
	}
	var it mailItem
	var visible bool
	err = svc.DB.QueryRow(`SELECT p.key || '-' || i.number, i.title, p.name, i.project_id, p.base_url, `+access.VisibleToCustomerSQL+`
		FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, *u.CustomerID, issueID).
		Scan(&it.IssueKey, &it.IssueTitle, &it.Project, &it.ProjectID, &it.BaseURL, &visible)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !visible) {
		return mail.Message{}, false, nil
	}
	if err != nil {
		return mail.Message{}, false, err
	}
	t := portalTemplates(u.Lang)
	v := svc.newMailView(u.Lang, []mailItem{it})
	var events []eventView
	for _, r := range rows {
		e, ok, err := svc.portalEvent(v, t, r)
		if err != nil {
			return mail.Message{}, false, err
		}
		if ok {
			events = append(events, e)
		}
	}
	if len(events) == 0 {
		return mail.Message{}, false, nil
	}
	base := svc.Site.ProjectURL(it.BaseURL)
	v.Issues[0].URL = base + "/portal/t/" + it.IssueKey
	v.Issues[0].Events = events
	v.OpenLabel = t["c.open"]
	if waitingNow(rows) {
		v.OpenLabel = t["c.answer"]
	}
	v.Footer = t["c.footer"]
	v.Manage, v.ManageURL = t["c.manage"], base+"/portal/profile"
	first := events[0].line()
	short, subject := first, first
	if len(events) > 1 {
		short = fmt.Sprintf(t["c.updates"], len(events))
		subject, first = short, ""
		if i := slices.IndexFunc(events, func(e eventView) bool { return e.Quote != "" }); i >= 0 {
			subject = events[i].line() // the team's reply is what matters
		}
	}
	v.Subject = fmt.Sprintf("[%s] %s – %s", it.IssueKey, it.IssueTitle, subject)
	v.Preheader = short
	if len(events) == 1 {
		v.Preheader = events[0].preview()
	}
	msg := mail.Message{To: u.Email, Subject: v.Subject, Body: v.renderText(first)}
	if html, err := v.renderHTML(); err == nil {
		msg.HTML = html
	} else {
		log.Printf("render portal mail: %v", err)
	}
	return msg, true, nil
}

// waitingNow reports whether the last status event of rows says the ticket waits for the customer.
func waitingNow(rows []portalRow) bool {
	waiting := false
	for _, r := range rows {
		switch r.kind {
		case PortalWaiting:
			waiting = true
		case PortalStatus, PortalClosed, PortalReopened:
			waiting = false
		}
	}
	return waiting
}

// portalIcons stand in for a person's initials in events nobody in particular did.
var portalIcons = map[string]string{
	PortalReceived: "✓",
	PortalStatus:   "→",
	PortalWaiting:  "?",
	PortalClosed:   "✓",
	PortalReopened: "↺",
}

// portalEvent renders one queued event; ok is false when it lapsed (a reply deleted meanwhile).
func (svc *Service) portalEvent(v *mailView, t map[string]string, r portalRow) (eventView, bool, error) {
	format := t["c."+r.kind]
	if format == "" {
		return eventView{}, false, nil
	}
	actor := r.actor
	var quote string
	if r.kind == PortalReply {
		id, _ := strconv.ParseInt(r.detail, 10, 64)
		err := svc.DB.QueryRow(`SELECT c.body, COALESCE(u.name, '') FROM comments c LEFT JOIN users u ON u.id = c.user_id
			WHERE c.id = ? AND c.issue_id = ? AND c.visibility = 'external'`, id, r.issueID).Scan(&quote, &actor)
		if errors.Is(err, sql.ErrNoRows) {
			return eventView{}, false, nil
		}
		if err != nil {
			return eventView{}, false, err
		}
	}
	before, after, hasActor := strings.Cut(format, "%s")
	var e eventView
	switch {
	case hasActor && actor != "":
		e = eventView{Before: before, Actor: actor, After: after, Initials: initials(actor), AvatarBg: template.CSS(avatarColor(actor))}
	case hasActor: // the person's account is gone
		e = eventView{Before: before, Actor: t["c.team"], After: after, Icon: "•"}
	default: // nobody in particular ("We need your reply"): a neutral symbol, not someone's initials
		e = eventView{Before: format, Icon: portalIcons[r.kind]}
		if e.Icon == "" {
			e.Icon = "•"
		}
	}
	switch r.kind {
	case PortalStatus: // waiting, done and reopened say it in the sentence
		e.Old, e.New, _ = strings.Cut(r.detail, laneSep)
		for _, n := range []*string{&e.Old, &e.New} {
			if *n == waitingLane {
				*n = t["c.waitingLane"]
			}
		}
	case PortalReply:
		v.setQuote(&e, quote)
	}
	return e, true, nil
}
