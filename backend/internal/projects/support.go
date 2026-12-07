package projects

// Support boards: customers (companies) get access to the board through the portal, and its
// epics are their tickets. Owners switch it on, choose the "waiting for the customer" lane and
// which customers have access.

import (
	"database/sql"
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

var (
	errSupportSprints = httpx.NewError(400, "support_no_sprints", "support boards run without sprints")
	errWaitingDone    = httpx.NewError(400, "waiting_lane_done", "the lane waiting for the customer cannot be a done lane")
)

// isWaitingLane reports whether lane id is its project's "waiting for the customer" lane.
func isWaitingLane(q store.Querier, id int64) bool {
	var n int
	_ = q.QueryRow(`SELECT COUNT(*) FROM projects WHERE waiting_lane_id = ?`, id).Scan(&n)
	return n > 0
}

// ProjectCustomer is a customer with access to a support board, with its accounts (team view).
type ProjectCustomer struct {
	domain.Customer
	Accounts []domain.Contact `json:"accounts"`
}

// InsertCustomer creates a customer (409 customer_exists when the name is taken).
func InsertCustomer(q store.Querier, name, now string) (*domain.Customer, error) {
	name = textx.CleanName(name)
	if name == "" {
		return nil, httpx.BadRequest("name required")
	}
	if err := textx.TooLong(name, textx.MaxShortText, "name"); err != nil {
		return nil, err
	}
	res, err := q.Exec(`INSERT INTO customers (name, created_at) VALUES (?, ?)`, name, now)
	if store.IsUniqueErr(err) {
		return nil, httpx.NewError(409, "customer_exists", "a customer with this name exists")
	}
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &domain.Customer{ID: id, Name: name, CreatedAt: now}, nil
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

// CustomersFor lists the customers with access to project pid, with their accounts when
// withAccounts (editors pick contacts; viewers get the names only).
func CustomersFor(q store.Querier, pid int64, withAccounts bool) ([]ProjectCustomer, error) {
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
		out[i].Accounts = []domain.Contact{}
		if !withAccounts {
			continue
		}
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
		return addRequestType(tx, p.ID, u.Lang)
	})
}

// addRequestType gives a support board its epic type for customer tickets, named in lang.
func addRequestType(tx *sql.Tx, pid int64, lang string) error {
	var pos int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position), -1) + 1 FROM issue_types WHERE project_id = ?`, pid).Scan(&pos); err != nil {
		return err
	}
	names := requestTypeNames["de"]
	if lang == "en" {
		names = requestTypeNames["en"]
	}
	for i := 2; i <= 20; i++ {
		names = append(names, names[0]+" "+strconv.Itoa(i))
	}
	// The first free name wins ("Request", "Customer request", "Request 2" …).
	for _, name := range names {
		_, err := tx.Exec(`INSERT INTO issue_types (project_id, name, icon, color, position, is_default, is_epic, created_at) VALUES (?, ?, 'question', 'purple', ?, 0, 1, ?)`,
			pid, name, pos, store.Now())
		if !store.IsUniqueErr(err) {
			return err
		}
	}
	return httpx.NewError(409, "type_exists", "no free name for the customer ticket type; make one type the epic type first")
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
	out, err := CustomersFor(svc.DB, p.ID, true)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, status, out)
	return nil
}

// AddCustomer serves POST /api/projects/{key}/customers {name} or {customer_id}: creates a customer
// with access to the board (409 customer_exists when the name is taken), or, admins only, gives an
// existing customer access. An existing customer's accounts see its tickets on all its boards, so
// an owner must not attach one to their board and then invite accounts into it.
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
	if in.CustomerID != nil && !u.IsAdmin {
		return httpx.NewError(403, "admin_only", "only admins give an existing customer access to another board")
	}
	err = svc.DB.Tx(func(tx *sql.Tx) error {
		var id int64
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
			c, err := InsertCustomer(tx, in.Name, store.Now())
			if err != nil {
				return err
			}
			id = c.ID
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
