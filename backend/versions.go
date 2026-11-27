package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Versions ("fix versions"): per-project release targets an issue can be assigned to.

type Version struct {
	ID          int64   `json:"id"`
	ProjectID   int64   `json:"project_id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	ReleaseDate *string `json:"release_date"`
	Released    bool    `json:"released"`
	CreatedAt   string  `json:"created_at"`
}

const versionCols = `id, project_id, name, description, release_date, released, created_at`

func scanVersion(row interface{ Scan(...any) error }) (*Version, error) {
	var v Version
	var rd sql.NullString
	if err := row.Scan(&v.ID, &v.ProjectID, &v.Name, &v.Description, &rd, &v.Released, &v.CreatedAt); err != nil {
		return nil, err
	}
	v.ReleaseDate = nullStr(rd)
	return &v, nil
}

// versionsFor lists unreleased versions first (by release date), then released ones (newest first).
func (a *App) versionsFor(pid int64) ([]*Version, error) {
	rows, err := a.db.Query(`SELECT `+versionCols+` FROM versions WHERE project_id = ?
		ORDER BY released, CASE WHEN released = 0 THEN COALESCE(release_date, '9999') END, release_date DESC, name COLLATE NOCASE`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Version{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (a *App) versionForUser(u *User, id int64) (*Version, string, error) {
	v, err := scanVersion(a.db.QueryRow(`SELECT `+versionCols+` FROM versions WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", errNotFound
	}
	if err != nil {
		return nil, "", err
	}
	role, err := a.roleForProjectID(u, v.ProjectID)
	if err != nil {
		return nil, "", err
	}
	if role == "" {
		return nil, "", errNotFound
	}
	return v, role, nil
}

func cleanVersionName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", badRequest("version name required")
	}
	if len(s) > 60 {
		return "", badRequest("version name too long (max 60)")
	}
	return s, nil
}

func checkVersion(q querier, pid int64, vid *int64) error {
	if vid == nil {
		return nil
	}
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM versions WHERE id = ? AND project_id = ?`, *vid, pid).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return badRequest("invalid version")
	}
	return nil
}

func versionName(q querier, id *int64) string {
	return nameOf(q, `SELECT name FROM versions WHERE id = ?`, id)
}

func (a *App) createVersion(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canEdit(p.Role) {
		return errForbidden
	}
	var in struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		ReleaseDate *string `json:"release_date"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	name, err := cleanVersionName(in.Name)
	if err != nil {
		return err
	}
	rd, err := validDate(in.ReleaseDate)
	if err != nil {
		return err
	}
	if err := tooLong(in.Description, maxMediumText, "description"); err != nil {
		return err
	}
	res, err := a.db.Exec(`INSERT INTO versions (project_id, name, description, release_date, created_at) VALUES (?, ?, ?, ?, ?)`,
		p.ID, name, strings.TrimSpace(in.Description), rd, nowStr())
	if isUniqueErr(err) {
		return errStatus(409, "version_exists", "a version with this name already exists")
	}
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	a.hub.publish(p.ID, Event{Type: "project", ActorID: u.ID})
	v, _, err := a.versionForUser(u, id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, v)
	return nil
}

func (a *App) updateVersion(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	v, role, err := a.versionForUser(u, id)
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
	if x, ok := raw["name"]; ok {
		var s string
		_ = json.Unmarshal(x, &s)
		if v.Name, err = cleanVersionName(s); err != nil {
			return err
		}
	}
	if x, ok := raw["description"]; ok {
		var s string
		_ = json.Unmarshal(x, &s)
		v.Description = strings.TrimSpace(s)
		if err := tooLong(v.Description, maxMediumText, "description"); err != nil {
			return err
		}
	}
	if x, ok := raw["release_date"]; ok {
		var d *string
		_ = json.Unmarshal(x, &d)
		if v.ReleaseDate, err = validDate(d); err != nil {
			return err
		}
	}
	if x, ok := raw["released"]; ok {
		if json.Unmarshal(x, &v.Released) != nil {
			return badRequest("released must be a boolean")
		}
	}
	_, err = a.db.Exec(`UPDATE versions SET name = ?, description = ?, release_date = ?, released = ? WHERE id = ?`,
		v.Name, v.Description, v.ReleaseDate, v.Released, v.ID)
	if isUniqueErr(err) {
		return errStatus(409, "version_exists", "a version with this name already exists")
	}
	if err != nil {
		return err
	}
	a.hub.publish(v.ProjectID, Event{Type: "project", ActorID: u.ID})
	writeJSON(w, 200, v)
	return nil
}

func (a *App) deleteVersion(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	v, role, err := a.versionForUser(u, id)
	if err != nil {
		return err
	}
	if !canManage(role) {
		return errForbidden
	}
	// issues.version_id is ON DELETE SET NULL.
	if _, err := a.db.Exec(`DELETE FROM versions WHERE id = ?`, v.ID); err != nil {
		return err
	}
	a.hub.publish(v.ProjectID, Event{Type: "project", ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}
