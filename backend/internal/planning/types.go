package planning

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store"
)

// Issue types (Task, Bug, Story …): configured per project by its owners. An issue has at most
// one; new issues get the project's default type. Deleting a type leaves its issues without one.

// TypeIcons is the fixed icon set an issue type can use (see domain.TypeIcons).
var TypeIcons = domain.TypeIcons

// ValidIcon reports whether s is an icon of the fixed set.
func ValidIcon(s string) bool { return slices.Contains(TypeIcons, s) }

// DefaultTypes are the types every new project starts with (the first one is the default).
func DefaultTypes(lang string) []domain.IssueType {
	task := "Aufgabe"
	if lang == "en" {
		task = "Task"
	}
	return []domain.IssueType{
		{Name: task, Icon: "task", Color: "blue", IsDefault: true},
		{Name: "Bug", Icon: "bug", Color: "red"},
		{Name: "Story", Icon: "story", Color: "green"},
	}
}

// InsertDefaultTypes creates the default types for a new project.
func InsertDefaultTypes(q store.Querier, pid int64, lang string) error {
	for i, t := range DefaultTypes(lang) {
		if _, err := q.Exec(`INSERT INTO issue_types (project_id, name, icon, color, position, is_default, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			pid, t.Name, t.Icon, t.Color, i, t.IsDefault, store.Now()); err != nil {
			return err
		}
	}
	return nil
}

// GuessTypeIcon picks an icon for a type known only by name (imports).
func GuessTypeIcon(name string) (icon, color string) {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "bug") || strings.Contains(n, "fehler") || strings.Contains(n, "defect"):
		return "bug", "red"
	case strings.Contains(n, "story"):
		return "story", "green"
	case strings.Contains(n, "epic"):
		return "epic", "purple"
	case strings.Contains(n, "feature"):
		return "feature", "teal"
	case strings.Contains(n, "improvement") || strings.Contains(n, "verbesserung"):
		return "improvement", "orange"
	case strings.Contains(n, "question") || strings.Contains(n, "frage") || strings.Contains(n, "support"):
		return "question", "yellow"
	case strings.Contains(n, "milestone") || strings.Contains(n, "meilenstein") || strings.Contains(n, "phase"):
		return "chore", "gray"
	}
	return "task", "blue"
}

// CleanTypeName normalizes whitespace and validates an issue type name.
func CleanTypeName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", httpx.BadRequest("type name required")
	}
	if len([]rune(s)) > 30 {
		return "", httpx.BadRequest("type name too long (max 30)")
	}
	return s, nil
}

const typeCols = `id, project_id, name, icon, color, position, is_default`

func scanType(row interface{ Scan(...any) error }) (*domain.IssueType, error) {
	var t domain.IssueType
	if err := row.Scan(&t.ID, &t.ProjectID, &t.Name, &t.Icon, &t.Color, &t.Position, &t.IsDefault); err != nil {
		return nil, err
	}
	return &t, nil
}

// TypesFor lists a project's issue types in their order.
func TypesFor(q store.Querier, pid int64) ([]*domain.IssueType, error) {
	rows, err := q.Query(`SELECT `+typeCols+` FROM issue_types WHERE project_id = ? ORDER BY position, id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.IssueType{}
	for rows.Next() {
		t, err := scanType(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DefaultTypeID returns the project's default type (nil when it has none).
func DefaultTypeID(q store.Querier, pid int64) *int64 {
	var id int64
	if q.QueryRow(`SELECT id FROM issue_types WHERE project_id = ? ORDER BY is_default DESC, position, id LIMIT 1`, pid).Scan(&id) != nil {
		return nil
	}
	return &id
}

// CheckType verifies that tid (if set) is an issue type of project pid.
func CheckType(q store.Querier, pid int64, tid *int64) error {
	if tid == nil {
		return nil
	}
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM issue_types WHERE id = ? AND project_id = ?`, *tid, pid).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return httpx.BadRequest("invalid issue type")
	}
	return nil
}

// TypeName returns a type's name, or "" for nil/unknown ids.
func TypeName(q store.Querier, id *int64) string {
	return store.ScalarString(q, `SELECT name FROM issue_types WHERE id = ?`, id)
}

func (svc *Service) typeForUser(u *domain.User, id int64) (*domain.IssueType, string, error) {
	t, err := scanType(svc.DB.QueryRow(`SELECT `+typeCols+` FROM issue_types WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", httpx.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	role, err := svc.Auth.Role(u, t.ProjectID)
	if err != nil {
		return nil, "", err
	}
	if role == "" {
		return nil, "", httpx.ErrNotFound
	}
	return t, role, nil
}

var errTypeExists = httpx.NewError(409, "type_exists", "an issue type with this name already exists")

// MakeDefaultType makes type id the default of project pid and clears the flag of the others.
func MakeDefaultType(q store.Querier, pid, id int64) error {
	_, err := q.Exec(`UPDATE issue_types SET is_default = (id = ?) WHERE project_id = ?`, id, pid)
	return err
}

// CreateType serves POST /api/projects/{key}/issue-types (owners).
func (svc *Service) CreateType(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Name      string `json:"name"`
		Icon      string `json:"icon"`
		Color     string `json:"color"`
		IsDefault bool   `json:"is_default"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	name, err := CleanTypeName(in.Name)
	if err != nil {
		return err
	}
	gi, gc := GuessTypeIcon(name)
	if in.Icon == "" {
		in.Icon = gi
	}
	if in.Color == "" {
		in.Color = gc
	}
	if !ValidIcon(in.Icon) {
		return httpx.BadRequest("invalid icon")
	}
	if !ValidColor(in.Color) {
		return httpx.BadRequest("invalid color")
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var pos, n int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position), -1) + 1, COUNT(*) FROM issue_types WHERE project_id = ?`, p.ID).Scan(&pos, &n); err != nil {
		return err
	}
	res, err := tx.Exec(`INSERT INTO issue_types (project_id, name, icon, color, position, is_default, created_at) VALUES (?, ?, ?, ?, ?, 0, ?)`,
		p.ID, name, in.Icon, in.Color, pos, clock.Stamp(svc.Clock))
	if store.IsUniqueErr(err) {
		return errTypeExists
	}
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	if in.IsDefault || n == 0 {
		if err := MakeDefaultType(tx, p.ID, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	t, _, err := svc.typeForUser(u, id)
	if err != nil {
		return err
	}
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 201, t)
	return nil
}

// UpdateType serves PATCH /api/issue-types/{id}: name, icon, colour, position, default (owners).
func (svc *Service) UpdateType(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	t, role, err := svc.typeForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanManage(role) {
		return httpx.ErrForbidden
	}
	var raw map[string]json.RawMessage
	if err := httpx.Decode(r, &raw); err != nil {
		return err
	}
	if x, ok := raw["name"]; ok {
		var s string
		_ = json.Unmarshal(x, &s)
		if t.Name, err = CleanTypeName(s); err != nil {
			return err
		}
	}
	if x, ok := raw["icon"]; ok {
		var s string
		_ = json.Unmarshal(x, &s)
		if !ValidIcon(s) {
			return httpx.BadRequest("invalid icon")
		}
		t.Icon = s
	}
	if x, ok := raw["color"]; ok {
		var s string
		_ = json.Unmarshal(x, &s)
		if !ValidColor(s) {
			return httpx.BadRequest("invalid color")
		}
		t.Color = s
	}
	if x, ok := raw["position"]; ok {
		if json.Unmarshal(x, &t.Position) != nil {
			return httpx.BadRequest("position must be a number")
		}
	}
	makeDef := false
	if x, ok := raw["is_default"]; ok {
		if json.Unmarshal(x, &makeDef) != nil {
			return httpx.BadRequest("is_default must be a boolean")
		}
		if !makeDef && t.IsDefault {
			return httpx.BadRequest("choose another type as default instead")
		}
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`UPDATE issue_types SET name = ?, icon = ?, color = ?, position = ? WHERE id = ?`, t.Name, t.Icon, t.Color, t.Position, t.ID)
	if store.IsUniqueErr(err) {
		return errTypeExists
	}
	if err != nil {
		return err
	}
	if makeDef {
		if err := MakeDefaultType(tx, t.ProjectID, t.ID); err != nil {
			return err
		}
		t.IsDefault = true
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(t.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, t)
	return nil
}

// DeleteType serves DELETE /api/issue-types/{id}; its issues keep no type (owners).
func (svc *Service) DeleteType(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	t, role, err := svc.typeForUser(u, id)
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
	// issues.type_id is ON DELETE SET NULL.
	if _, err := tx.Exec(`DELETE FROM issue_types WHERE id = ?`, t.ID); err != nil {
		return err
	}
	if t.IsDefault { // another type becomes the default
		if next := DefaultTypeID(tx, t.ProjectID); next != nil {
			if err := MakeDefaultType(tx, t.ProjectID, *next); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(t.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}
