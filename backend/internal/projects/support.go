package projects

// Support boards: customers (companies) get access to the board through the portal, and its
// epics are their tickets. Owners switch it on, choose the "waiting for the customer" lane and
// which customers have access.

import (
	"database/sql"
	"errors"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/planning"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"net/http"
	"strconv"
)

// InvitedHash is the password hash of an invited account that has not chosen a password yet.
const InvitedHash = "!invited"

var errSupportSprints = httpx.NewError(400, "support_no_sprints", "support boards run without sprints")

// ProjectCustomer is a customer with access to a support board, with its accounts (team view).
type ProjectCustomer struct {
	domain.Customer
	Accounts []domain.Contact `json:"accounts"`
}

// CustomerAccounts lists a customer's accounts (not deleted), pending invitations marked.
func CustomerAccounts(q store.Querier, customerID int64) ([]domain.Contact, error) {
	return store.ScanAll(q, func(s store.Scanner) (domain.Contact, error) {
		var c domain.Contact
		err := s.Scan(&c.ID, &c.Name, &c.Email, &c.IsActive, &c.Pending)
		return c, err
	}, `SELECT id, name, email, is_active, password_hash = ? FROM users
		WHERE customer_id = ? AND deleted_at IS NULL ORDER BY name COLLATE NOCASE`, InvitedHash, customerID)
}

// CustomersFor lists the customers with access to project pid, with their accounts.
func CustomersFor(q store.Querier, pid int64) ([]ProjectCustomer, error) {
	out, err := store.ScanAll(q, func(s store.Scanner) (ProjectCustomer, error) {
		var c ProjectCustomer
		err := s.Scan(&c.ID, &c.Name, &c.CreatedAt)
		return c, err
	}, `SELECT c.id, c.name, c.created_at FROM project_customers pc JOIN customers c ON c.id = pc.customer_id
		WHERE pc.project_id = ? ORDER BY c.name COLLATE NOCASE`, pid)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Accounts, err = CustomerAccounts(q, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// requestTypeNames are the names tried for the epic type a new support board gets.
var requestTypeNames = map[string][]string{"de": {"Anfrage", "Kundenanfrage"}, "en": {"Request", "Customer request"}}

// setSupport switches the support board on or off. On: sprints go, and the project gets an epic
// type (customer tickets are epics) unless it has one. Off: customers lose access at once; their
// tickets, replies and accounts stay for switching it on again.
func (svc *Service) setSupport(p *domain.Project, on bool, u *domain.User) error {
	return svc.DB.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE projects SET is_support = ?, use_sprints = CASE WHEN ? THEN 0 ELSE use_sprints END WHERE id = ?`, on, on, p.ID); err != nil {
			return err
		}
		if !on || planning.EpicTypeID(tx, p.ID) != nil {
			return nil
		}
		var pos int
		if err := tx.QueryRow(`SELECT COALESCE(MAX(position), -1) + 1 FROM issue_types WHERE project_id = ?`, p.ID).Scan(&pos); err != nil {
			return err
		}
		names := requestTypeNames["de"]
		if u.Lang == "en" {
			names = requestTypeNames["en"]
		}
		for i := 2; i <= 20; i++ {
			names = append(names, names[0]+" "+strconv.Itoa(i))
		}
		for _, name := range names {
			_, err := tx.Exec(`INSERT INTO issue_types (project_id, name, icon, color, position, is_default, is_epic, created_at) VALUES (?, ?, 'question', 'purple', ?, 0, 1, ?)`,
				p.ID, name, pos, store.Now())
			if !store.IsUniqueErr(err) {
				return err
			}
		}
		return nil
	})
}

// supportBoard loads project {key} for an owner and requires it to be a support board.
func (svc *Service) supportBoard(r *http.Request, u *domain.User) (*domain.Project, error) {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return nil, err
	}
	if !access.CanManage(p.Role) {
		return nil, httpx.ErrForbidden
	}
	if !p.IsSupport {
		return nil, httpx.NewError(400, "not_support_board", "the project is not a support board")
	}
	return p, nil
}

// writeCustomers answers with the board's customers after a change and tells its clients.
func (svc *Service) writeCustomers(w http.ResponseWriter, p *domain.Project, u *domain.User, status int) error {
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	out, err := CustomersFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, status, out)
	return nil
}

// AddCustomer serves POST /api/projects/{key}/customers {customer_id} or {name}: gives an existing
// customer access, or creates one (409 customer_exists when the name is taken) and gives it access.
func (svc *Service) AddCustomer(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.supportBoard(r, u)
	if err != nil {
		return err
	}
	var in struct {
		CustomerID *int64 `json:"customer_id"`
		Name       string `json:"name"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	err = svc.DB.Tx(func(tx *sql.Tx) error {
		id := int64(0)
		if in.CustomerID != nil {
			id = *in.CustomerID
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM customers WHERE id = ?`, id).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return httpx.ErrNotFound
			}
		} else {
			name := textx.CleanName(in.Name)
			if name == "" {
				return httpx.BadRequest("name required")
			}
			if err := textx.TooLong(name, textx.MaxShortText, "name"); err != nil {
				return err
			}
			res, err := tx.Exec(`INSERT INTO customers (name, created_at) VALUES (?, ?)`, name, store.Now())
			if store.IsUniqueErr(err) {
				return httpx.NewError(409, "customer_exists", "a customer with this name exists")
			}
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
		}
		_, err := tx.Exec(`INSERT OR IGNORE INTO project_customers (project_id, customer_id) VALUES (?, ?)`, p.ID, id)
		return err
	})
	if err != nil {
		return err
	}
	return svc.writeCustomers(w, p, u, 200)
}

// RemoveCustomer serves DELETE /api/projects/{key}/customers/{customerId}: the customer's accounts
// lose access to the board at once; its tickets stay (internal until it gets access again).
func (svc *Service) RemoveCustomer(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	cid, err := httpx.PathInt(r, "customerId")
	if err != nil {
		return err
	}
	res, err := svc.DB.Exec(`DELETE FROM project_customers WHERE project_id = ? AND customer_id = ?`, p.ID, cid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	return svc.writeCustomers(w, p, u, 200)
}

// HasCustomerAccess reports whether customer cid may use project pid in the portal: a support
// board the customer has access to.
func HasCustomerAccess(q store.Querier, pid, cid int64) (bool, error) {
	var ok bool
	err := q.QueryRow(`SELECT p.is_support AND EXISTS (SELECT 1 FROM project_customers WHERE project_id = p.id AND customer_id = ?) FROM projects p WHERE p.id = ?`, cid, pid).Scan(&ok)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return ok, err
}
