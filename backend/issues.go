package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

type IssueSummary struct {
	ID              int64    `json:"id"`
	ProjectID       int64    `json:"project_id"`
	Number          int64    `json:"number"`
	Key             string   `json:"key"`
	Title           string   `json:"title"`
	LaneID          int64    `json:"lane_id"`
	SprintID        *int64   `json:"sprint_id"`
	ParentID        *int64   `json:"parent_id"`
	ParentKey       *string  `json:"parent_key"`
	Priority        string   `json:"priority"`
	AssigneeID      *int64   `json:"assignee_id"`
	ReporterID      *int64   `json:"reporter_id"`
	Rank            float64  `json:"rank"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
	SubtaskCount    int      `json:"subtask_count"`
	SubtaskDone     int      `json:"subtask_done"`
	CommentCount    int      `json:"comment_count"`
	AttachmentCount int      `json:"attachment_count"`
	Estimate        *float64 `json:"estimate"`
	VersionID       *int64   `json:"version_id"`
}

type IssueDetail struct {
	IssueSummary
	Description string         `json:"description"`
	ProjectKey  string         `json:"project_key"`
	Role        string         `json:"role"`
	Subtasks    []IssueSummary `json:"subtasks"`
	Comments    []Comment      `json:"comments"`
	Attachments []Attachment   `json:"attachments"`
	Activities  []Activity     `json:"activities"`
	WatcherIDs  []int64        `json:"watcher_ids"`
}

type Comment struct {
	ID        int64  `json:"id"`
	UserID    *int64 `json:"user_id"`
	UserName  string `json:"user_name"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type Attachment struct {
	ID        int64  `json:"id"`
	UserID    *int64 `json:"user_id"`
	UserName  string `json:"user_name"`
	Filename  string `json:"filename"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
}

type Activity struct {
	ID        int64  `json:"id"`
	UserID    *int64 `json:"user_id"`
	UserName  string `json:"user_name"`
	Action    string `json:"action"`
	Field     string `json:"field"`
	OldValue  string `json:"old_value"`
	NewValue  string `json:"new_value"`
	CreatedAt string `json:"created_at"`
}

// cleanTitle makes titles single-line (they end up in email subjects and list rows) and bounds length.
func cleanTitle(t string) string {
	t = strings.Join(strings.Fields(t), " ")
	if r := []rune(t); len(r) > 300 {
		t = string(r[:300])
	}
	return t
}

var priorities = map[string]bool{"highest": true, "high": true, "medium": true, "low": true, "lowest": true}

const issueSelect = `SELECT i.id, i.project_id, i.number, p.key || '-' || i.number, i.title, i.lane_id, i.sprint_id, i.parent_id,
	(SELECT p.key || '-' || x.number FROM issues x WHERE x.id = i.parent_id),
	i.priority, i.assignee_id, i.reporter_id, i.rank, i.created_at, i.updated_at,
	(SELECT COUNT(*) FROM issues c WHERE c.parent_id = i.id),
	(SELECT COUNT(*) FROM issues c JOIN lanes l ON l.id = c.lane_id WHERE c.parent_id = i.id AND l.is_done = 1),
	(SELECT COUNT(*) FROM comments WHERE issue_id = i.id),
	(SELECT COUNT(*) FROM attachments WHERE issue_id = i.id),
	i.estimate, i.version_id
FROM issues i JOIN projects p ON p.id = i.project_id `

func scanIssue(row interface{ Scan(...any) error }, extra ...any) (*IssueSummary, error) {
	var s IssueSummary
	var sprint, parent, assignee, reporter sql.NullInt64
	var parentKey sql.NullString
	var estimate sql.NullFloat64
	var version sql.NullInt64
	dest := append([]any{&s.ID, &s.ProjectID, &s.Number, &s.Key, &s.Title, &s.LaneID, &sprint, &parent, &parentKey,
		&s.Priority, &assignee, &reporter, &s.Rank, &s.CreatedAt, &s.UpdatedAt,
		&s.SubtaskCount, &s.SubtaskDone, &s.CommentCount, &s.AttachmentCount, &estimate, &version}, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	s.SprintID, s.ParentID, s.AssigneeID, s.ReporterID = nullInt(sprint), nullInt(parent), nullInt(assignee), nullInt(reporter)
	s.ParentKey = nullStr(parentKey)
	s.VersionID = nullInt(version)
	if estimate.Valid {
		v := estimate.Float64
		s.Estimate = &v
	}
	return &s, nil
}

func queryIssues(q querier, where string, args ...any) ([]IssueSummary, error) {
	rows, err := q.Query(issueSelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IssueSummary{}
	for rows.Next() {
		s, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

var issueKeyRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,9})-(\d+)$`)

// issueForUser resolves "KEY-12" and enforces read access.
func (a *App) issueForUser(u *User, key string) (*IssueSummary, string, error) {
	m := issueKeyRe.FindStringSubmatch(key)
	if m == nil {
		return nil, "", errNotFound
	}
	num, _ := strconv.ParseInt(m[2], 10, 64)
	s, err := scanIssue(a.db.QueryRow(issueSelect+`WHERE p.key = ? AND i.number = ?`, strings.ToUpper(m[1]), num))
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

func (a *App) issueByID(q querier, id int64) (*IssueSummary, error) {
	s, err := scanIssue(q.QueryRow(issueSelect+`WHERE i.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	return s, err
}

func (a *App) listIssues(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	where := `WHERE i.project_id = ?`
	if r.URL.Query().Get("include_closed") != "1" {
		where += ` AND (i.sprint_id IS NULL OR i.sprint_id NOT IN (SELECT id FROM sprints WHERE project_id = i.project_id AND state = 'closed'))`
	}
	issues, err := queryIssues(a.db, where+` ORDER BY i.rank, i.id`, p.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, issues)
	return nil
}

// ---------- helpers for names in activity log ----------

func nameOf(q querier, query string, id *int64) string {
	if id == nil {
		return ""
	}
	var s string
	_ = q.QueryRow(query, *id).Scan(&s)
	return s
}

func laneName(q querier, id int64) string {
	return nameOf(q, `SELECT name FROM lanes WHERE id = ?`, &id)
}
func userName(q querier, id *int64) string {
	return nameOf(q, `SELECT name FROM users WHERE id = ?`, id)
}
func sprintName(q querier, id *int64) string {
	return nameOf(q, `SELECT name FROM sprints WHERE id = ?`, id)
}
func issueKeyOf(q querier, id *int64) string {
	return nameOf(q, `SELECT p.key || '-' || i.number FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, id)
}

func addActivity(q querier, issueID, userID int64, action, field, oldV, newV string) error {
	_, err := q.Exec(`INSERT INTO activities (issue_id, user_id, action, field, old_value, new_value, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		issueID, userID, action, field, oldV, newV, nowStr())
	return err
}

func addWatcher(q querier, issueID, userID int64) error {
	_, err := q.Exec(`INSERT OR IGNORE INTO watchers (issue_id, user_id) VALUES (?, ?)`, issueID, userID)
	return err
}

func rawNullableInt(v json.RawMessage) (*int64, error) {
	if string(v) == "null" {
		return nil, nil
	}
	var n int64
	if err := json.Unmarshal(v, &n); err != nil {
		return nil, badRequest("expected integer or null")
	}
	return &n, nil
}

func eqPtr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// validation helpers (all scoped to the issue's project)

func checkLane(q querier, pid, laneID int64) error {
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM lanes WHERE id = ? AND project_id = ?`, laneID, pid).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return badRequest("invalid lane")
	}
	return nil
}

func checkSprint(q querier, pid int64, sprintID *int64) error {
	if sprintID == nil {
		return nil
	}
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM sprints WHERE id = ? AND project_id = ? AND state != 'closed'`, *sprintID, pid).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return badRequest("invalid sprint")
	}
	return nil
}

func (a *App) checkAssignee(pid int64, uid *int64) error {
	if uid == nil {
		return nil
	}
	u, err := a.userByID(a.db, *uid)
	if err != nil {
		return badRequest("invalid assignee")
	}
	role, err := a.roleForProjectID(u, pid)
	if err != nil {
		return err
	}
	if role == "" || !u.IsActive {
		return badRequest("assignee has no access to this project")
	}
	return nil
}

// checkParent validates a parent for issueID (0 for new issues) and returns the parent's sprint.
func checkParent(q querier, pid, issueID, parentID int64) (*int64, error) {
	var ppid int64
	var grand, sprint sql.NullInt64
	err := q.QueryRow(`SELECT project_id, parent_id, sprint_id FROM issues WHERE id = ?`, parentID).Scan(&ppid, &grand, &sprint)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && ppid != pid) {
		return nil, badRequest("invalid parent")
	}
	if err != nil {
		return nil, err
	}
	if parentID == issueID {
		return nil, badRequest("an issue cannot be its own parent")
	}
	if grand.Valid {
		return nil, errStatus(400, "nested_subtask", "subtasks cannot have subtasks")
	}
	if issueID != 0 {
		var children int
		if err := q.QueryRow(`SELECT COUNT(*) FROM issues WHERE parent_id = ?`, issueID).Scan(&children); err != nil {
			return nil, err
		}
		if children > 0 {
			return nil, errStatus(400, "nested_subtask", "an issue with subtasks cannot become a subtask")
		}
	}
	return nullInt(sprint), nil
}

// ---------- ranking ----------

const rankStep = 1024.0

func rankOf(q querier, pid, id int64) (float64, error) {
	var r float64
	err := q.QueryRow(`SELECT rank FROM issues WHERE id = ? AND project_id = ?`, id, pid).Scan(&r)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, badRequest("invalid neighbour issue")
	}
	return r, err
}

// rebalance renumbers all ranks of a project (1024, 2048, …) keeping the current order.
// The order is read completely first, then written; a single correlated UPDATE
// would see partially updated rows and could scramble the order.
func rebalance(q querier, pid int64) error {
	rows, err := q.Query(`SELECT id FROM issues WHERE project_id = ? ORDER BY rank, id`, pid)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := q.Exec(`UPDATE issues SET rank = ? WHERE id = ?`, float64(i+1)*rankStep, id); err != nil {
			return err
		}
	}
	return nil
}

// rankBetween returns a rank that sorts directly after prev and before next.
func rankBetween(q querier, pid int64, prevID, nextID *int64, current float64) (float64, error) {
	for attempt := 0; attempt < 2; attempt++ {
		switch {
		case prevID != nil && nextID != nil:
			pr, err := rankOf(q, pid, *prevID)
			if err != nil {
				return 0, err
			}
			nr, err := rankOf(q, pid, *nextID)
			if err != nil {
				return 0, err
			}
			if nr-pr > 1e-6 {
				return (pr + nr) / 2, nil
			}
			if attempt == 0 {
				if err := rebalance(q, pid); err != nil {
					return 0, err
				}
				continue
			}
			return pr + 1e-7, nil
		case prevID != nil:
			pr, err := rankOf(q, pid, *prevID)
			if err != nil {
				return 0, err
			}
			// Place right after prev; take the midpoint to the following issue if any.
			var nr sql.NullFloat64
			if err := q.QueryRow(`SELECT MIN(rank) FROM issues WHERE project_id = ? AND rank > ?`, pid, pr).Scan(&nr); err != nil {
				return 0, err
			}
			if !nr.Valid {
				return pr + rankStep, nil
			}
			if nr.Float64-pr > 1e-6 {
				return (pr + nr.Float64) / 2, nil
			}
			if attempt == 0 {
				if err := rebalance(q, pid); err != nil {
					return 0, err
				}
				continue
			}
			return pr + 1e-7, nil
		case nextID != nil:
			nr, err := rankOf(q, pid, *nextID)
			if err != nil {
				return 0, err
			}
			var pr sql.NullFloat64
			if err := q.QueryRow(`SELECT MAX(rank) FROM issues WHERE project_id = ? AND rank < ?`, pid, nr).Scan(&pr); err != nil {
				return 0, err
			}
			if !pr.Valid {
				return nr - rankStep, nil
			}
			if nr-pr.Float64 > 1e-6 {
				return (pr.Float64 + nr) / 2, nil
			}
			if attempt == 0 {
				if err := rebalance(q, pid); err != nil {
					return 0, err
				}
				continue
			}
			return nr - 1e-7, nil
		default:
			return current, nil
		}
	}
	return current, nil
}

// ---------- create ----------

func (a *App) createIssue(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canEdit(p.Role) {
		return errForbidden
	}
	var in struct {
		Title       string   `json:"title"`
		Description string   `json:"description"`
		LaneID      *int64   `json:"lane_id"`
		SprintID    *int64   `json:"sprint_id"`
		ParentID    *int64   `json:"parent_id"`
		Priority    string   `json:"priority"`
		AssigneeID  *int64   `json:"assignee_id"`
		Position    string   `json:"position"` // "top" | "bottom"
		Estimate    *float64 `json:"estimate"`
		VersionID   *int64   `json:"version_id"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	in.Title = cleanTitle(in.Title)
	if in.Title == "" {
		return badRequest("title required")
	}
	if err := tooLong(in.Description, maxDescription, "description"); err != nil {
		return err
	}
	if in.Priority == "" {
		in.Priority = "medium"
	}
	if !priorities[in.Priority] {
		return badRequest("invalid priority")
	}
	if err := a.checkAssignee(p.ID, in.AssigneeID); err != nil {
		return err
	}

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if in.LaneID == nil {
		var first int64
		if err := tx.QueryRow(`SELECT id FROM lanes WHERE project_id = ? ORDER BY position, id LIMIT 1`, p.ID).Scan(&first); err != nil {
			return err
		}
		in.LaneID = &first
	} else if err := checkLane(tx, p.ID, *in.LaneID); err != nil {
		return err
	}
	if in.ParentID != nil {
		ps, err := checkParent(tx, p.ID, 0, *in.ParentID)
		if err != nil {
			return err
		}
		in.SprintID = ps
	} else if err := checkSprint(tx, p.ID, in.SprintID); err != nil {
		return err
	}

	var num int64
	if err := tx.QueryRow(`UPDATE projects SET next_number = next_number + 1 WHERE id = ? RETURNING next_number - 1`, p.ID).Scan(&num); err != nil {
		return err
	}
	var rank float64
	if err := validEstimate(in.Estimate); err != nil {
		return err
	}
	if err := checkVersion(tx, p.ID, in.VersionID); err != nil {
		return err
	}
	if in.Position == "top" {
		var m sql.NullFloat64
		_ = tx.QueryRow(`SELECT MIN(rank) FROM issues WHERE project_id = ?`, p.ID).Scan(&m)
		rank = m.Float64 - rankStep
	} else {
		var m sql.NullFloat64
		_ = tx.QueryRow(`SELECT MAX(rank) FROM issues WHERE project_id = ?`, p.ID).Scan(&m)
		rank = m.Float64 + rankStep
	}
	now := nowStr()
	res, err := tx.Exec(`INSERT INTO issues (project_id, number, title, description, lane_id, sprint_id, parent_id, priority, assignee_id, reporter_id, rank, created_at, updated_at, estimate, version_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, num, in.Title, in.Description, *in.LaneID, in.SprintID, in.ParentID, in.Priority, in.AssigneeID, u.ID, rank, now, now, in.Estimate, in.VersionID)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	if err := addActivity(tx, id, u.ID, "created", "", "", ""); err != nil {
		return err
	}
	if err := addWatcher(tx, id, u.ID); err != nil {
		return err
	}
	if in.AssigneeID != nil {
		if err := addWatcher(tx, id, *in.AssigneeID); err != nil {
			return err
		}
	}
	if in.ParentID != nil {
		_ = addActivity(tx, *in.ParentID, u.ID, "subtask_added", "", "", p.Key+"-"+strconv.FormatInt(num, 10))
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	issue, err := a.issueByID(a.db, id)
	if err != nil {
		return err
	}
	a.hub.publish(p.ID, Event{Type: "issue", IssueKey: issue.Key, ActorID: u.ID})
	if in.AssigneeID != nil {
		a.notify(notification{Kind: "assigned", IssueID: id, ActorID: u.ID, Recipients: []int64{*in.AssigneeID}})
	}
	writeJSON(w, 201, issue)
	return nil
}

// ---------- detail ----------

func (a *App) issueDetail(s *IssueSummary, role string) (*IssueDetail, error) {
	d := &IssueDetail{IssueSummary: *s, Role: role}
	if err := a.db.QueryRow(`SELECT i.description, p.key FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, s.ID).Scan(&d.Description, &d.ProjectKey); err != nil {
		return nil, err
	}
	var err error
	if d.Subtasks, err = queryIssues(a.db, `WHERE i.parent_id = ? ORDER BY i.rank, i.id`, s.ID); err != nil {
		return nil, err
	}

	d.Comments = []Comment{}
	rows, err := a.db.Query(`SELECT c.id, c.user_id, COALESCE(u.name, ''), c.body, c.created_at, c.updated_at FROM comments c LEFT JOIN users u ON u.id = c.user_id WHERE c.issue_id = ? ORDER BY c.created_at, c.id`, s.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c Comment
		var uid sql.NullInt64
		if err := rows.Scan(&c.ID, &uid, &c.UserName, &c.Body, &c.CreatedAt, &c.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		c.UserID = nullInt(uid)
		d.Comments = append(d.Comments, c)
	}
	rows.Close()

	d.Attachments = []Attachment{}
	rows, err = a.db.Query(`SELECT a.id, a.user_id, COALESCE(u.name, ''), a.filename, a.mime, a.size, a.created_at FROM attachments a LEFT JOIN users u ON u.id = a.user_id WHERE a.issue_id = ? ORDER BY a.created_at, a.id`, s.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var at Attachment
		var uid sql.NullInt64
		if err := rows.Scan(&at.ID, &uid, &at.UserName, &at.Filename, &at.Mime, &at.Size, &at.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		at.UserID = nullInt(uid)
		d.Attachments = append(d.Attachments, at)
	}
	rows.Close()

	d.Activities = []Activity{}
	rows, err = a.db.Query(`SELECT a.id, a.user_id, COALESCE(u.name, ''), a.action, a.field, a.old_value, a.new_value, a.created_at FROM activities a LEFT JOIN users u ON u.id = a.user_id WHERE a.issue_id = ? ORDER BY a.created_at DESC, a.id DESC LIMIT 200`, s.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ac Activity
		var uid sql.NullInt64
		if err := rows.Scan(&ac.ID, &uid, &ac.UserName, &ac.Action, &ac.Field, &ac.OldValue, &ac.NewValue, &ac.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		ac.UserID = nullInt(uid)
		d.Activities = append(d.Activities, ac)
	}
	rows.Close()

	d.WatcherIDs = []int64{}
	rows, err = a.db.Query(`SELECT user_id FROM watchers WHERE issue_id = ?`, s.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		d.WatcherIDs = append(d.WatcherIDs, id)
	}
	return d, rows.Err()
}

func (a *App) getIssue(w http.ResponseWriter, r *http.Request, u *User) error {
	s, role, err := a.issueForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	d, err := a.issueDetail(s, role)
	if err != nil {
		return err
	}
	writeJSON(w, 200, d)
	return nil
}

// ---------- update ----------

func (a *App) updateIssue(w http.ResponseWriter, r *http.Request, u *User) error {
	s, role, err := a.issueForUser(u, r.PathValue("key"))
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
	// Validate the assignee before opening the write transaction: checkAssignee reads via
	// a.db, and doing that while holding a tx can exhaust the connection pool under load.
	var newAssignee *int64
	if v, ok := raw["assignee_id"]; ok {
		if newAssignee, err = rawNullableInt(v); err != nil {
			return err
		}
		if !eqPtr(newAssignee, s.AssigneeID) {
			if err := a.checkAssignee(s.ProjectID, newAssignee); err != nil {
				return err
			}
		}
	}

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var notes []notification
	sets := []string{}
	args := []any{}
	set := func(col string, v any) {
		sets = append(sets, col+" = ?")
		args = append(args, v)
	}

	if v, ok := raw["title"]; ok {
		var t string
		if json.Unmarshal(v, &t) != nil || strings.TrimSpace(t) == "" {
			return badRequest("title required")
		}
		t = cleanTitle(t)
		if t != s.Title {
			set("title", t)
			if err := addActivity(tx, s.ID, u.ID, "updated", "title", s.Title, t); err != nil {
				return err
			}
		}
	}
	if v, ok := raw["description"]; ok {
		var d string
		if json.Unmarshal(v, &d) != nil {
			return badRequest("invalid description")
		}
		if err := tooLong(d, maxDescription, "description"); err != nil {
			return err
		}
		set("description", d)
		if err := addActivity(tx, s.ID, u.ID, "updated", "description", "", ""); err != nil {
			return err
		}
	}
	if v, ok := raw["priority"]; ok {
		var pr string
		if json.Unmarshal(v, &pr) != nil || !priorities[pr] {
			return badRequest("invalid priority")
		}
		if pr != s.Priority {
			set("priority", pr)
			if err := addActivity(tx, s.ID, u.ID, "updated", "priority", s.Priority, pr); err != nil {
				return err
			}
		}
	}
	if v, ok := raw["version_id"]; ok {
		vid, err := rawNullableInt(v)
		if err != nil {
			return err
		}
		if !eqPtr(vid, s.VersionID) {
			if err := checkVersion(tx, s.ProjectID, vid); err != nil {
				return err
			}
			set("version_id", vid)
			if err := addActivity(tx, s.ID, u.ID, "updated", "version", versionName(tx, s.VersionID), versionName(tx, vid)); err != nil {
				return err
			}
		}
	}
	if v, ok := raw["estimate"]; ok {
		var est *float64
		if json.Unmarshal(v, &est) != nil {
			return badRequest("estimate must be a number or null")
		}
		if err := validEstimate(est); err != nil {
			return err
		}
		if !eqFloatPtr(est, s.Estimate) {
			set("estimate", est)
			if err := addActivity(tx, s.ID, u.ID, "updated", "estimate", fmtEstimate(s.Estimate), fmtEstimate(est)); err != nil {
				return err
			}
		}
	}
	if v, ok := raw["lane_id"]; ok {
		var l int64
		if json.Unmarshal(v, &l) != nil {
			return badRequest("invalid lane")
		}
		if l != s.LaneID {
			if err := checkLane(tx, s.ProjectID, l); err != nil {
				return err
			}
			set("lane_id", l)
			oldN, newN := laneName(tx, s.LaneID), laneName(tx, l)
			if err := addActivity(tx, s.ID, u.ID, "updated", "lane", oldN, newN); err != nil {
				return err
			}
			notes = append(notes, notification{Kind: "status", IssueID: s.ID, ActorID: u.ID, Detail: oldN + " → " + newN})
		}
	}
	if _, ok := raw["assignee_id"]; ok {
		as := newAssignee
		if !eqPtr(as, s.AssigneeID) {
			set("assignee_id", as)
			if err := addActivity(tx, s.ID, u.ID, "updated", "assignee", userName(tx, s.AssigneeID), userName(tx, as)); err != nil {
				return err
			}
			if as != nil {
				if err := addWatcher(tx, s.ID, *as); err != nil {
					return err
				}
				notes = append(notes, notification{Kind: "assigned", IssueID: s.ID, ActorID: u.ID, Recipients: []int64{*as}})
			}
		}
	}
	newSprint := s.SprintID
	sprintChanged := false
	effectiveParent := s.ParentID
	if v, ok := raw["parent_id"]; ok {
		pid, err := rawNullableInt(v)
		if err != nil {
			return err
		}
		effectiveParent = pid
		if !eqPtr(pid, s.ParentID) {
			if pid != nil {
				ps, err := checkParent(tx, s.ProjectID, s.ID, *pid)
				if err != nil {
					return err
				}
				if !eqPtr(ps, s.SprintID) {
					newSprint, sprintChanged = ps, true
				}
			}
			set("parent_id", pid)
			if err := addActivity(tx, s.ID, u.ID, "updated", "parent", issueKeyOf(tx, s.ParentID), issueKeyOf(tx, pid)); err != nil {
				return err
			}
		}
	}
	if v, ok := raw["sprint_id"]; ok && !sprintChanged {
		sp, err := rawNullableInt(v)
		if err != nil {
			return err
		}
		if !eqPtr(sp, s.SprintID) {
			if effectiveParent != nil {
				return errStatus(400, "subtask_sprint", "subtasks follow their parent's sprint")
			}
			if err := checkSprint(tx, s.ProjectID, sp); err != nil {
				return err
			}
			newSprint, sprintChanged = sp, true
		}
	}
	if sprintChanged {
		set("sprint_id", newSprint)
		if err := addActivity(tx, s.ID, u.ID, "updated", "sprint", sprintName(tx, s.SprintID), sprintName(tx, newSprint)); err != nil {
			return err
		}
		// Subtasks follow their parent.
		if _, err := tx.Exec(`UPDATE issues SET sprint_id = ? WHERE parent_id = ?`, newSprint, s.ID); err != nil {
			return err
		}
	}

	if len(sets) > 0 {
		set("updated_at", nowStr())
		args = append(args, s.ID)
		if _, err := tx.Exec(`UPDATE issues SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(sets) > 0 {
		a.hub.publish(s.ProjectID, Event{Type: "issue", IssueKey: s.Key, ActorID: u.ID})
		for _, n := range notes {
			a.notify(n)
		}
	}
	ns, err := a.issueByID(a.db, s.ID)
	if err != nil {
		return err
	}
	d, err := a.issueDetail(ns, role)
	if err != nil {
		return err
	}
	writeJSON(w, 200, d)
	return nil
}

// moveIssue handles drag & drop: optional lane change, optional sprint change, new rank.
func (a *App) moveIssue(w http.ResponseWriter, r *http.Request, u *User) error {
	s, role, err := a.issueForUser(u, r.PathValue("key"))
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
	var prevID, nextID *int64
	if v, ok := raw["prev_id"]; ok {
		if prevID, err = rawNullableInt(v); err != nil {
			return err
		}
	}
	if v, ok := raw["next_id"]; ok {
		if nextID, err = rawNullableInt(v); err != nil {
			return err
		}
	}

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var notes []notification
	lane := s.LaneID
	if v, ok := raw["lane_id"]; ok {
		if json.Unmarshal(v, &lane) != nil {
			return badRequest("invalid lane")
		}
		if lane != s.LaneID {
			if err := checkLane(tx, s.ProjectID, lane); err != nil {
				return err
			}
			oldN, newN := laneName(tx, s.LaneID), laneName(tx, lane)
			if err := addActivity(tx, s.ID, u.ID, "updated", "lane", oldN, newN); err != nil {
				return err
			}
			notes = append(notes, notification{Kind: "status", IssueID: s.ID, ActorID: u.ID, Detail: oldN + " → " + newN})
		}
	}
	sprint := s.SprintID
	if v, ok := raw["sprint_id"]; ok {
		sp, err := rawNullableInt(v)
		if err != nil {
			return err
		}
		if !eqPtr(sp, s.SprintID) {
			if s.ParentID != nil {
				return errStatus(400, "subtask_sprint", "subtasks follow their parent's sprint")
			}
			if err := checkSprint(tx, s.ProjectID, sp); err != nil {
				return err
			}
			sprint = sp
			if err := addActivity(tx, s.ID, u.ID, "updated", "sprint", sprintName(tx, s.SprintID), sprintName(tx, sp)); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE issues SET sprint_id = ? WHERE parent_id = ?`, sp, s.ID); err != nil {
				return err
			}
		}
	}
	rank, err := rankBetween(tx, s.ProjectID, prevID, nextID, s.Rank)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE issues SET lane_id = ?, sprint_id = ?, rank = ?, updated_at = ? WHERE id = ?`, lane, sprint, rank, nowStr(), s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.hub.publish(s.ProjectID, Event{Type: "issue", IssueKey: s.Key, ActorID: u.ID})
	for _, n := range notes {
		a.notify(n)
	}
	ns, err := a.issueByID(a.db, s.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, ns)
	return nil
}

func (a *App) deleteIssue(w http.ResponseWriter, r *http.Request, u *User) error {
	s, role, err := a.issueForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canEdit(role) {
		return errForbidden
	}
	files, err := a.attachmentFiles(`SELECT stored_name FROM attachments WHERE issue_id = ? OR issue_id IN (SELECT id FROM issues WHERE parent_id = ?)`, s.ID, s.ID)
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`DELETE FROM issues WHERE id = ?`, s.ID); err != nil {
		return err
	}
	a.removeAttachmentFiles(files)
	if s.ParentID != nil {
		_ = addActivity(a.db, *s.ParentID, u.ID, "subtask_deleted", "", s.Key, "")
	}
	a.hub.publish(s.ProjectID, Event{Type: "issue_deleted", IssueKey: s.Key, ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (a *App) watchIssue(w http.ResponseWriter, r *http.Request, u *User) error {
	s, _, err := a.issueForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if err := addWatcher(a.db, s.ID, u.ID); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"watching": true})
	return nil
}

func (a *App) unwatchIssue(w http.ResponseWriter, r *http.Request, u *User) error {
	s, _, err := a.issueForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if _, err := a.db.Exec(`DELETE FROM watchers WHERE issue_id = ? AND user_id = ?`, s.ID, u.ID); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"watching": false})
	return nil
}

// ---------- search ----------

func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

func (a *App) search(w http.ResponseWriter, r *http.Request, u *User) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 2 {
		writeJSON(w, 200, []IssueSummary{})
		return nil
	}
	like := likeEscape(q)
	where := `WHERE (i.title LIKE ? ESCAPE '\' OR i.description LIKE ? ESCAPE '\' OR (p.key || '-' || i.number) = ? COLLATE NOCASE)`
	args := []any{like, like, q}
	if !u.IsAdmin {
		where += ` AND i.project_id IN (SELECT project_id FROM project_members WHERE user_id = ?)`
		args = append(args, u.ID)
	}
	if pk := r.URL.Query().Get("project"); pk != "" {
		where += ` AND p.key = ?`
		args = append(args, strings.ToUpper(pk))
	}
	res, err := queryIssues(a.db, where+` ORDER BY (p.key || '-' || i.number) = ? COLLATE NOCASE DESC, i.updated_at DESC LIMIT 30`, append(args, q)...)
	if err != nil {
		return err
	}
	writeJSON(w, 200, res)
	return nil
}

// ---------- estimates (story points / hours) ----------

func validEstimate(v *float64) error {
	if v == nil {
		return nil
	}
	if *v < 0 || *v > 9999 || *v != *v {
		return errStatus(400, "invalid_estimate", "estimate must be between 0 and 9999")
	}
	*v = math.Round(*v*100) / 100
	return nil
}

func eqFloatPtr(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func fmtEstimate(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}
