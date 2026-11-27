package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Sprint struct {
	ID        int64   `json:"id"`
	ProjectID int64   `json:"project_id"`
	Name      string  `json:"name"`
	Goal      string  `json:"goal"`
	State     string  `json:"state"`
	StartDate *string `json:"start_date"`
	EndDate   *string `json:"end_date"`
	CreatedAt string  `json:"created_at"`
	ClosedAt  *string `json:"closed_at"`
}

const sprintCols = `id, project_id, name, goal, state, start_date, end_date, created_at, closed_at`

func scanSprint(row interface{ Scan(...any) error }) (*Sprint, error) {
	var s Sprint
	var sd, ed, ca sql.NullString
	if err := row.Scan(&s.ID, &s.ProjectID, &s.Name, &s.Goal, &s.State, &sd, &ed, &s.CreatedAt, &ca); err != nil {
		return nil, err
	}
	s.StartDate, s.EndDate, s.ClosedAt = nullStr(sd), nullStr(ed), nullStr(ca)
	return &s, nil
}

func (a *App) sprintsFor(pid int64) ([]*Sprint, error) {
	// Planned/active sprints in order, then the 20 most recently closed ones.
	rows, err := a.db.Query(`SELECT `+sprintCols+` FROM (
		SELECT * FROM sprints WHERE project_id = ? AND state != 'closed'
		UNION ALL
		SELECT * FROM (SELECT * FROM sprints WHERE project_id = ? AND state = 'closed' ORDER BY closed_at DESC LIMIT 20)
	) ORDER BY CASE state WHEN 'active' THEN 0 WHEN 'planned' THEN 1 ELSE 2 END, COALESCE(start_date, created_at), id`, pid, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Sprint{}
	for rows.Next() {
		s, err := scanSprint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (a *App) sprintForUser(u *User, id int64) (*Sprint, string, error) {
	s, err := scanSprint(a.db.QueryRow(`SELECT `+sprintCols+` FROM sprints WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", errNotFound
	}
	if err != nil {
		return nil, "", err
	}
	role, err := a.roleForProjectID(u, s.ProjectID)
	if err != nil {
		return nil, "", err
	}
	if role == "" {
		return nil, "", errNotFound
	}
	return s, role, nil
}

func validDate(s *string) (*string, error) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil, nil
	}
	v := strings.TrimSpace(*s)
	if _, err := time.Parse("2006-01-02", v); err != nil {
		return nil, badRequest("dates must be YYYY-MM-DD")
	}
	return &v, nil
}

func (a *App) createSprint(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canEdit(p.Role) {
		return errForbidden
	}
	var in struct {
		Name      string  `json:"name"`
		Goal      string  `json:"goal"`
		StartDate *string `json:"start_date"`
		EndDate   *string `json:"end_date"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	in.Name = cleanName(in.Name)
	if err := tooLong(in.Name, maxShortText, "name"); err != nil {
		return err
	}
	if err := tooLong(in.Goal, maxMediumText, "goal"); err != nil {
		return err
	}
	if in.Name == "" {
		var n int
		_ = a.db.QueryRow(`SELECT COUNT(*) FROM sprints WHERE project_id = ?`, p.ID).Scan(&n)
		in.Name = p.Key + " Sprint " + strconv.Itoa(n+1)
	}
	sd, err := validDate(in.StartDate)
	if err != nil {
		return err
	}
	ed, err := validDate(in.EndDate)
	if err != nil {
		return err
	}
	res, err := a.db.Exec(`INSERT INTO sprints (project_id, name, goal, start_date, end_date, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		p.ID, in.Name, strings.TrimSpace(in.Goal), sd, ed, nowStr())
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	a.hub.publish(p.ID, Event{Type: "project", ActorID: u.ID})
	s, _, err := a.sprintForUser(u, id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, s)
	return nil
}

func (a *App) updateSprint(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	s, role, err := a.sprintForUser(u, id)
	if err != nil {
		return err
	}
	if !canEdit(role) {
		return errForbidden
	}
	var raw map[string]json.RawMessage
	if err := decode(r, &raw); err != nil {
		return err
	}
	if v, ok := raw["name"]; ok {
		var n string
		if json.Unmarshal(v, &n) != nil || strings.TrimSpace(n) == "" {
			return badRequest("name required")
		}
		s.Name = cleanName(n)
		if err := tooLong(s.Name, maxShortText, "name"); err != nil {
			return err
		}
	}
	if v, ok := raw["goal"]; ok {
		var g string
		_ = json.Unmarshal(v, &g)
		s.Goal = strings.TrimSpace(g)
		if err := tooLong(s.Goal, maxMediumText, "goal"); err != nil {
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
			vd, err := validDate(d)
			if err != nil {
				return err
			}
			*f.dst = vd
		}
	}
	if _, err := a.db.Exec(`UPDATE sprints SET name = ?, goal = ?, start_date = ?, end_date = ? WHERE id = ?`, s.Name, s.Goal, s.StartDate, s.EndDate, s.ID); err != nil {
		return err
	}
	a.hub.publish(s.ProjectID, Event{Type: "project", ActorID: u.ID})
	writeJSON(w, 200, s)
	return nil
}

func (a *App) startSprint(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	s, role, err := a.sprintForUser(u, id)
	if err != nil {
		return err
	}
	if !canEdit(role) {
		return errForbidden
	}
	if s.State != "planned" {
		return badRequest("sprint is not planned")
	}
	var in struct {
		StartDate *string `json:"start_date"`
		EndDate   *string `json:"end_date"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sprints WHERE project_id = ? AND state = 'active'`, s.ProjectID).Scan(&active); err != nil {
		return err
	}
	if active > 0 {
		return errStatus(409, "sprint_active", "another sprint is already active")
	}
	sd, err := validDate(in.StartDate)
	if err != nil {
		return err
	}
	ed, err := validDate(in.EndDate)
	if err != nil {
		return err
	}
	if sd == nil {
		sd = s.StartDate
	}
	if sd == nil {
		t := time.Now().Format("2006-01-02")
		sd = &t
	}
	if ed == nil {
		ed = s.EndDate
	}
	if ed == nil {
		t := time.Now().AddDate(0, 0, 14).Format("2006-01-02")
		ed = &t
	}
	if *ed < *sd {
		return badRequest("end date is before start date")
	}
	if _, err := tx.Exec(`UPDATE sprints SET state = 'active', start_date = ?, end_date = ? WHERE id = ?`, sd, ed, s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.hub.publish(s.ProjectID, Event{Type: "project", ActorID: u.ID})
	ns, _, err := a.sprintForUser(u, s.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, ns)
	return nil
}

func (a *App) completeSprint(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	s, role, err := a.sprintForUser(u, id)
	if err != nil {
		return err
	}
	if !canEdit(role) {
		return errForbidden
	}
	if s.State != "active" {
		return badRequest("sprint is not active")
	}
	var in struct {
		MoveTo *int64 `json:"move_to"` // planned sprint id, nil = backlog
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	tx, err := a.db.Begin()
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
			return badRequest("invalid target sprint")
		}
	}
	// Unfinished work carries over. Parents and subtasks always move together: a top-level
	// issue moves if it, or any of its subtasks, is not in a done lane; its subtasks follow.
	// Subtasks whose parent is not in this sprint are judged on their own.
	// The ids are collected first so the result does not depend on row update order.
	const openLane = `lane_id IN (SELECT id FROM lanes WHERE project_id = ? AND is_done = 0)`
	rows, err := tx.Query(`
		SELECT id FROM issues WHERE sprint_id = ? AND parent_id IS NULL AND (`+openLane+`
			OR EXISTS (SELECT 1 FROM issues c WHERE c.parent_id = issues.id AND c.`+openLane+`))
		UNION
		SELECT id FROM issues WHERE sprint_id = ? AND parent_id IS NOT NULL
			AND parent_id NOT IN (SELECT id FROM issues WHERE sprint_id = ?) AND `+openLane,
		s.ID, s.ProjectID, s.ProjectID, s.ID, s.ID, s.ProjectID)
	if err != nil {
		return err
	}
	var move []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		move = append(move, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	now := nowStr()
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
	a.hub.publish(s.ProjectID, Event{Type: "project", ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (a *App) deleteSprint(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	s, role, err := a.sprintForUser(u, id)
	if err != nil {
		return err
	}
	if !canEdit(role) {
		return errForbidden
	}
	if s.State == "closed" {
		return badRequest("closed sprints cannot be deleted")
	}
	// issues.sprint_id is ON DELETE SET NULL → they return to the backlog.
	if _, err := a.db.Exec(`DELETE FROM sprints WHERE id = ?`, s.ID); err != nil {
		return err
	}
	a.hub.publish(s.ProjectID, Event{Type: "project", ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func strconvInt(s string) (int64, error) { return strconv.ParseInt(s, 10, 64) }
