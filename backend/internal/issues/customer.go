package issues

// Customer tickets: on a support board an epic can belong to a customer (company). Its accounts
// see it in the portal; its contacts (the accounts that opened it, replied or were picked by the
// team) get its e-mails. Comments are internal notes unless written as a reply to the customer
// (external); attachments are shown in the portal when marked external.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/notify"
	"kanban/internal/planning"
	"kanban/internal/projects"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// CustomerMail queues the e-mails to a customer ticket's contacts (implemented by *notify.Service).
type CustomerMail interface {
	// Opened tells contacts that the team opened a ticket for their company.
	Opened(issueID, actorID int64, userIDs []int64)
	// Added tells customer accounts that the team made them contacts of a ticket.
	Added(issueID, actorID int64, userIDs []int64)
	// Replied sends an external comment of the team to the ticket's contacts.
	Replied(issueID, commentID int64)
}

var (
	errCustomerNotEpic    = httpx.NewError(400, "customer_not_epic", "only epics of a support board can be customer tickets")
	errCustomerNoAccess   = httpx.NewError(400, "customer_no_access", "the customer has no access to this board")
	errContactNotCustomer = httpx.NewError(400, "invalid_contact", "contacts must be active accounts of the ticket's customer")
	// ErrNotCustomerTicket: the issue is no customer ticket (for replies to the customer, the preview).
	ErrNotCustomerTicket = httpx.NewError(400, "not_customer_ticket", "not a customer ticket")
	errCustomerHistory   = httpx.NewError(409, "customer_has_history", "the ticket holds the conversation with another customer; open a new ticket for this one")
)

// CustomerName returns the name of customer id ("" for nil or unknown ids).
func CustomerName(q store.Querier, id *int64) string {
	return store.ScalarString(q, `SELECT name FROM customers WHERE id = ?`, id)
}

// IsCustomerTicket reports whether issue s is a customer ticket: an epic with a customer, on a
// support board. A customer id on anything else (left over) means nothing.
func IsCustomerTicket(q store.Querier, s *domain.IssueSummary) (bool, error) {
	if s.CustomerID == nil {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(`SELECT `+access.CustomerTicketSQL+` FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, s.ID).Scan(&ok)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

// ContactsOf lists the contacts of an issue.
func ContactsOf(q store.Querier, issueID int64) ([]domain.Contact, error) {
	return store.ScanAll(q, func(s store.Scanner) (domain.Contact, error) {
		var c domain.Contact
		err := s.Scan(&c.ID, &c.Name, &c.Email, &c.IsActive, &c.Pending)
		return c, err
	}, `SELECT u.id, u.name, u.email, u.is_active, u.password_hash = '`+projects.InvitedHash+`' FROM issue_contacts c JOIN users u ON u.id = c.user_id
		WHERE c.issue_id = ? AND u.deleted_at IS NULL ORDER BY u.name COLLATE NOCASE`, issueID)
}

// attachmentLink finds attachment links in Markdown (/api/attachments/12, …/12?inline=1).
var attachmentLink = regexp.MustCompile(`/api/attachments/(\d+)\b`)

// linkedFiles returns the attachment ids text links.
func linkedFiles(text string) map[string]bool {
	ids := map[string]bool{}
	for _, m := range attachmentLink.FindAllStringSubmatch(text, -1) {
		ids[m[1]] = true
	}
	return ids
}

// customerLinks returns the attachment ids the customer side of issueID mentioned: in its replies
// and, withDescription, in a description a customer account wrote (the ticket was opened in the
// portal). Ids are sequential and easy to guess, so text a customer writes must never share a file.
func customerLinks(q store.Querier, issueID int64, withDescription bool) (map[string]bool, error) {
	texts, err := store.ScanAll(q, func(s store.Scanner) (string, error) {
		var t string
		err := s.Scan(&t)
		return t, err
	}, `SELECT c.body FROM comments c LEFT JOIN users u ON u.id = c.user_id
		WHERE c.issue_id = ? AND (c.from_customer = 1 OR u.customer_id IS NOT NULL)
		UNION ALL SELECT i.description FROM issues i JOIN users u ON u.id = i.reporter_id
		WHERE i.id = ? AND ? AND u.customer_id IS NOT NULL`, issueID, issueID, withDescription)
	if err != nil {
		return nil, err
	}
	return linkedFiles(strings.Join(texts, "\n")), nil
}

// shareFiles makes attachments ids of issue issueID visible to the customer, except those in skip.
func shareFiles(q store.Querier, issueID int64, ids, skip map[string]bool) error {
	for id := range ids {
		if skip[id] {
			continue
		}
		if _, err := q.Exec(`UPDATE attachments SET external = 1 WHERE id = ? AND issue_id = ?`, id, issueID); err != nil {
			return err
		}
	}
	return nil
}

// ShareReplyFiles shares the files of issue issueID that a reply of the team links (a pasted
// screenshot), except files the customer side mentioned itself.
func ShareReplyFiles(q store.Querier, issueID int64, body string) error {
	skip, err := customerLinks(q, issueID, true)
	if err != nil {
		return err
	}
	return shareFiles(q, issueID, linkedFiles(body), skip)
}

// ShareDescriptionFiles shares the files a team edit of a customer ticket's description added
// (linked in after, not in before), except files the customer side mentioned in its replies.
func ShareDescriptionFiles(q store.Querier, issueID int64, after, before string) error {
	ids := linkedFiles(after)
	for id := range linkedFiles(before) {
		delete(ids, id)
	}
	skip, err := customerLinks(q, issueID, false)
	if err != nil {
		return err
	}
	return shareFiles(q, issueID, ids, skip)
}

// isCustomerTicketID is IsCustomerTicket by id (e.g. inside an update's transaction).
func isCustomerTicketID(q store.Querier, id int64) (bool, error) {
	var ok bool
	err := q.QueryRow(`SELECT `+access.CustomerTicketSQL+` FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, id).Scan(&ok)
	return ok, err
}

// AddContact makes customer account userID a contact of the issue.
func AddContact(q store.Querier, issueID, userID int64) error {
	_, err := q.Exec(`INSERT OR IGNORE INTO issue_contacts (issue_id, user_id) VALUES (?, ?)`, issueID, userID)
	return err
}

// WatchAll makes every team member of the issue's project a watcher (new customer tickets).
func WatchAll(q store.Querier, issueID, projectID int64) error {
	_, err := q.Exec(`INSERT OR IGNORE INTO watchers (issue_id, user_id) SELECT ?, m.user_id FROM project_members m
		JOIN users u ON u.id = m.user_id WHERE m.project_id = ? AND u.customer_id IS NULL AND u.is_active = 1`, issueID, projectID)
	return err
}

// applyCustomer handles customer_id and contact_ids of an update (after the type is known). An issue
// that stops being an epic stops being a customer ticket.
func (p *issuePatch) applyCustomer(raw map[string]json.RawMessage, newType *int64) error {
	s, tx := p.issue, p.tx
	epic, err := planning.IsEpicType(tx, newType)
	if err != nil {
		return err
	}
	customer := s.CustomerID
	if v, ok := raw["customer_id"]; ok {
		if customer, err = httpx.NullableInt(v); err != nil {
			return err
		}
	}
	if !epic && customer != nil {
		if _, sent := raw["customer_id"]; sent {
			return errCustomerNotEpic
		}
		customer = nil // the type change takes the ticket away from its customer
	}
	if !eqPtr(customer, s.CustomerID) {
		if customer != nil {
			var ok bool
			var conversation sql.NullInt64
			if err := tx.QueryRow(`SELECT p.is_support AND EXISTS (SELECT 1 FROM project_customers WHERE project_id = p.id AND customer_id = ?),
				i.conversation_customer_id FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, *customer, s.ID).Scan(&ok, &conversation); err != nil {
				return err
			}
			if !ok {
				return errCustomerNoAccess
			}
			// Replies and shared files were for one customer: they never move to another one.
			if conversation.Int64 != *customer {
				// a ticket a customer opened is that customer's too (its text and author's name)
				var shared bool
				if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM comments WHERE issue_id = ? AND visibility = 'external')
					OR EXISTS (SELECT 1 FROM attachments WHERE issue_id = ? AND external = 1)
					OR EXISTS (SELECT 1 FROM issues i JOIN users u ON u.id = i.reporter_id WHERE i.id = ? AND u.customer_id IS NOT NULL AND u.customer_id != ?)`,
					s.ID, s.ID, s.ID, *customer).Scan(&shared); err != nil {
					return err
				}
				if shared {
					return errCustomerHistory
				}
			}
			p.set("conversation_customer_id", *customer)
			// From now on the customer hears about changes of the lane the ticket ends up in.
			lane := s.LaneID
			if v, ok := raw["lane_id"]; ok {
				_ = json.Unmarshal(v, &lane) // validated by applyLane
			}
			p.set("customer_lane_id", lane)
			var done bool
			if err := tx.QueryRow(`SELECT is_done FROM lanes WHERE id = ?`, lane).Scan(&done); err != nil {
				return err
			}
			p.set("customer_done", done)
			if s.CustomerID == nil {
				p.becameTicket = true
			}
		}
		if err := p.change("customer_id", customer, "customer", CustomerName(tx, s.CustomerID), CustomerName(tx, customer)); err != nil {
			return err
		}
		// Contacts belong to the former customer.
		if names := contactNames(tx, s.ID); names != "" {
			if err := p.record("contacts", names, ""); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`DELETE FROM issue_contacts WHERE issue_id = ?`, s.ID); err != nil {
			return err
		}
	}
	v, ok := raw["contact_ids"]
	if !ok {
		return nil
	}
	var ids []int64
	if err := json.Unmarshal(v, &ids); err != nil {
		return httpx.BadRequest("contact_ids must be a list of ids")
	}
	ids = uniqueIDs(ids)
	if len(ids) > 0 && customer == nil {
		return errContactNotCustomer
	}
	old, err := store.IDs(tx, `SELECT user_id FROM issue_contacts WHERE issue_id = ?`, s.ID)
	if err != nil {
		return err
	}
	if sameIDs(old, ids) {
		return nil
	}
	oldNames := contactNames(tx, s.ID)
	if _, err := tx.Exec(`DELETE FROM issue_contacts WHERE issue_id = ?`, s.ID); err != nil {
		return err
	}
	var names []string
	for _, id := range ids {
		var name string
		err := tx.QueryRow(`SELECT name FROM users WHERE id = ? AND customer_id = ? AND is_active = 1 AND deleted_at IS NULL`, id, *customer).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return errContactNotCustomer
		}
		if err != nil {
			return err
		}
		if err := AddContact(tx, s.ID, id); err != nil {
			return err
		}
		names = append(names, name)
		if !slices.Contains(old, id) {
			p.newContacts = append(p.newContacts, id)
		}
	}
	p.touched = true
	return p.record("contacts", oldNames, strings.Join(names, ", "))
}

// uniqueIDs drops repeated ids, keeping the first of each.
func uniqueIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := ids[:0:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// sameIDs reports whether a and b hold the same ids (order and duplicates ignored).
func sameIDs(a, b []int64) bool {
	in := map[int64]bool{}
	for _, x := range a {
		in[x] = true
	}
	seen := map[int64]bool{}
	for _, x := range b {
		if !in[x] {
			return false
		}
		seen[x] = true
	}
	return len(seen) == len(in)
}

// contactNames lists the names of an issue's contacts for the history.
func contactNames(q store.Querier, issueID int64) string {
	names, _ := store.ScanAll(q, func(s store.Scanner) (string, error) {
		var n string
		err := s.Scan(&n)
		return n, err
	}, `SELECT u.name FROM issue_contacts c JOIN users u ON u.id = c.user_id WHERE c.issue_id = ? ORDER BY u.name COLLATE NOCASE`, issueID)
	return strings.Join(names, ", ")
}

// shareDescriptionFiles shares the files the team links in a customer ticket's description: those
// this update added, or, when a ticket the team wrote becomes a customer ticket, all of them.
func (p *issuePatch) shareDescriptionFiles(raw map[string]json.RawMessage, before string) error {
	_, edited := raw["description"]
	if !edited && !p.becameTicket {
		return nil
	}
	if ok, err := isCustomerTicketID(p.tx, p.issue.ID); err != nil || !ok {
		return err
	}
	after := store.ScalarString(p.tx, `SELECT description FROM issues WHERE id = ?`, &p.issue.ID)
	if !edited { // became a ticket: only a description the team wrote
		var byCustomer bool
		if err := p.tx.QueryRow(`SELECT COALESCE((SELECT customer_id IS NOT NULL FROM users WHERE id = ?), 0)`, p.issue.ReporterID).Scan(&byCustomer); err != nil || byCustomer {
			return err
		}
		before = ""
	}
	return ShareDescriptionFiles(p.tx, p.issue.ID, after, before)
}

// startTicket gives an epic that just became a customer ticket today as its start date, the day
// the request came in: only if it has none (nor "from the previous release"), and not after its target date.
func (p *issuePatch) startTicket(now time.Time) error {
	if !p.becameTicket {
		return nil
	}
	today := now.Format("2006-01-02")
	res, err := p.tx.Exec(`UPDATE issues SET start_date = ? WHERE id = ? AND start_date IS NULL AND start_after_release = 0 AND (target_date IS NULL OR target_date >= ?)`,
		today, p.issue.ID, today)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return p.record("start_date", "", today)
	}
	return nil
}

// customerTicketDone sends what follows a change of the customer fields (after the commit): the
// team watches a new customer ticket, newly added contacts hear about it.
func (svc *Service) customerTicketDone(p *issuePatch, actorID int64) {
	s := p.issue
	if p.becameTicket {
		if err := WatchAll(svc.DB, s.ID, s.ProjectID); err != nil {
			log.Printf("watch customer ticket %d: %v", s.ID, err)
		}
	}
	if len(p.newContacts) == 0 || svc.CustomerMail == nil {
		return
	}
	if p.becameTicket {
		svc.CustomerMail.Opened(s.ID, actorID, p.newContacts)
	} else {
		svc.CustomerMail.Added(s.ID, actorID, p.newContacts)
	}
}

// SetAttachmentExternal serves PATCH /api/attachments/{id} {external}: shows an attachment of a
// customer ticket in the portal or hides it again (editors).
func (svc *Service) SetAttachmentExternal(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	at, _, s, role, err := svc.attachmentForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	var in struct {
		External *bool `json:"external"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.External == nil {
		return httpx.BadRequest("external required")
	}
	if *in.External {
		if ok, err := IsCustomerTicket(svc.DB, s); err != nil {
			return err
		} else if !ok {
			return ErrNotCustomerTicket
		}
	}
	if _, err := svc.DB.Exec(`UPDATE attachments SET external = ? WHERE id = ?`, *in.External, id); err != nil {
		return err
	}
	action := "attachment_internal"
	if *in.External {
		action = "attachment_external"
	}
	_ = AddActivity(svc.DB, s.ID, u.ID, action, "", "", at.Filename)
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
	at.External = *in.External
	httpx.WriteJSON(w, 200, at)
	return nil
}

// NotifyComment tells the watchers about a comment (the portal: a customer's reply).
func (svc *Service) NotifyComment(issueID, actorID int64, body string) {
	svc.Notifier.Notify(notify.Notification{Kind: "comment", IssueID: issueID, ActorID: actorID, Detail: body})
}

// NotifyStatus tells the watchers that the issue moved from the lane oldName to lane (the portal:
// a customer closed the ticket).
func (svc *Service) NotifyStatus(issueID, actorID int64, oldName string, lane int64) {
	svc.Notifier.Notify(notify.Notification{Kind: "status", IssueID: issueID, ActorID: actorID, Detail: oldName + " → " + LaneName(svc.DB, lane)})
}

// LaneName returns the name of lane id ("" when unknown).
func LaneName(q store.Querier, id int64) string {
	return store.ScalarString(q, `SELECT name FROM lanes WHERE id = ?`, &id)
}

// NotifyCustomerTicket tells the team about a ticket a customer opened (all of them watch it).
func (svc *Service) NotifyCustomerTicket(issueID, actorID int64) {
	svc.Notifier.Notify(notify.Notification{Kind: "customer_ticket", IssueID: issueID, ActorID: actorID})
}
