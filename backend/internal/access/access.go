// Package access answers "who is this user and what may they do in a project?". It owns the
// user/project row scanning shared by all features and the project role rules:
//
//	owner  – manage settings, lanes, members (and everything a member can do)
//	member – create and edit issues, comments, sprints, versions
//	viewer – read only
//
// Admins are owners of every project. Users without a role don't see a project at all
// (lookups answer 404, not 403, so project keys can't be probed).
package access

import (
	"database/sql"
	"errors"
	"strings"

	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/store"
)

// Project roles.
const (
	RoleOwner  = "owner"
	RoleMember = "member"
	RoleViewer = "viewer"
)

// ValidRole reports whether r is a known project role.
func ValidRole(r string) bool { return r == RoleOwner || r == RoleMember || r == RoleViewer }

// CanEdit reports whether role may change issues and planning data.
func CanEdit(role string) bool { return role == RoleOwner || role == RoleMember }

// CanManage reports whether role may change project settings, lanes and members.
func CanManage(role string) bool { return role == RoleOwner }

// Authorizer resolves a user's role in a project. Feature services depend on this interface;
// Checker implements it against the database.
type Authorizer interface {
	// Role returns the user's role in the project, or "" when the user has no access
	// (or the project doesn't exist). Admins are owners everywhere.
	Role(u *domain.User, projectID int64) (string, error)
	// Project loads a project by key with the user's role set, or httpx.ErrNotFound when
	// the project doesn't exist or isn't visible to the user.
	Project(u *domain.User, key string) (*domain.Project, error)
}

// Checker is the database-backed Authorizer.
type Checker struct{ DB store.Querier }

// Role implements Authorizer.
func (c Checker) Role(u *domain.User, pid int64) (string, error) {
	var role sql.NullString
	err := c.DB.QueryRow(`SELECT (SELECT role FROM project_members WHERE project_id = p.id AND user_id = ?) FROM projects p WHERE p.id = ?`, u.ID, pid).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if u.IsCustomer() {
		// External accounts reach projects only through the portal, never with a team role.
		return "", nil
	}
	if u.IsAdmin {
		return RoleOwner, nil
	}
	return role.String, nil
}

// Project implements Authorizer.
func (c Checker) Project(u *domain.User, key string) (*domain.Project, error) {
	p, err := ScanProject(c.DB.QueryRow(`SELECT `+ProjectCols+` FROM projects p WHERE p.key = ?`, strings.ToUpper(key)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	role, err := c.Role(u, p.ID)
	if err != nil {
		return nil, err
	}
	if role == "" {
		return nil, httpx.ErrNotFound
	}
	p.Role = role
	return p, nil
}

// ---------- users ----------

// UserCols is the column list ScanUser expects (users table, unaliased).
const UserCols = `id, email, username, name, is_admin, is_active, lang, default_project_id, notify_email, created_at, (oidc_subject IS NOT NULL), (substr(password_hash, 1, 1) != '!'), done_days,
	customer_id, COALESCE((SELECT c.name FROM customers c WHERE c.id = users.customer_id), ''), must_change_password,
	(password_hash = '!invited' AND oidc_subject IS NULL), (password_hash = '!sso')`

// ScanUser scans one row selected with UserCols.
func ScanUser(row interface{ Scan(...any) error }) (*domain.User, error) {
	var u domain.User
	var def, customer sql.NullInt64
	if err := row.Scan(&u.ID, &u.Email, &u.Username, &u.Name, &u.IsAdmin, &u.IsActive, &u.Lang, &def, &u.NotifyEmail, &u.CreatedAt, &u.SSO, &u.HasPassword, &u.DoneDays,
		&customer, &u.CustomerName, &u.MustChangePassword, &u.Invited, &u.SSOOnly); err != nil {
		return nil, err
	}
	u.DefaultProjectID = store.NullInt(def)
	u.CustomerID = store.NullInt(customer)
	return &u, nil
}

// UserByID loads a user; unknown ids answer httpx.ErrNotFound.
func UserByID(q store.Querier, id int64) (*domain.User, error) {
	u, err := ScanUser(q.QueryRow(`SELECT `+UserCols+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	return u, err
}

// UserName returns a user's display name, or "" for nil/unknown ids.
func UserName(q store.Querier, id *int64) string {
	return store.ScalarString(q, `SELECT name FROM users WHERE id = ?`, id)
}

// ---------- projects ----------

// ProjectCols is the column list ScanProject expects (projects table aliased as p).
const ProjectCols = `p.id, p.key, p.name, p.description, p.use_sprints, p.estimation, p.base_url, p.is_support, p.waiting_lane_id, p.created_at`

// ScanProject scans one row selected with ProjectCols, followed by optional extra columns.
func ScanProject(row interface{ Scan(...any) error }, extra ...any) (*domain.Project, error) {
	var p domain.Project
	var waiting sql.NullInt64
	dest := append([]any{&p.ID, &p.Key, &p.Name, &p.Description, &p.UseSprints, &p.Estimation, &p.BaseURL, &p.IsSupport, &waiting, &p.CreatedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	p.WaitingLaneID = store.NullInt(waiting)
	return &p, nil
}

// VisibleProjects lists the projects a user can see (all for admins), with their role,
// ordered by name.
func VisibleProjects(q store.Querier, u *domain.User) ([]*domain.Project, error) {
	var rows *sql.Rows
	var err error
	if u.IsCustomer() {
		return []*domain.Project{}, nil
	}
	if u.IsAdmin {
		rows, err = q.Query(`SELECT ` + ProjectCols + `, 'owner' FROM projects p ORDER BY p.name COLLATE NOCASE`)
	} else {
		rows, err = q.Query(`SELECT `+ProjectCols+`, m.role FROM projects p JOIN project_members m ON m.project_id = p.id AND m.user_id = ? ORDER BY p.name COLLATE NOCASE`, u.ID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Project{}
	for rows.Next() {
		var role string
		p, err := ScanProject(rows, &role)
		if err != nil {
			return nil, err
		}
		p.Role = role
		out = append(out, p)
	}
	return out, rows.Err()
}
