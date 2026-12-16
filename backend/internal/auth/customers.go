package auth

// Customers (companies) and their accounts. A customer account (users.customer_id) only reaches
// the customer portal, where it sees its customer's tickets on every board the customer has access
// to. So only someone responsible for all of those boards may add accounts: admins, or the owner
// of every board the customer has access to. Owners create new customers for their board (see
// projects); giving an existing customer access to another board is for admins.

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
	"strconv"
	"strings"
)

// CustomerListItem is a customer in the admin list.
type CustomerListItem struct {
	domain.Customer
	Accounts int      `json:"accounts"`           // active accounts
	Projects []string `json:"projects,omitempty"` // keys of the boards it has access to (admins)
}

// managesCustomer reports whether u may see and add accounts of customer id: admins, and owners
// of every board the customer has access to (at least one).
func (svc *Service) managesCustomer(u *domain.User, id int64) (bool, error) {
	if u.IsAdmin {
		return true, nil
	}
	var boards, owned int
	err := svc.DB.QueryRow(`SELECT COUNT(*), COUNT(m.user_id) FROM project_customers pc
		LEFT JOIN project_members m ON m.project_id = pc.project_id AND m.user_id = ? AND m.role = 'owner'
		WHERE pc.customer_id = ?`, u.ID, id).Scan(&boards, &owned)
	return boards > 0 && owned == boards, err
}

// ListCustomers serves GET /api/customers (admins): every customer with its active accounts and
// the boards it has access to.
func (svc *Service) ListCustomers(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	out, err := store.ScanAll(svc.DB, func(s store.Scanner) (CustomerListItem, error) {
		var c CustomerListItem
		var keys string
		err := s.Scan(&c.ID, &c.Name, &c.CreatedAt, &c.Accounts, &keys)
		if keys != "" {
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

// CreateCustomer serves POST /api/customers {name} (admins).
func (svc *Service) CreateCustomer(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	c, err := projects.InsertCustomer(svc.DB, in.Name, clock.Stamp(svc.Clock))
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

// ListCustomerAccounts serves GET /api/customers/{id}/accounts (see managesCustomer).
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
	ok, err := svc.managesCustomer(u, id)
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

// invitesPerWindow limits the invitations one person sends within the limiter window.
const invitesPerWindow = 30

// inviteAllowed counts one invitation of u.
func (svc *Service) inviteAllowed(u *domain.User) error {
	key := "invite:" + strconv.FormatInt(u.ID, 10)
	if svc.Limiter.Blocked(key, invitesPerWindow) {
		return httpx.NewError(429, "too_many_attempts", "too many invitations, try again later")
	}
	svc.Limiter.Fail(key)
	return nil
}

// Invitation is the answer to an invitation: the link (valid InviteTTL) for the inviter to pass on
// when the e-mail doesn't arrive, and whether an e-mail went out (not without SMTP).
type Invitation struct {
	domain.Contact
	InviteURL string `json:"invite_url"`
	Mailed    bool   `json:"mailed"`
}

// mailInvite e-mails the invitation link to acc if e-mail is set up; it returns the link (for the
// inviter to pass on) and whether it was e-mailed.
func (svc *Service) mailInvite(r *http.Request, u, acc *domain.User, project, token string) (string, bool) {
	link := setPasswordLink(svc.inviteBase(r, u, project), token)
	mailed := svc.AccountMail != nil && svc.Mailer.Configured()
	if mailed {
		svc.AccountMail.Invite(acc, u.Name, acc.CustomerName, link)
	}
	return link, mailed
}

// sendInvite e-mails the invitation link if e-mail is set up and answers it to the inviter.
func (svc *Service) sendInvite(w http.ResponseWriter, r *http.Request, u, acc *domain.User, project, token string, status int) {
	link, mailed := svc.mailInvite(r, u, acc, project, token)
	httpx.WriteJSON(w, status, Invitation{
		Contact:   domain.Contact{ID: acc.ID, Name: acc.Name, Email: acc.Email, IsActive: true, Pending: true},
		InviteURL: link, Mailed: mailed,
	})
}

// InviteAccount serves POST /api/customers/{id}/accounts {email, name, lang, project}: creates a
// customer account without password and e-mails the invitation (link valid 14 days); the inviter
// gets the link too.
func (svc *Service) InviteAccount(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	cid, err := svc.manageableCustomer(r, u)
	if err != nil {
		return err
	}
	if err := svc.inviteAllowed(u); err != nil {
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
	// An address of the team's own single sign-on domain belongs to a colleague: as a customer
	// account it would block their first SSO login. Admins may still decide otherwise.
	if sso := svc.Site.SSO(); !u.IsAdmin && sso.Enabled && len(sso.AllowedDomains) > 0 && svc.emailDomainAllowed(email) {
		return httpx.NewError(409, "email_team_domain", "this address is in the team's single sign-on domain")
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
	svc.sendInvite(w, r, u, acc, in.Project, token, 201)
	return nil
}

// ResendInvite serves POST /api/users/{id}/invite {project}: a new invitation link for an account
// that has not chosen a password yet (the old link stops working), e-mailed and answered like an
// invitation. Team accounts (invited or imported; not single sign-on accounts): admins; customer
// accounts: whoever manages the customer. Accounts with a password get a reset link instead
// (AdminPasswordReset, "Forgot password").
func (svc *Service) ResendInvite(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	acc, err := access.UserByID(svc.DB, id)
	if err != nil {
		return err
	}
	if !acc.IsActive {
		return httpx.ErrNotFound
	}
	if !acc.IsCustomer() {
		if !u.IsAdmin {
			return httpx.ErrNotFound
		}
		if acc.SSO || acc.SSOOnly || !svc.passwordAllowed(acc) {
			return httpx.NewError(409, "password_login_disabled", "the account signs in with single sign-on")
		}
	} else if ok, err := svc.managesCustomer(u, *acc.CustomerID); err != nil {
		return err
	} else if !ok {
		return httpx.ErrNotFound
	}
	if acc.HasPassword {
		return httpx.NewError(409, "account_active", "the account has a password already")
	}
	var in struct {
		Project string `json:"project"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := svc.inviteAllowed(u); err != nil {
		return err
	}
	token, err := svc.issueToken(svc.DB, acc.ID, PurposeInvite, InviteTTL)
	if err != nil {
		return err
	}
	svc.sendInvite(w, r, u, acc, in.Project, token, 200)
	return nil
}
