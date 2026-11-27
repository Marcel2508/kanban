package planning

import (
	"database/sql"
	"encoding/json"
	"errors"
	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"net/http"
	"strings"
)

// Versions ("fix versions"): per-project release targets an issue can be assigned to.

// VersionCols is the column list ScanVersion expects.
const VersionCols = `id, project_id, name, description, release_date, released, created_at`

// ScanVersion scans one row selected with VersionCols.
func ScanVersion(row interface{ Scan(...any) error }) (*domain.Version, error) {
	var v domain.Version
	var rd sql.NullString
	if err := row.Scan(&v.ID, &v.ProjectID, &v.Name, &v.Description, &rd, &v.Released, &v.CreatedAt); err != nil {
		return nil, err
	}
	v.ReleaseDate = store.NullStr(rd)
	return &v, nil
}

// VersionsFor lists unreleased versions first (by release date), then released ones (newest first).
func VersionsFor(q store.Querier, pid int64) ([]*domain.Version, error) {
	rows, err := q.Query(`SELECT `+VersionCols+` FROM versions WHERE project_id = ?
		ORDER BY released, CASE WHEN released = 0 THEN COALESCE(release_date, '9999') END, release_date DESC, name COLLATE NOCASE`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Version{}
	for rows.Next() {
		v, err := ScanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (svc *Service) versionForUser(u *domain.User, id int64) (*domain.Version, string, error) {
	v, err := ScanVersion(svc.DB.QueryRow(`SELECT `+VersionCols+` FROM versions WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", httpx.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	role, err := svc.Auth.Role(u, v.ProjectID)
	if err != nil {
		return nil, "", err
	}
	if role == "" {
		return nil, "", httpx.ErrNotFound
	}
	return v, role, nil
}

// CleanVersionName normalizes whitespace and validates a version name.
func CleanVersionName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", httpx.BadRequest("version name required")
	}
	if len(s) > 60 {
		return "", httpx.BadRequest("version name too long (max 60)")
	}
	return s, nil
}

// CheckVersion verifies that vid (if set) is a version of project pid.
func CheckVersion(q store.Querier, pid int64, vid *int64) error {
	if vid == nil {
		return nil
	}
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM versions WHERE id = ? AND project_id = ?`, *vid, pid).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return httpx.BadRequest("invalid version")
	}
	return nil
}

// VersionName returns a version's name, or "" for nil/unknown ids.
func VersionName(q store.Querier, id *int64) string {
	return store.ScalarString(q, `SELECT name FROM versions WHERE id = ?`, id)
}

// CreateVersion creates a release target (members).
func (svc *Service) CreateVersion(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(p.Role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		ReleaseDate *string `json:"release_date"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	name, err := CleanVersionName(in.Name)
	if err != nil {
		return err
	}
	rd, err := ValidDate(in.ReleaseDate)
	if err != nil {
		return err
	}
	if err := textx.TooLong(in.Description, textx.MaxMediumText, "description"); err != nil {
		return err
	}
	res, err := svc.DB.Exec(`INSERT INTO versions (project_id, name, description, release_date, created_at) VALUES (?, ?, ?, ?, ?)`,
		p.ID, name, strings.TrimSpace(in.Description), rd, clock.Stamp(svc.Clock))
	if store.IsUniqueErr(err) {
		return httpx.NewError(409, "version_exists", "a version with this name already exists")
	}
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	v, _, err := svc.versionForUser(u, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 201, v)
	return nil
}

// UpdateVersion edits a version (members).
func (svc *Service) UpdateVersion(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	v, role, err := svc.versionForUser(u, id)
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
	if x, ok := raw["name"]; ok {
		var s string
		_ = json.Unmarshal(x, &s)
		if v.Name, err = CleanVersionName(s); err != nil {
			return err
		}
	}
	if x, ok := raw["description"]; ok {
		var s string
		_ = json.Unmarshal(x, &s)
		v.Description = strings.TrimSpace(s)
		if err := textx.TooLong(v.Description, textx.MaxMediumText, "description"); err != nil {
			return err
		}
	}
	if x, ok := raw["release_date"]; ok {
		var d *string
		_ = json.Unmarshal(x, &d)
		if v.ReleaseDate, err = ValidDate(d); err != nil {
			return err
		}
	}
	if x, ok := raw["released"]; ok {
		if json.Unmarshal(x, &v.Released) != nil {
			return httpx.BadRequest("released must be a boolean")
		}
	}
	_, err = svc.DB.Exec(`UPDATE versions SET name = ?, description = ?, release_date = ?, released = ? WHERE id = ?`,
		v.Name, v.Description, v.ReleaseDate, v.Released, v.ID)
	if store.IsUniqueErr(err) {
		return httpx.NewError(409, "version_exists", "a version with this name already exists")
	}
	if err != nil {
		return err
	}
	svc.Events.Publish(v.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, v)
	return nil
}

// DeleteVersion deletes a version; issues keep no version.
func (svc *Service) DeleteVersion(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	v, role, err := svc.versionForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanManage(role) {
		return httpx.ErrForbidden
	}
	// issues.version_id is ON DELETE SET NULL.
	if _, err := svc.DB.Exec(`DELETE FROM versions WHERE id = ?`, v.ID); err != nil {
		return err
	}
	svc.Events.Publish(v.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}
