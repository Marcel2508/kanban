// Package planning manages the planning objects of a project: sprints, versions (fix versions),
// labels and issue types (including the epic type).
package planning

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SprintCols is the column list ScanSprint expects.
const SprintCols = `id, project_id, name, goal, state, start_date, end_date, created_at, closed_at`

// ScanSprint scans one row selected with SprintCols.
func ScanSprint(row interface{ Scan(...any) error }) (*domain.Sprint, error) {
	var s domain.Sprint
	var sd, ed, ca sql.NullString
	if err := row.Scan(&s.ID, &s.ProjectID, &s.Name, &s.Goal, &s.State, &sd, &ed, &s.CreatedAt, &ca); err != nil {
		return nil, err
	}
	s.StartDate, s.EndDate, s.ClosedAt = store.NullStr(sd), store.NullStr(ed), store.NullStr(ca)
	return &s, nil
}

// Service serves the sprint and version endpoints.
type Service struct {
	DB     *store.DB
	Auth   access.Authorizer
	Events realtime.Publisher
	Clock  clock.Clock
}

// itemForUser scans one item of a project (sprint, version, label, type) from row and resolves the
// caller's role in that project. A missing item and a project the caller is no member of both give
// 404, so ids of other projects stay hidden.
func itemForUser[T any](svc *Service, u *domain.User, row *sql.Row, scan func(store.Scanner) (*T, error), projectID func(*T) int64) (*T, string, error) {
	v, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", httpx.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	role, err := svc.Auth.Role(u, projectID(v))
	if err != nil {
		return nil, "", err
	}
	if role == "" {
		return nil, "", httpx.ErrNotFound
	}
	return v, role, nil
}

// SprintsFor lists a project's planned/active sprints in order, then the 20 most recently
// closed ones.
func SprintsFor(q store.Querier, pid int64) ([]*domain.Sprint, error) {
	return store.ScanAll(q, ScanSprint, `SELECT `+SprintCols+` FROM (
		SELECT * FROM sprints WHERE project_id = ? AND state != 'closed'
		UNION ALL
		SELECT * FROM (SELECT * FROM sprints WHERE project_id = ? AND state = 'closed' ORDER BY closed_at DESC LIMIT 20)
	) ORDER BY CASE state WHEN 'active' THEN 0 WHEN 'planned' THEN 1 ELSE 2 END, COALESCE(start_date, created_at), id`, pid, pid)
}

func (svc *Service) sprintForUser(u *domain.User, id int64) (*domain.Sprint, string, error) {
	return itemForUser(svc, u, svc.DB.QueryRow(`SELECT `+SprintCols+` FROM sprints WHERE id = ?`, id), ScanSprint, func(s *domain.Sprint) int64 { return s.ProjectID })
}

// ValidDate validates an optional YYYY-MM-DD date (nil/blank → nil).
func ValidDate(s *string) (*string, error) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil, nil
	}
	v := strings.TrimSpace(*s)
	if _, err := time.Parse("2006-01-02", v); err != nil {
		return nil, httpx.BadRequest("dates must be YYYY-MM-DD")
	}
	return &v, nil
}

// CreateSprint creates a planned sprint (members).
func (svc *Service) CreateSprint(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(p.Role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Name      string  `json:"name"`
		Goal      string  `json:"goal"`
		StartDate *string `json:"start_date"`
		EndDate   *string `json:"end_date"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	in.Name = textx.CleanName(in.Name)
	if err := textx.TooLong(in.Name, textx.MaxShortText, "name"); err != nil {
		return err
	}
	if err := textx.TooLong(in.Goal, textx.MaxMediumText, "goal"); err != nil {
		return err
	}
	if in.Name == "" {
		var n int
		_ = svc.DB.QueryRow(`SELECT COUNT(*) FROM sprints WHERE project_id = ?`, p.ID).Scan(&n)
		in.Name = p.Key + " Sprint " + strconv.Itoa(n+1)
	}
	sd, err := ValidDate(in.StartDate)
	if err != nil {
		return err
	}
	ed, err := ValidDate(in.EndDate)
	if err != nil {
		return err
	}
	res, err := svc.DB.Exec(`INSERT INTO sprints (project_id, name, goal, start_date, end_date, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		p.ID, in.Name, strings.TrimSpace(in.Goal), sd, ed, clock.Stamp(svc.Clock))
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	s, _, err := svc.sprintForUser(u, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 201, s)
	return nil
}

// UpdateSprint edits name, goal and dates (members).
func (svc *Service) UpdateSprint(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	s, role, err := svc.sprintForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	var raw map[string]json.RawMessage
	if err := httpx.Decode(r, &raw); err != nil {
		return err
	}
	if v, ok := raw["name"]; ok {
		var n string
		if json.Unmarshal(v, &n) != nil || strings.TrimSpace(n) == "" {
			return httpx.BadRequest("name required")
		}
		s.Name = textx.CleanName(n)
		if err := textx.TooLong(s.Name, textx.MaxShortText, "name"); err != nil {
			return err
		}
	}
	if v, ok := raw["goal"]; ok {
		var g string
		_ = json.Unmarshal(v, &g)
		s.Goal = strings.TrimSpace(g)
		if err := textx.TooLong(s.Goal, textx.MaxMediumText, "goal"); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		key string
		dst **string
	}{{"start_date", &s.StartDate}, {"end_date", &s.EndDate}} {
		if v, ok := raw[f.key]; ok {
			var d *string
			_ = json.Unmarshal(v, &d)
			vd, err := ValidDate(d)
			if err != nil {
				return err
			}
			*f.dst = vd
		}
	}
	if _, err := svc.DB.Exec(`UPDATE sprints SET name = ?, goal = ?, start_date = ?, end_date = ? WHERE id = ?`, s.Name, s.Goal, s.StartDate, s.EndDate, s.ID); err != nil {
		return err
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, s)
	return nil
}

// StartSprint activates a planned sprint; only one sprint per project can be active.
func (svc *Service) StartSprint(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	s, role, err := svc.sprintForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	if s.State != "planned" {
		return httpx.BadRequest("sprint is not planned")
	}
	var in struct {
		StartDate *string `json:"start_date"`
		EndDate   *string `json:"end_date"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, httpx.MaxJSONBody)).Decode(&in) // the body is optional
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sprints WHERE project_id = ? AND state = 'active'`, s.ProjectID).Scan(&active); err != nil {
		return err
	}
	if active > 0 {
		return httpx.NewError(409, "sprint_active", "another sprint is already active")
	}
	sd, err := ValidDate(in.StartDate)
	if err != nil {
		return err
	}
	ed, err := ValidDate(in.EndDate)
	if err != nil {
		return err
	}
	if sd == nil {
		sd = s.StartDate
	}
	if sd == nil {
		t := svc.Clock.Now().Format("2006-01-02")
		sd = &t
	}
	if ed == nil {
		ed = s.EndDate
	}
	if ed == nil {
		t := svc.Clock.Now().AddDate(0, 0, 14).Format("2006-01-02")
		ed = &t
	}
	if *ed < *sd {
		return httpx.NewError(400, "invalid_dates", "end date is before start date")
	}
	if _, err := tx.Exec(`UPDATE sprints SET state = 'active', start_date = ?, end_date = ? WHERE id = ?`, sd, ed, s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	ns, _, err := svc.sprintForUser(u, s.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, ns)
	return nil
}

// CompleteSprint closes the active sprint and moves unfinished issues to the backlog or another sprint.
func (svc *Service) CompleteSprint(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	s, role, err := svc.sprintForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	if s.State != "active" {
		return httpx.BadRequest("sprint is not active")
	}
	var in struct {
		MoveTo *int64 `json:"move_to"` // planned sprint id, nil = backlog
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, httpx.MaxJSONBody)).Decode(&in) // the body is optional
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if in.MoveTo != nil {
		var ok int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sprints WHERE id = ? AND project_id = ? AND state = 'planned'`, *in.MoveTo, s.ProjectID).Scan(&ok); err != nil {
			return err
		}
		if ok == 0 {
			return httpx.BadRequest("invalid target sprint")
		}
	}
	// Unfinished work carries over. Parents and subtasks always move together: a top-level
	// issue moves if it, or any of its subtasks, is not in a done lane; its subtasks follow.
	// Subtasks whose parent is not in this sprint are judged on their own.
	// The ids are collected first so the result does not depend on row update order.
	const openLane = `lane_id IN (SELECT id FROM lanes WHERE project_id = ? AND is_done = 0)`
	move, err := store.IDs(tx, `
		SELECT id FROM issues WHERE sprint_id = ? AND parent_id IS NULL AND (`+openLane+`
			OR EXISTS (SELECT 1 FROM issues c WHERE c.parent_id = issues.id AND c.`+openLane+`))
		UNION
		SELECT id FROM issues WHERE sprint_id = ? AND parent_id IS NOT NULL
			AND parent_id NOT IN (SELECT id FROM issues WHERE sprint_id = ?) AND `+openLane,
		s.ID, s.ProjectID, s.ProjectID, s.ID, s.ID, s.ProjectID)
	if err != nil {
		return err
	}
	now := clock.Stamp(svc.Clock)
	for _, id := range move {
		if _, err := tx.Exec(`UPDATE issues SET sprint_id = ?, updated_at = ? WHERE id = ? OR (parent_id = ? AND sprint_id = ?)`,
			in.MoveTo, now, id, id, s.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE sprints SET state = 'closed', closed_at = ? WHERE id = ?`, now, s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// DeleteSprint deletes a sprint that is not closed; its issues return to the backlog.
func (svc *Service) DeleteSprint(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	s, role, err := svc.sprintForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	if s.State == "closed" {
		return httpx.BadRequest("closed sprints cannot be deleted")
	}
	// issues.sprint_id is ON DELETE SET NULL → they return to the backlog.
	if _, err := svc.DB.Exec(`DELETE FROM sprints WHERE id = ?`, s.ID); err != nil {
		return err
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}
