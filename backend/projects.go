package main

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

type Project struct {
	ID          int64  `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	UseSprints  bool   `json:"use_sprints"`
	Estimation  string `json:"estimation"` // points | hours | none
	CreatedAt   string `json:"created_at"`
	Role        string `json:"role"`
}

type Lane struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
	Position  int    `json:"position"`
	IsDone    bool   `json:"is_done"`
	WipLimit  int    `json:"wip_limit"`
}

type Member struct {
	UserID   int64  `json:"user_id"`
	Role     string `json:"role"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Email    string `json:"email"`
	IsActive bool   `json:"is_active"`
}

const projectCols = `p.id, p.key, p.name, p.description, p.use_sprints, p.estimation, p.created_at`

var estimationModes = map[string]bool{"points": true, "hours": true, "none": true}

func scanProject(row interface{ Scan(...any) error }, extra ...any) (*Project, error) {
	var p Project
	dest := append([]any{&p.ID, &p.Key, &p.Name, &p.Description, &p.UseSprints, &p.Estimation, &p.CreatedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	return &p, nil
}

func validRole(r string) bool    { return r == "owner" || r == "member" || r == "viewer" }
func canEdit(role string) bool   { return role == "owner" || role == "member" }
func canManage(role string) bool { return role == "owner" }

// roleForProjectID returns "" when the user has no access. Admins are owners everywhere.
func (a *App) roleForProjectID(u *User, pid int64) (string, error) {
	var role sql.NullString
	err := a.db.QueryRow(`SELECT (SELECT role FROM project_members WHERE project_id = p.id AND user_id = ?) FROM projects p WHERE p.id = ?`, u.ID, pid).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if u.IsAdmin {
		return "owner", nil
	}
	return role.String, nil
}

// projectForUser loads a project by key and fails with 404 when not visible.
func (a *App) projectForUser(u *User, key string) (*Project, error) {
	p, err := scanProject(a.db.QueryRow(`SELECT `+projectCols+`, COALESCE((SELECT role FROM project_members WHERE project_id = p.id AND user_id = ?), '') FROM projects p WHERE p.key = ?`, u.ID, strings.ToUpper(key)), new(string))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	role, err := a.roleForProjectID(u, p.ID)
	if err != nil {
		return nil, err
	}
	if role == "" {
		return nil, errNotFound
	}
	p.Role = role
	return p, nil
}

func (a *App) visibleProjects(u *User) ([]*Project, error) {
	var rows *sql.Rows
	var err error
	if u.IsAdmin {
		rows, err = a.db.Query(`SELECT ` + projectCols + `, 'owner' FROM projects p ORDER BY p.name COLLATE NOCASE`)
	} else {
		rows, err = a.db.Query(`SELECT `+projectCols+`, m.role FROM projects p JOIN project_members m ON m.project_id = p.id AND m.user_id = ? ORDER BY p.name COLLATE NOCASE`, u.ID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Project{}
	for rows.Next() {
		var role string
		p, err := scanProject(rows, &role)
		if err != nil {
			return nil, err
		}
		p.Role = role
		out = append(out, p)
	}
	return out, rows.Err()
}

func (a *App) listProjects(w http.ResponseWriter, r *http.Request, u *User) error {
	ps, err := a.visibleProjects(u)
	if err != nil {
		return err
	}
	writeJSON(w, 200, ps)
	return nil
}

var projectKeyRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

type projectInput struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	UseSprints  bool   `json:"use_sprints"`
}

func (a *App) insertProject(tx *sql.Tx, in projectInput, ownerID int64, lang string) (int64, error) {
	in.Key = strings.ToUpper(strings.TrimSpace(in.Key))
	in.Name = cleanName(in.Name)
	if err := tooLong(in.Name, maxShortText, "name"); err != nil {
		return 0, err
	}
	if err := tooLong(in.Description, maxMediumText, "description"); err != nil {
		return 0, err
	}
	if !projectKeyRe.MatchString(in.Key) {
		return 0, errStatus(400, "invalid_key", "project key must be 2-10 uppercase letters/digits starting with a letter")
	}
	if in.Name == "" {
		return 0, badRequest("name required")
	}
	res, err := tx.Exec(`INSERT INTO projects (key, name, description, use_sprints, created_at) VALUES (?, ?, ?, ?, ?)`,
		in.Key, in.Name, strings.TrimSpace(in.Description), in.UseSprints, nowStr())
	if isUniqueErr(err) {
		return 0, errStatus(409, "key_exists", "project key already exists")
	}
	if err != nil {
		return 0, err
	}
	pid, _ := res.LastInsertId()
	lanes := []string{"Zu erledigen", "In Arbeit", "Review", "Erledigt"}
	if lang == "en" {
		lanes = []string{"To Do", "In Progress", "Review", "Done"}
	}
	for i, name := range lanes {
		if _, err := tx.Exec(`INSERT INTO lanes (project_id, name, position, is_done) VALUES (?, ?, ?, ?)`, pid, name, i, i == len(lanes)-1); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO project_members (project_id, user_id, role) VALUES (?, ?, 'owner')`, pid, ownerID); err != nil {
		return 0, err
	}
	return pid, nil
}

func (a *App) createProject(w http.ResponseWriter, r *http.Request, u *User) error {
	var in projectInput
	if err := decode(r, &in); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := a.insertProject(tx, in, u.ID, u.Lang); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	p, err := a.projectForUser(u, strings.ToUpper(strings.TrimSpace(in.Key)))
	if err != nil {
		return err
	}
	writeJSON(w, 201, p)
	return nil
}

func (a *App) lanesFor(q querier, pid int64) ([]Lane, error) {
	rows, err := q.Query(`SELECT id, project_id, name, position, is_done, wip_limit FROM lanes WHERE project_id = ? ORDER BY position, id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Lane{}
	for rows.Next() {
		var l Lane
		if err := rows.Scan(&l.ID, &l.ProjectID, &l.Name, &l.Position, &l.IsDone, &l.WipLimit); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (a *App) membersFor(pid int64) ([]Member, error) {
	rows, err := a.db.Query(`SELECT u.id, m.role, u.name, u.username, u.email, u.is_active FROM project_members m JOIN users u ON u.id = m.user_id WHERE m.project_id = ? ORDER BY u.name COLLATE NOCASE`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.Role, &m.Name, &m.Username, &m.Email, &m.IsActive); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (a *App) getProject(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	lanes, err := a.lanesFor(a.db, p.ID)
	if err != nil {
		return err
	}
	members, err := a.membersFor(p.ID)
	if err != nil {
		return err
	}
	sprints, err := a.sprintsFor(p.ID)
	if err != nil {
		return err
	}
	versions, err := a.versionsFor(p.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"project": p, "lanes": lanes, "members": members, "sprints": sprints, "versions": versions})
	return nil
}

func (a *App) updateProject(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canManage(p.Role) {
		return errForbidden
	}
	var in struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		UseSprints  *bool   `json:"use_sprints"`
		Estimation  *string `json:"estimation"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		n := cleanName(*in.Name)
		if n == "" {
			return badRequest("name required")
		}
		if err := tooLong(n, maxShortText, "name"); err != nil {
			return err
		}
		if _, err := a.db.Exec(`UPDATE projects SET name = ? WHERE id = ?`, n, p.ID); err != nil {
			return err
		}
	}
	if in.Description != nil {
		if err := tooLong(*in.Description, maxMediumText, "description"); err != nil {
			return err
		}
		if _, err := a.db.Exec(`UPDATE projects SET description = ? WHERE id = ?`, strings.TrimSpace(*in.Description), p.ID); err != nil {
			return err
		}
	}
	if in.UseSprints != nil {
		if _, err := a.db.Exec(`UPDATE projects SET use_sprints = ? WHERE id = ?`, *in.UseSprints, p.ID); err != nil {
			return err
		}
	}
	if in.Estimation != nil {
		if !estimationModes[*in.Estimation] {
			return badRequest("estimation must be points, hours or none")
		}
		if _, err := a.db.Exec(`UPDATE projects SET estimation = ? WHERE id = ?`, *in.Estimation, p.ID); err != nil {
			return err
		}
	}
	a.hub.publish(p.ID, Event{Type: "project", ActorID: u.ID})
	np, err := a.projectForUser(u, p.Key)
	if err != nil {
		return err
	}
	writeJSON(w, 200, np)
	return nil
}

func (a *App) deleteProject(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	ids, err := a.attachmentFilesForProject(p.ID)
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`DELETE FROM projects WHERE id = ?`, p.ID); err != nil {
		return err
	}
	a.removeAttachmentFiles(ids)
	a.hub.publish(p.ID, Event{Type: "project_deleted", ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---------- lanes ----------

func (a *App) laneForUser(u *User, id int64) (*Lane, string, error) {
	var l Lane
	err := a.db.QueryRow(`SELECT id, project_id, name, position, is_done, wip_limit FROM lanes WHERE id = ?`, id).
		Scan(&l.ID, &l.ProjectID, &l.Name, &l.Position, &l.IsDone, &l.WipLimit)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", errNotFound
	}
	if err != nil {
		return nil, "", err
	}
	role, err := a.roleForProjectID(u, l.ProjectID)
	if err != nil {
		return nil, "", err
	}
	if role == "" {
		return nil, "", errNotFound
	}
	return &l, role, nil
}

func (a *App) createLane(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canManage(p.Role) {
		return errForbidden
	}
	var in struct {
		Name     string `json:"name"`
		IsDone   bool   `json:"is_done"`
		WipLimit int    `json:"wip_limit"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	in.Name = cleanName(in.Name)
	if in.Name == "" {
		return badRequest("name required")
	}
	if err := tooLong(in.Name, maxShortText, "name"); err != nil {
		return err
	}
	if in.WipLimit < 0 {
		in.WipLimit = 0
	}
	if _, err := a.db.Exec(`INSERT INTO lanes (project_id, name, position, is_done, wip_limit) VALUES (?, ?, (SELECT COALESCE(MAX(position), -1) + 1 FROM lanes WHERE project_id = ?), ?, ?)`,
		p.ID, in.Name, p.ID, in.IsDone, in.WipLimit); err != nil {
		return err
	}
	a.hub.publish(p.ID, Event{Type: "project", ActorID: u.ID})
	lanes, err := a.lanesFor(a.db, p.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 201, lanes)
	return nil
}

func (a *App) updateLane(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	l, role, err := a.laneForUser(u, id)
	if err != nil {
		return err
	}
	if !canManage(role) {
		return errForbidden
	}
	var in struct {
		Name     *string `json:"name"`
		IsDone   *bool   `json:"is_done"`
		WipLimit *int    `json:"wip_limit"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		n := cleanName(*in.Name)
		if n == "" {
			return badRequest("name required")
		}
		if err := tooLong(n, maxShortText, "name"); err != nil {
			return err
		}
		l.Name = n
	}
	if in.IsDone != nil {
		l.IsDone = *in.IsDone
	}
	if in.WipLimit != nil {
		l.WipLimit = max(*in.WipLimit, 0)
	}
	if _, err := a.db.Exec(`UPDATE lanes SET name = ?, is_done = ?, wip_limit = ? WHERE id = ?`, l.Name, l.IsDone, l.WipLimit, l.ID); err != nil {
		return err
	}
	a.hub.publish(l.ProjectID, Event{Type: "project", ActorID: u.ID})
	writeJSON(w, 200, l)
	return nil
}

func (a *App) orderLanes(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canManage(p.Role) {
		return errForbidden
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range in.IDs {
		if _, err := tx.Exec(`UPDATE lanes SET position = ? WHERE id = ? AND project_id = ?`, i, id, p.ID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.hub.publish(p.ID, Event{Type: "project", ActorID: u.ID})
	lanes, err := a.lanesFor(a.db, p.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, lanes)
	return nil
}

func (a *App) deleteLane(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	l, role, err := a.laneForUser(u, id)
	if err != nil {
		return err
	}
	if !canManage(role) {
		return errForbidden
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count, issueCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM lanes WHERE project_id = ?`, l.ProjectID).Scan(&count); err != nil {
		return err
	}
	if count <= 1 {
		return errStatus(400, "last_lane", "a project needs at least one lane")
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM issues WHERE lane_id = ?`, l.ID).Scan(&issueCount); err != nil {
		return err
	}
	if issueCount > 0 {
		target, err := strconvInt(r.URL.Query().Get("move_to"))
		if err != nil {
			return errStatus(400, "lane_not_empty", "lane has issues; pass move_to")
		}
		var ok int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM lanes WHERE id = ? AND project_id = ? AND id != ?`, target, l.ProjectID, l.ID).Scan(&ok); err != nil {
			return err
		}
		if ok == 0 {
			return badRequest("invalid move_to lane")
		}
		if _, err := tx.Exec(`UPDATE issues SET lane_id = ?, updated_at = ? WHERE lane_id = ?`, target, nowStr(), l.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM lanes WHERE id = ?`, l.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.hub.publish(l.ProjectID, Event{Type: "project", ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---------- members ----------

func (a *App) setMember(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canManage(p.Role) {
		return errForbidden
	}
	uid, err := pathInt(r, "userId")
	if err != nil {
		return err
	}
	if _, err := a.userByID(a.db, uid); err != nil {
		return err
	}
	var in struct {
		Role string `json:"role"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if !validRole(in.Role) {
		return badRequest("invalid role")
	}
	if uid == u.ID && in.Role != "owner" && !u.IsAdmin {
		return errStatus(400, "self_demote", "you cannot demote yourself")
	}
	if _, err := a.db.Exec(`INSERT INTO project_members (project_id, user_id, role) VALUES (?, ?, ?) ON CONFLICT(project_id, user_id) DO UPDATE SET role = excluded.role`, p.ID, uid, in.Role); err != nil {
		return err
	}
	a.hub.publish(p.ID, Event{Type: "project", ActorID: u.ID})
	members, err := a.membersFor(p.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, members)
	return nil
}

func (a *App) removeMember(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canManage(p.Role) {
		return errForbidden
	}
	uid, err := pathInt(r, "userId")
	if err != nil {
		return err
	}
	if uid == u.ID && !u.IsAdmin {
		return errStatus(400, "self_demote", "you cannot remove yourself")
	}
	if _, err := a.db.Exec(`DELETE FROM project_members WHERE project_id = ? AND user_id = ?`, p.ID, uid); err != nil {
		return err
	}
	_, _ = a.db.Exec(`UPDATE users SET default_project_id = NULL WHERE id = ? AND default_project_id = ?`, uid, p.ID)
	a.hub.publish(p.ID, Event{Type: "project", ActorID: u.ID})
	members, err := a.membersFor(p.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, members)
	return nil
}
