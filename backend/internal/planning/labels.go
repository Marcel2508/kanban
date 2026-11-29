package planning

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"kanban/internal/access"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store"
)

// Labels: coloured tags per project. Members create and rename them (also inline from the
// issue panel); deleting one (it disappears from every issue) is for project owners.

// LabelColors is the fixed palette (see domain.LabelColors).
var LabelColors = domain.LabelColors

// MaxLabelName is the longest label name accepted.
const MaxLabelName = 40

// ValidColor reports whether c is a colour of the palette.
func ValidColor(c string) bool { return slices.Contains(LabelColors, c) }

// NextLabelColor is the colour a new label of project pid gets when none is chosen: the
// palette in order, so neighbouring labels differ.
func NextLabelColor(q store.Querier, pid int64) (string, error) {
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM labels WHERE project_id = ?`, pid).Scan(&n); err != nil {
		return "", err
	}
	return LabelColors[n%len(LabelColors)], nil
}

// CleanLabelName normalizes whitespace and validates a label name.
func CleanLabelName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", httpx.BadRequest("label name required")
	}
	if len([]rune(s)) > MaxLabelName {
		return "", httpx.BadRequest("label name too long (max 40)")
	}
	return s, nil
}

func scanLabel(row interface{ Scan(...any) error }) (*domain.Label, error) {
	var l domain.Label
	if err := row.Scan(&l.ID, &l.ProjectID, &l.Name, &l.Color); err != nil {
		return nil, err
	}
	return &l, nil
}

// LabelsFor lists a project's labels by name.
func LabelsFor(q store.Querier, pid int64) ([]*domain.Label, error) {
	rows, err := q.Query(`SELECT id, project_id, name, color FROM labels WHERE project_id = ? ORDER BY name COLLATE NOCASE, id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Label{}
	for rows.Next() {
		l, err := scanLabel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// CheckLabels verifies that every id is a label of project pid and returns them de-duplicated
// and sorted.
func CheckLabels(q store.Querier, pid int64, ids []int64) ([]int64, error) {
	seen := map[int64]bool{}
	out := []int64{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		var n int
		if err := q.QueryRow(`SELECT COUNT(*) FROM labels WHERE id = ? AND project_id = ?`, id, pid).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, httpx.BadRequest("invalid label")
		}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

// LabelNames returns the names of the given labels, sorted and comma-separated (history entries).
func LabelNames(q store.Querier, ids []int64) string {
	names := []string{}
	for _, id := range ids {
		var s string
		if q.QueryRow(`SELECT name FROM labels WHERE id = ?`, id).Scan(&s) == nil {
			names = append(names, s)
		}
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	return strings.Join(names, ", ")
}

// ParseLabelIDs turns the comma-separated id list of a GROUP_CONCAT into a sorted slice.
func ParseLabelIDs(s string) []int64 {
	out := []int64{}
	for _, p := range strings.Split(s, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (svc *Service) labelForUser(u *domain.User, id int64) (*domain.Label, string, error) {
	l, err := scanLabel(svc.DB.QueryRow(`SELECT id, project_id, name, color FROM labels WHERE id = ?`, id))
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
	return l, role, nil
}

var errLabelExists = httpx.NewError(409, "label_exists", "a label with this name already exists")

// CreateLabel serves POST /api/projects/{key}/labels (members).
func (svc *Service) CreateLabel(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(p.Role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	name, err := CleanLabelName(in.Name)
	if err != nil {
		return err
	}
	if in.Color == "" {
		if in.Color, err = NextLabelColor(svc.DB, p.ID); err != nil {
			return err
		}
	} else if !ValidColor(in.Color) {
		return httpx.BadRequest("invalid color")
	}
	res, err := svc.DB.Exec(`INSERT INTO labels (project_id, name, color, created_at) VALUES (?, ?, ?, ?)`, p.ID, name, in.Color, clock.Stamp(svc.Clock))
	if store.IsUniqueErr(err) {
		return errLabelExists
	}
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 201, domain.Label{ID: id, ProjectID: p.ID, Name: name, Color: in.Color})
	return nil
}

// UpdateLabel serves PATCH /api/labels/{id}: rename and/or recolour (members).
func (svc *Service) UpdateLabel(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	l, role, err := svc.labelForUser(u, id)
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
		if l.Name, err = CleanLabelName(s); err != nil {
			return err
		}
	}
	if x, ok := raw["color"]; ok {
		var c string
		_ = json.Unmarshal(x, &c)
		if !ValidColor(c) {
			return httpx.BadRequest("invalid color")
		}
		l.Color = c
	}
	_, err = svc.DB.Exec(`UPDATE labels SET name = ?, color = ? WHERE id = ?`, l.Name, l.Color, l.ID)
	if store.IsUniqueErr(err) {
		return errLabelExists
	}
	if err != nil {
		return err
	}
	svc.Events.Publish(l.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, l)
	return nil
}

// DeleteLabel serves DELETE /api/labels/{id}; it disappears from every issue (owners).
func (svc *Service) DeleteLabel(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	l, role, err := svc.labelForUser(u, id)
	if err != nil {
		return err
	}
	if !access.CanManage(role) {
		return httpx.ErrForbidden
	}
	// issue_labels rows go with it (ON DELETE CASCADE).
	if _, err := svc.DB.Exec(`DELETE FROM labels WHERE id = ?`, l.ID); err != nil {
		return err
	}
	svc.Events.Publish(l.ProjectID, realtime.Event{Type: realtime.TypeProject, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}
