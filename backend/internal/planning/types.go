package planning

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

const typeCols = `id, project_id, name, icon, color, position, is_default, is_epic`

func scanType(row interface{ Scan(...any) error }) (*domain.IssueType, error) {
	var t domain.IssueType
	if err := row.Scan(&t.ID, &t.ProjectID, &t.Name, &t.Icon, &t.Color, &t.Position, &t.IsDefault, &t.IsEpic); err != nil {
		return nil, err
	}
	return &t, nil
}

// TypesFor lists a project's issue types in their order.
func TypesFor(q store.Querier, pid int64) ([]*domain.IssueType, error) {
	return store.ScanAll(q, scanType, `SELECT `+typeCols+` FROM issue_types WHERE project_id = ? ORDER BY position, id`, pid)
}

// DefaultTypeID returns the project's default type (nil when it has none); never the epic type.
func DefaultTypeID(q store.Querier, pid int64) *int64 {
	var id int64
	if q.QueryRow(`SELECT id FROM issue_types WHERE project_id = ? AND is_epic = 0 ORDER BY is_default DESC, position, id LIMIT 1`, pid).Scan(&id) != nil {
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
	return itemForUser(svc, u, svc.DB.QueryRow(`SELECT `+typeCols+` FROM issue_types WHERE id = ?`, id), scanType, func(t *domain.IssueType) int64 { return t.ProjectID })
}

var errTypeExists = httpx.NewError(409, "type_exists", "an issue type with this name already exists")

var errEpicDefault = httpx.NewError(400, "epic_default", "the default type cannot be the epic type")

// IsEpicType reports whether tid is an epic type (false for nil).
func IsEpicType(q store.Querier, tid *int64) (bool, error) {
	if tid == nil {
		return false, nil
	}
	var epic bool
	err := q.QueryRow(`SELECT is_epic FROM issue_types WHERE id = ?`, *tid).Scan(&epic)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return epic, err
}

// EpicTypeID returns the project's epic type (nil when it has none).
func EpicTypeID(q store.Querier, pid int64) *int64 {
	var id int64
	if q.QueryRow(`SELECT id FROM issue_types WHERE project_id = ? AND is_epic = 1`, pid).Scan(&id) != nil {
		return nil
	}
	return &id
}

// The bulk changes below are recorded on each issue they touch, like a change in the issue panel.
const epicKeyOf = `(SELECT p.key || '-' || e.number FROM issues e JOIN projects p ON p.id = e.project_id WHERE e.id = %s)`

func logBulk(q store.Querier, userID int64, field, oldExpr, newExpr, from string, args ...any) error {
	// Placeholders in order: user, field, time, then those of oldExpr/newExpr and from (args).
	_, err := q.Exec(`INSERT INTO activities (issue_id, user_id, action, field, created_at, old_value, new_value)
		SELECT i.id, ?, 'updated', ?, ?, `+oldExpr+`, `+newExpr+` `+from, append([]any{userID, field, store.Now()}, args...)...)
	return err
}

// releaseEpics is called when the issues of type typeID stop being epics: their issues leave
// them and their roadmap dates go.
func releaseEpics(q store.Querier, typeID, userID int64) error {
	if err := logBulk(q, userID, "epic", fmt.Sprintf(epicKeyOf, "i.epic_id"), "''",
		`FROM issues i WHERE i.epic_id IN (SELECT id FROM issues WHERE type_id = ?)`, typeID); err != nil {
		return err
	}
	if _, err := q.Exec(`UPDATE issues SET epic_id = NULL WHERE epic_id IN (SELECT id FROM issues WHERE type_id = ?)`, typeID); err != nil {
		return err
	}
	for _, col := range []string{"start_date", "target_date"} {
		if err := logBulk(q, userID, col, "i."+col, "''", `FROM issues i WHERE i.type_id = ? AND i.`+col+` IS NOT NULL`, typeID); err != nil {
			return err
		}
	}
	if err := logBulk(q, userID, "start_after_release", "'on'", "''", `FROM issues i WHERE i.type_id = ? AND i.start_after_release = 1`, typeID); err != nil {
		return err
	}
	if _, err := q.Exec(`UPDATE issues SET start_date = NULL, target_date = NULL, start_after_release = 0 WHERE type_id = ?`, typeID); err != nil {
		return err
	}
	// Only epics are customer tickets.
	if err := logBulk(q, userID, "customer", "(SELECT name FROM customers WHERE id = i.customer_id)", "''",
		`FROM issues i WHERE i.type_id = ? AND i.customer_id IS NOT NULL`, typeID); err != nil {
		return err
	}
	if _, err := q.Exec(`DELETE FROM issue_contacts WHERE issue_id IN (SELECT id FROM issues WHERE type_id = ?)`, typeID); err != nil {
		return err
	}
	_, err := q.Exec(`UPDATE issues SET customer_id = NULL WHERE type_id = ?`, typeID)
	return err
}

var errEpicTypeConflict = httpx.NewError(409, "epic_type_conflict", "issues of this type are subtasks or have subtasks; epics cannot be either")

// openSprint matches issues in a planned or active sprint (a closed sprint is history an epic may keep).
const openSprint = `i.sprint_id IN (SELECT id FROM sprints WHERE state != 'closed')`

// becomeEpics is called when the issues of type typeID become epics: they leave their open sprint
// and their epic. Subtasks (and issues with subtasks) cannot be epics, so their presence refuses
// the change.
func becomeEpics(q store.Querier, typeID, userID int64) error {
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM issues i WHERE i.type_id = ? AND (i.parent_id IS NOT NULL OR EXISTS (SELECT 1 FROM issues c WHERE c.parent_id = i.id))`, typeID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return errEpicTypeConflict
	}
	if err := logBulk(q, userID, "sprint", `(SELECT name FROM sprints WHERE id = i.sprint_id)`, "''",
		`FROM issues i WHERE i.type_id = ? AND `+openSprint, typeID); err != nil {
		return err
	}
	if err := logBulk(q, userID, "epic", fmt.Sprintf(epicKeyOf, "i.epic_id"), "''",
		`FROM issues i WHERE i.type_id = ? AND i.epic_id IS NOT NULL`, typeID); err != nil {
		return err
	}
	if _, err := q.Exec(`UPDATE issues AS i SET sprint_id = NULL WHERE i.type_id = ? AND `+openSprint, typeID); err != nil {
		return err
	}
	_, err := q.Exec(`UPDATE issues SET epic_id = NULL WHERE type_id = ?`, typeID)
	return err
}

// linkedEpic finds, for issue i, the epic (type typeID) of its oldest "relates" link.
const linkedEpic = `(SELECT e.id FROM issue_links l JOIN issues e ON e.id = CASE WHEN l.source_id = i.id THEN l.target_id ELSE l.source_id END
	WHERE l.type = 'relates' AND (l.source_id = i.id OR l.target_id = i.id) AND e.type_id = ? AND e.project_id = i.project_id ORDER BY l.id LIMIT 1)`

// adoptable matches the top-level non-epics without an epic of project ? that a linked epic would adopt.
const adoptable = `i.project_id = ? AND i.epic_id IS NULL AND i.parent_id IS NULL AND (i.type_id IS NULL OR i.type_id != ?) AND ` + linkedEpic + ` IS NOT NULL`

// AdoptEpicLinks turns "relates" links between the epics of type typeID and other top-level issues
// without an epic into epic membership (imports used to model epics that way). The links stay.
// It returns the number of issues that joined an epic.
func AdoptEpicLinks(q store.Querier, pid, typeID, userID int64) (int64, error) {
	if err := logBulk(q, userID, "epic", "''", fmt.Sprintf(epicKeyOf, linkedEpic),
		`FROM issues i WHERE `+adoptable, typeID, pid, typeID, typeID); err != nil {
		return 0, err
	}
	res, err := q.Exec(`UPDATE issues AS i SET epic_id = `+linkedEpic+` WHERE `+adoptable, typeID, pid, typeID, typeID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// setEpicType makes type id the project's epic type (or, with on=false, leaves the project without
// one) and brings the issues in line.
func setEpicType(q store.Querier, pid, id int64, on bool, userID int64) error {
	if prev := EpicTypeID(q, pid); prev != nil && (*prev != id || !on) {
		if err := releaseEpics(q, *prev, userID); err != nil {
			return err
		}
	}
	if _, err := q.Exec(`UPDATE issue_types SET is_epic = (id = ? AND ?) WHERE project_id = ?`, id, on, pid); err != nil {
		return err
	}
	if on {
		return becomeEpics(q, id, userID)
	}
	return nil
}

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
		IsEpic    bool   `json:"is_epic"`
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
	if in.IsEpic {
		if in.IsDefault || n == 0 {
			return errEpicDefault
		}
		if err := setEpicType(tx, p.ID, id, true, u.ID); err != nil {
			return err
		}
	} else if in.IsDefault || n == 0 {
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

// UpdateType serves PATCH /api/issue-types/{id}: name, icon, colour, position, default and epic
// (owners). With is_epic true, "adopt_links": true also turns the "relates" links between the epics
// and other issues into epic membership.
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
	var epic *bool
	if x, ok := raw["is_epic"]; ok {
		if json.Unmarshal(x, &epic) != nil || epic == nil {
			return httpx.BadRequest("is_epic must be a boolean")
		}
	}
	adopt := false
	if x, ok := raw["adopt_links"]; ok && json.Unmarshal(x, &adopt) != nil {
		return httpx.BadRequest("adopt_links must be a boolean")
	}
	willBeEpic := t.IsEpic
	if epic != nil {
		willBeEpic = *epic
	}
	if willBeEpic && (makeDef || t.IsDefault) {
		return errEpicDefault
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
	issuesChanged := false
	if epic != nil && *epic != t.IsEpic {
		if err := setEpicType(tx, t.ProjectID, t.ID, *epic, u.ID); err != nil {
			return err
		}
		t.IsEpic, issuesChanged = *epic, true
	}
	if adopt && t.IsEpic {
		n, err := AdoptEpicLinks(tx, t.ProjectID, t.ID, u.ID)
		if err != nil {
			return err
		}
		issuesChanged = issuesChanged || n > 0
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(t.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	if issuesChanged {
		svc.Events.Publish(t.ProjectID, realtime.Event{Type: realtime.TypeIssue, ActorID: u.ID})
	}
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
	if t.IsEpic { // its issues stop being epics
		if err := releaseEpics(tx, t.ID, u.ID); err != nil {
			return err
		}
	}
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
	if t.IsEpic {
		svc.Events.Publish(t.ProjectID, realtime.Event{Type: realtime.TypeIssue, ActorID: u.ID})
	}
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}
