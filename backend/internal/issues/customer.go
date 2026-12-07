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
	"kanban/internal/realtime"
	"kanban/internal/store"
	"net/http"
	"slices"
	"strings"
)

// CustomerMail queues the e-mails to a customer ticket's contacts (implemented by *notify.Service).
type CustomerMail interface {
	// Opened tells contacts that the team opened (or added them to) a ticket for their company.
	Opened(issueID, actorID int64, userIDs []int64)
	// Replied sends an external comment of the team to the ticket's contacts.
	Replied(issueID, commentID int64)
}

var (
	errCustomerNotEpic    = httpx.NewError(400, "customer_not_epic", "only epics of a support board can be customer tickets")
	errCustomerNoAccess   = httpx.NewError(400, "customer_no_access", "the customer has no access to this board")
	errContactNotCustomer = httpx.NewError(400, "invalid_contact", "contacts must be active accounts of the ticket's customer")
	errNotCustomerTicket  = httpx.NewError(400, "not_customer_ticket", "only customer tickets have replies to the customer")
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
	err := q.QueryRow(`SELECT p.is_support AND COALESCE(t.is_epic, 0) FROM issues i JOIN projects p ON p.id = i.project_id
		LEFT JOIN issue_types t ON t.id = i.type_id WHERE i.id = ?`, s.ID).Scan(&ok)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

// ContactsOf lists the contacts of an issue.
func ContactsOf(q store.Querier, issueID int64) ([]domain.Contact, error) {
	return store.ScanAll(q, func(s store.Scanner) (domain.Contact, error) {
		var c domain.Contact
		err := s.Scan(&c.ID, &c.Name, &c.Email, &c.IsActive)
		return c, err
	}, `SELECT u.id, u.name, u.email, u.is_active FROM issue_contacts c JOIN users u ON u.id = c.user_id
		WHERE c.issue_id = ? AND u.deleted_at IS NULL ORDER BY u.name COLLATE NOCASE`, issueID)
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
			if err := tx.QueryRow(`SELECT p.is_support AND EXISTS (SELECT 1 FROM project_customers WHERE project_id = p.id AND customer_id = ?)
				FROM projects p WHERE p.id = ?`, *customer, s.ProjectID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return errCustomerNoAccess
			}
			// From now on the customer hears about changes of the lane it is in.
			p.set("customer_lane_id", s.LaneID)
			if s.CustomerID == nil {
				p.becameTicket = true
			}
		}
		if err := p.change("customer_id", customer, "customer", CustomerName(tx, s.CustomerID), CustomerName(tx, customer)); err != nil {
			return err
		}
		// Contacts belong to the former customer.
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
	if len(ids) > 0 && customer == nil {
		return errContactNotCustomer
	}
	old, err := store.IDs(tx, `SELECT user_id FROM issue_contacts WHERE issue_id = ?`, s.ID)
	if err != nil {
		return err
	}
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
	return p.record("contacts", "", strings.Join(names, ", "))
}

// customerTicketDone sends what follows a change of the customer fields (after the commit): the
// team watches a new customer ticket, newly added contacts hear about it.
func (svc *Service) customerTicketDone(p *issuePatch, actorID int64) {
	s := p.issue
	if p.becameTicket {
		if err := WatchAll(svc.DB, s.ID, s.ProjectID); err != nil {
			return
		}
	}
	if len(p.newContacts) > 0 && svc.CustomerMail != nil {
		svc.CustomerMail.Opened(s.ID, actorID, p.newContacts)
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
			return errNotCustomerTicket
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
func (svc *Service) NotifyCustomerTicket(issueID, actorID int64, title string) {
	svc.Notifier.Notify(notify.Notification{Kind: "customer_ticket", IssueID: issueID, ActorID: actorID, Detail: title})
}
