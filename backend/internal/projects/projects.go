// Package projects manages projects, their lanes (board columns) and members.
package projects

import (
	"database/sql"
	"encoding/json"
	"errors"
	"kanban/internal/access"
	"kanban/internal/blob"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/planning"
	"kanban/internal/realtime"
	"kanban/internal/settings"
	"kanban/internal/store"
	"kanban/internal/textx"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Site is the runtime configuration projects need: the public addresses a project's links may use.
type Site interface {
	PublicURLs() []string // main public URL first, then the further addresses
}

// Service serves the project, lane and member endpoints.
type Service struct {
	DB          *store.DB
	Site        Site
	Auth        access.Authorizer
	Events      realtime.Publisher
	Attachments blob.Store // attachment files are removed with their project
}

// List serves GET /api/projects (the projects visible to the user).
func (svc *Service) List(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	ps, err := access.VisibleProjects(svc.DB, u)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, ps)
	return nil
}

// Input is the request body for creating a project.
type Input struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	UseSprints  bool   `json:"use_sprints"`
	IsSupport   bool   `json:"is_support"` // a support board (no sprints; gets an epic type for customer tickets)
}

// Insert creates a project with the default lanes and types (in the creator's language) and makes
// ownerID its owner. It validates key and name and runs inside the caller's transaction.
func Insert(tx *sql.Tx, in Input, ownerID int64, lang string) (int64, error) {
	in.Key = strings.ToUpper(strings.TrimSpace(in.Key))
	in.Name = textx.CleanName(in.Name)
	if err := textx.TooLong(in.Name, textx.MaxShortText, "name"); err != nil {
		return 0, err
	}
	if err := textx.TooLong(in.Description, textx.MaxMediumText, "description"); err != nil {
		return 0, err
	}
	if !domain.ProjectKeyRe.MatchString(in.Key) {
		return 0, httpx.NewError(400, "invalid_key", "project key must be 2-10 uppercase letters/digits starting with a letter")
	}
	if in.Name == "" {
		return 0, httpx.BadRequest("name required")
	}
	if in.IsSupport && in.UseSprints {
		return 0, errSupportSprints
	}
	res, err := tx.Exec(`INSERT INTO projects (key, name, description, use_sprints, is_support, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		in.Key, in.Name, strings.TrimSpace(in.Description), in.UseSprints, in.IsSupport, store.Now())
	if store.IsUniqueErr(err) {
		return 0, httpx.NewError(409, "key_exists", "project key already exists")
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
	if err := planning.InsertDefaultTypes(tx, pid, lang); err != nil {
		return 0, err
	}
	if in.IsSupport {
		if err := addRequestType(tx, pid, lang); err != nil {
			return 0, err
		}
	}
	return pid, nil
}

// Create serves POST /api/projects (admins).
func (svc *Service) Create(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := Insert(tx, in, u.ID, u.Lang); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	p, err := svc.Auth.Project(u, strings.ToUpper(strings.TrimSpace(in.Key)))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 201, p)
	return nil
}

// LanesFor lists a project's lanes in board order.
func LanesFor(q store.Querier, pid int64) ([]domain.Lane, error) {
	rows, err := q.Query(`SELECT id, project_id, name, position, is_done, wip_limit FROM lanes WHERE project_id = ? ORDER BY position, id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Lane{}
	for rows.Next() {
		var l domain.Lane
		if err := rows.Scan(&l.ID, &l.ProjectID, &l.Name, &l.Position, &l.IsDone, &l.WipLimit); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// MembersFor lists a project's members with their roles, ordered by name.
func MembersFor(q store.Querier, pid int64) ([]domain.Member, error) {
	rows, err := q.Query(`SELECT u.id, m.role, u.name, u.username, u.email, u.is_active FROM project_members m JOIN users u ON u.id = m.user_id WHERE m.project_id = ? ORDER BY u.name COLLATE NOCASE`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Member{}
	for rows.Next() {
		var m domain.Member
		if err := rows.Scan(&m.UserID, &m.Role, &m.Name, &m.Username, &m.Email, &m.IsActive); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Get serves GET /api/projects/{key}: project, lanes, members, sprints, versions, labels and issue types.
func (svc *Service) Get(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	lanes, err := LanesFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	members, err := MembersFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	sprints, err := planning.SprintsFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	versions, err := planning.VersionsFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	labels, err := planning.LabelsFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	types, err := planning.TypesFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	out := map[string]any{"project": p, "lanes": lanes, "members": members, "sprints": sprints, "versions": versions, "labels": labels, "issue_types": types}
	if p.IsSupport {
		if out["customers"], err = CustomersFor(svc.DB, p.ID, access.CanEdit(p.Role)); err != nil {
			return err
		}
	}
	if access.CanManage(p.Role) {
		out["public_urls"] = svc.Site.PublicURLs() // choices for the project's address
	}
	httpx.WriteJSON(w, 200, out)
	return nil
}

// Update serves PATCH /api/projects/{key} (owners).
func (svc *Service) Update(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Name        *string          `json:"name"`
		Description *string          `json:"description"`
		UseSprints  *bool            `json:"use_sprints"`
		Estimation  *string          `json:"estimation"`
		BaseURL     *string          `json:"base_url"` // one of the public addresses, "" = main public URL
		IsSupport   *bool            `json:"is_support"`
		WaitingLane *json.RawMessage `json:"waiting_lane_id"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	support := p.IsSupport
	if in.IsSupport != nil {
		support = *in.IsSupport
	}
	if support && in.UseSprints != nil && *in.UseSprints {
		return errSupportSprints
	}
	var waiting **int64 // checked before anything is written
	if in.WaitingLane != nil {
		id, err := httpx.NullableInt(*in.WaitingLane)
		if err != nil {
			return err
		}
		if id != nil {
			if err := CheckLane(svc.DB, p.ID, *id); err != nil {
				return err
			}
			var done bool
			if err := svc.DB.QueryRow(`SELECT is_done FROM lanes WHERE id = ?`, *id).Scan(&done); err != nil {
				return err
			}
			if done {
				return errWaitingDone
			}
		}
		waiting = &id
	}
	var baseURL *string // checked before anything is written, written last
	if in.BaseURL != nil {
		v := ""
		if strings.TrimSpace(*in.BaseURL) != "" {
			n, err := settings.NormalizeOrigin(*in.BaseURL)
			urls := svc.Site.PublicURLs()
			if err != nil || !slices.Contains(urls, n) {
				return httpx.NewError(400, "unknown_url", "the address must be one of the public addresses (Administration → General)")
			}
			if n != urls[0] {
				v = n // the main URL is stored as "": it follows a change of the main URL
			}
		}
		baseURL = &v
	}
	if in.Name != nil {
		n := textx.CleanName(*in.Name)
		if n == "" {
			return httpx.BadRequest("name required")
		}
		if err := textx.TooLong(n, textx.MaxShortText, "name"); err != nil {
			return err
		}
		if _, err := svc.DB.Exec(`UPDATE projects SET name = ? WHERE id = ?`, n, p.ID); err != nil {
			return err
		}
	}
	if in.Description != nil {
		if err := textx.TooLong(*in.Description, textx.MaxMediumText, "description"); err != nil {
			return err
		}
		if _, err := svc.DB.Exec(`UPDATE projects SET description = ? WHERE id = ?`, strings.TrimSpace(*in.Description), p.ID); err != nil {
			return err
		}
	}
	if in.UseSprints != nil {
		if _, err := svc.DB.Exec(`UPDATE projects SET use_sprints = ? WHERE id = ?`, *in.UseSprints, p.ID); err != nil {
			return err
		}
	}
	if in.Estimation != nil {
		if !domain.ValidEstimation(*in.Estimation) {
			return httpx.BadRequest("estimation must be points, hours or none")
		}
		if _, err := svc.DB.Exec(`UPDATE projects SET estimation = ? WHERE id = ?`, *in.Estimation, p.ID); err != nil {
			return err
		}
	}
	if baseURL != nil {
		if _, err := svc.DB.Exec(`UPDATE projects SET base_url = ? WHERE id = ?`, *baseURL, p.ID); err != nil {
			return err
		}
	}
	if waiting != nil {
		if _, err := svc.DB.Exec(`UPDATE projects SET waiting_lane_id = ? WHERE id = ?`, *waiting, p.ID); err != nil {
			return err
		}
	}
	if in.IsSupport != nil && *in.IsSupport != p.IsSupport {
		if err := svc.setSupport(p, *in.IsSupport, u); err != nil {
			return err
		}
	}
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	np, err := svc.Auth.Project(u, p.Key)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, np)
	return nil
}

// Delete serves DELETE /api/projects/{key} (admins), including attachment files.
func (svc *Service) Delete(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	files, err := attachmentFiles(svc.DB, p.ID)
	if err != nil {
		return err
	}
	if _, err := svc.DB.Exec(`DELETE FROM projects WHERE id = ?`, p.ID); err != nil {
		return err
	}
	for _, f := range files {
		if err := svc.Attachments.Remove(f); err != nil {
			log.Printf("project %s: remove attachment %s: %v", p.Key, f, err)
		}
	}
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProjectDeleted, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---------- lanes ----------

func (svc *Service) laneForUser(u *domain.User, id int64) (*domain.Lane, string, error) {
	var l domain.Lane
	err := svc.DB.QueryRow(`SELECT id, project_id, name, position, is_done, wip_limit FROM lanes WHERE id = ?`, id).
		Scan(&l.ID, &l.ProjectID, &l.Name, &l.Position, &l.IsDone, &l.WipLimit)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", httpx.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	role, err := svc.Auth.Role(u, l.ProjectID)
	if err != nil {
		return nil, "", err
	}
	if role == "" {
		return nil, "", httpx.ErrNotFound
	}
	return &l, role, nil
}

// CreateLane appends a lane (owners).
func (svc *Service) CreateLane(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Name     string `json:"name"`
		IsDone   bool   `json:"is_done"`
		WipLimit int    `json:"wip_limit"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	in.Name = textx.CleanName(in.Name)
	if in.Name == "" {
		return httpx.BadRequest("name required")
	}
	if err := textx.TooLong(in.Name, textx.MaxShortText, "name"); err != nil {
		return err
	}
	if in.WipLimit < 0 {
		in.WipLimit = 0
	}
	if _, err := svc.DB.Exec(`INSERT INTO lanes (project_id, name, position, is_done, wip_limit) VALUES (?, ?, (SELECT COALESCE(MAX(position), -1) + 1 FROM lanes WHERE project_id = ?), ?, ?)`,
		p.ID, in.Name, p.ID, in.IsDone, in.WipLimit); err != nil {
		return err
	}
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	lanes, err := LanesFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 201, lanes)
	return nil
}

// UpdateLane renames a lane or changes its done flag / WIP limit (owners).
func (svc *Service) UpdateLane(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	l, role, err := svc.laneForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanManage(role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Name     *string `json:"name"`
		IsDone   *bool   `json:"is_done"`
		WipLimit *int    `json:"wip_limit"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		n := textx.CleanName(*in.Name)
		if n == "" {
			return httpx.BadRequest("name required")
		}
		if err := textx.TooLong(n, textx.MaxShortText, "name"); err != nil {
			return err
		}
		l.Name = n
	}
	if in.IsDone != nil {
		if *in.IsDone && isWaitingLane(svc.DB, l.ID) {
			return errWaitingDone
		}
		l.IsDone = *in.IsDone
	}
	if in.WipLimit != nil {
		l.WipLimit = max(*in.WipLimit, 0)
	}
	if _, err := svc.DB.Exec(`UPDATE lanes SET name = ?, is_done = ?, wip_limit = ? WHERE id = ?`, l.Name, l.IsDone, l.WipLimit, l.ID); err != nil {
		return err
	}
	svc.Events.Publish(l.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, l)
	return nil
}

// OrderLanes sets the board order of the lanes (owners).
func (svc *Service) OrderLanes(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	tx, err := svc.DB.Begin()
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
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	lanes, err := LanesFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, lanes)
	return nil
}

// DeleteLane removes a lane, moving its issues to ?move_to (owners).
func (svc *Service) DeleteLane(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	l, role, err := svc.laneForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanManage(role) {
		return httpx.ErrForbidden
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count, issueCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM lanes WHERE project_id = ?`, l.ProjectID).Scan(&count); err != nil {
		return err
	}
	if count <= 1 {
		return httpx.NewError(400, "last_lane", "a project needs at least one lane")
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM issues WHERE lane_id = ?`, l.ID).Scan(&issueCount); err != nil {
		return err
	}
	if issueCount > 0 {
		target, err := strconv.ParseInt(r.URL.Query().Get("move_to"), 10, 64)
		if err != nil {
			return httpx.NewError(400, "lane_not_empty", "lane has issues; pass move_to")
		}
		var ok int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM lanes WHERE id = ? AND project_id = ? AND id != ?`, target, l.ProjectID, l.ID).Scan(&ok); err != nil {
			return err
		}
		if ok == 0 {
			return httpx.BadRequest("invalid move_to lane")
		}
		if _, err := tx.Exec(`UPDATE issues SET lane_id = ?, updated_at = ? WHERE lane_id = ?`, target, store.Now(), l.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM lanes WHERE id = ?`, l.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(l.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---------- members ----------

// SetMember adds a member or changes their role (owners).
func (svc *Service) SetMember(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	uid, err := httpx.PathInt(r, "userId")
	if err != nil {
		return err
	}
	if member, err := access.UserByID(svc.DB, uid); err != nil {
		return err
	} else if member.IsCustomer() {
		return httpx.NewError(400, "customer_account", "customer accounts get access as customers of a support board, not as members")
	}
	var in struct {
		Role string `json:"role"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if !access.ValidRole(in.Role) {
		return httpx.BadRequest("invalid role")
	}
	if uid == u.ID && in.Role != "owner" && !u.IsAdmin {
		return httpx.NewError(400, "self_demote", "you cannot demote yourself")
	}
	if _, err := svc.DB.Exec(`INSERT INTO project_members (project_id, user_id, role) VALUES (?, ?, ?) ON CONFLICT(project_id, user_id) DO UPDATE SET role = excluded.role`, p.ID, uid, in.Role); err != nil {
		return err
	}
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	members, err := MembersFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, members)
	return nil
}

// RemoveMember removes a member (owners; not themselves unless admin).
func (svc *Service) RemoveMember(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	uid, err := httpx.PathInt(r, "userId")
	if err != nil {
		return err
	}
	if uid == u.ID && !u.IsAdmin {
		return httpx.NewError(400, "self_demote", "you cannot remove yourself")
	}
	if _, err := svc.DB.Exec(`DELETE FROM project_members WHERE project_id = ? AND user_id = ?`, p.ID, uid); err != nil {
		return err
	}
	_, _ = svc.DB.Exec(`UPDATE users SET default_project_id = NULL WHERE id = ? AND default_project_id = ?`, uid, p.ID)
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	members, err := MembersFor(svc.DB, p.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, members)
	return nil
}

// attachmentFiles lists the stored attachment names of all issues of a project.
func attachmentFiles(q store.Querier, pid int64) ([]string, error) {
	rows, err := q.Query(`SELECT a.stored_name FROM attachments a JOIN issues i ON i.id = a.issue_id WHERE i.project_id = ?`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// LaneName returns a lane's name, or "" for unknown ids.
func LaneName(q store.Querier, id int64) string {
	return store.ScalarString(q, `SELECT name FROM lanes WHERE id = ?`, &id)
}

// CheckLane verifies that laneID is a lane of project pid.
func CheckLane(q store.Querier, pid, laneID int64) error {
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM lanes WHERE id = ? AND project_id = ?`, laneID, pid).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return httpx.BadRequest("invalid lane")
	}
	return nil
}
