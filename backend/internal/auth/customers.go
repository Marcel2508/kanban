package auth

// Customers (companies) and their accounts. A customer account (users.customer_id) only reaches
// the customer portal. Admins manage every customer; owners of a support board create customers
// there (see projects) and invite accounts of the customers that have access to their board.

import (
	"database/sql"
	"errors"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/projects"
	"kanban/internal/store"
	"kanban/internal/textx"
	"net/http"
	"strings"
)

// CustomerListItem is a customer in the admin list.
type CustomerListItem struct {
	domain.Customer
	Accounts int      `json:"accounts"`           // active accounts
	Projects []string `json:"projects,omitempty"` // keys of the boards it has access to (admins)
}

// ownsSupportBoard reports whether u owns a support board (admins: always). customerID > 0
// narrows it to boards that customer has access to.
func (svc *Service) ownsSupportBoard(u *domain.User, customerID int64) (bool, error) {
	if u.IsAdmin {
		return true, nil
	}
	q := `SELECT COUNT(*) FROM projects p JOIN project_members m ON m.project_id = p.id AND m.user_id = ? AND m.role = 'owner' WHERE p.is_support = 1`
	args := []any{u.ID}
	if customerID > 0 {
		q += ` AND p.id IN (SELECT project_id FROM project_customers WHERE customer_id = ?)`
		args = append(args, customerID)
	}
	var n int
	err := svc.DB.QueryRow(q, args...).Scan(&n)
	return n > 0, err
}

// ListCustomers serves GET /api/customers: every customer for admins (with accounts and boards),
// names only for owners of a support board (to give one of them access).
func (svc *Service) ListCustomers(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	ok, err := svc.ownsSupportBoard(u, 0)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.ErrForbidden
	}
	out, err := store.ScanAll(svc.DB, func(s store.Scanner) (CustomerListItem, error) {
		var c CustomerListItem
		var keys string
		err := s.Scan(&c.ID, &c.Name, &c.CreatedAt, &c.Accounts, &keys)
		if keys != "" && u.IsAdmin {
			c.Projects = strings.Split(keys, ",")
		}
		return c, err
	}, `SELECT c.id, c.name, c.created_at,
		(SELECT COUNT(*) FROM users WHERE customer_id = c.id AND deleted_at IS NULL AND is_active = 1),
		COALESCE((SELECT group_concat(p.key) FROM project_customers pc JOIN projects p ON p.id = pc.project_id WHERE pc.customer_id = c.id), '')
		FROM customers c ORDER BY c.name COLLATE NOCASE`)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, out)
	return nil
}

// InsertCustomer creates a customer (409 customer_exists when the name is taken).
func InsertCustomer(q store.Querier, name string, now string) (*domain.Customer, error) {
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

// CreateCustomer serves POST /api/customers {name} (admins).
func (svc *Service) CreateCustomer(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	c, err := InsertCustomer(svc.DB, in.Name, clock.Stamp(svc.Clock))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 201, c)
	return nil
}

// UpdateCustomer serves PATCH /api/customers/{id} {name} (admins).
func (svc *Service) UpdateCustomer(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	name := textx.CleanName(in.Name)
	if name == "" {
		return httpx.BadRequest("name required")
	}
	if err := textx.TooLong(name, textx.MaxShortText, "name"); err != nil {
		return err
	}
	res, err := svc.DB.Exec(`UPDATE customers SET name = ? WHERE id = ?`, name, id)
	if store.IsUniqueErr(err) {
		return httpx.NewError(409, "customer_exists", "a customer with this name exists")
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	httpx.WriteJSON(w, 200, domain.Customer{ID: id, Name: name})
	return nil
}

// customerName returns the name of customer id, or httpx.ErrNotFound.
func (svc *Service) customerName(id int64) (string, error) {
	var name string
	err := svc.DB.QueryRow(`SELECT name FROM customers WHERE id = ?`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", httpx.ErrNotFound
	}
	return name, err
}

// ListCustomerAccounts serves GET /api/customers/{id}/accounts (admins and owners of a support
// board the customer has access to).
func (svc *Service) ListCustomerAccounts(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := svc.manageableCustomer(r, u)
	if err != nil {
		return err
	}
	out, err := projects.CustomerAccounts(svc.DB, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, out)
	return nil
}

// manageableCustomer resolves {id} to a customer u may manage accounts of.
func (svc *Service) manageableCustomer(r *http.Request, u *domain.User) (int64, error) {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return 0, err
	}
	if _, err := svc.customerName(id); err != nil {
		return 0, err
	}
	ok, err := svc.ownsSupportBoard(u, id)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, httpx.ErrNotFound
	}
	return id, nil
}

// inviteBase is the address invitation links use: the board's (project=KEY, one the inviter may
// see), else the address of the request.
func (svc *Service) inviteBase(r *http.Request, u *domain.User, projectKey string) string {
	if projectKey != "" {
		if p, err := svc.Auth.Project(u, projectKey); err == nil {
			return svc.Site.ProjectURL(p.BaseURL)
		}
	}
	return svc.Site.RequestURL(r)
}

// InviteAccount serves POST /api/customers/{id}/accounts {email, name, lang, project}: creates a
// customer account without password and e-mails the invitation (link valid 14 days).
func (svc *Service) InviteAccount(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	cid, err := svc.manageableCustomer(r, u)
	if err != nil {
		return err
	}
	var in struct {
		Email   string `json:"email"`
		Name    string `json:"name"`
		Lang    string `json:"lang"`
		Project string `json:"project"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	email := strings.TrimSpace(in.Email)
	name := textx.CleanName(in.Name)
	if !textx.ValidEmail(email) {
		return httpx.BadRequest("invalid email")
	}
	if name == "" {
		return httpx.BadRequest("name required")
	}
	if in.Lang != "en" {
		in.Lang = "de"
	}
	var token string
	var uid int64
	err = svc.DB.Tx(func(tx *sql.Tx) error {
		var customer sql.NullInt64
		err := tx.QueryRow(`SELECT customer_id FROM users WHERE email = ? AND deleted_at IS NULL`, email).Scan(&customer)
		switch {
		case err == nil && !customer.Valid:
			return httpx.NewError(409, "email_is_team", "this e-mail address belongs to a team account")
		case err == nil:
			return httpx.NewError(409, "user_exists", "this e-mail address already has an account")
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		username, err := uniqueUsername(tx, oidcIdentity{email: email})
		if err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO users (email, username, name, password_hash, lang, customer_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			email, username, name, invitedHash, in.Lang, cid, clock.Stamp(svc.Clock))
		if store.IsUniqueErr(err) {
			return httpx.NewError(409, "user_exists", "this e-mail address already has an account")
		}
		if err != nil {
			return err
		}
		uid, _ = res.LastInsertId()
		token, err = svc.issueToken(tx, uid, PurposeInvite, InviteTTL)
		return err
	})
	if err != nil {
		return err
	}
	acc, err := access.UserByID(svc.DB, uid)
	if err != nil {
		return err
	}
	if svc.AccountMail != nil {
		svc.AccountMail.Invite(acc, u.Name, acc.CustomerName, setPasswordLink(svc.inviteBase(r, u, in.Project), token))
	}
	httpx.WriteJSON(w, 201, domain.Contact{ID: acc.ID, Name: acc.Name, Email: acc.Email, IsActive: true, Pending: true})
	return nil
}

// ResendInvite serves POST /api/users/{id}/invite {project}: a new invitation link for a customer
// account (the old one stops working). For accounts with a password it is a reset link.
func (svc *Service) ResendInvite(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	acc, err := access.UserByID(svc.DB, id)
	if err != nil {
		return err
	}
	if !acc.IsCustomer() || !acc.IsActive {
		return httpx.ErrNotFound
	}
	ok, err := svc.ownsSupportBoard(u, *acc.CustomerID)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.ErrNotFound
	}
	var in struct {
		Project string `json:"project"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	purpose, ttl := PurposeReset, InviteTTL
	if !acc.HasPassword {
		purpose = PurposeInvite
	}
	token, err := svc.issueToken(svc.DB, acc.ID, purpose, ttl)
	if err != nil {
		return err
	}
	if svc.AccountMail != nil {
		link := setPasswordLink(svc.inviteBase(r, u, in.Project), token)
		if purpose == PurposeInvite {
			svc.AccountMail.Invite(acc, u.Name, acc.CustomerName, link)
		} else {
			svc.AccountMail.PasswordReset(acc, link)
		}
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}
