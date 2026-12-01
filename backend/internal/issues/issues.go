// Package issues manages issues: CRUD, drag & drop ranking, search, comments with @mentions,
// attachments, links and the activity history. It notifies involved users via a Notifier and
// publishes live updates.
package issues

import (
	"database/sql"
	"encoding/json"
	"errors"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/notify"
	"kanban/internal/planning"
	"kanban/internal/projects"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var priorities = map[string]bool{"highest": true, "high": true, "medium": true, "low": true, "lowest": true}

// ValidPriority reports whether p is one of highest, high, medium, low, lowest.
func ValidPriority(p string) bool { return priorities[p] }

const issueSelect = `SELECT i.id, i.project_id, i.number, p.key || '-' || i.number, i.title, i.lane_id, i.sprint_id, i.parent_id,
	(SELECT p.key || '-' || x.number FROM issues x WHERE x.id = i.parent_id),
	i.priority, i.assignee_id, i.reporter_id, i.rank, i.created_at, i.updated_at,
	(SELECT COUNT(*) FROM issues c WHERE c.parent_id = i.id),
	(SELECT COUNT(*) FROM issues c JOIN lanes l ON l.id = c.lane_id WHERE c.parent_id = i.id AND l.is_done = 1),
	(SELECT COUNT(*) FROM comments WHERE issue_id = i.id),
	(SELECT COUNT(*) FROM attachments WHERE issue_id = i.id),
	i.estimate, i.version_id,
	COALESCE((SELECT group_concat(label_id) FROM issue_labels WHERE issue_id = i.id), ''), i.type_id,
	i.epic_id, (SELECT p.key || '-' || x.number FROM issues x WHERE x.id = i.epic_id), i.start_date, i.target_date,
	(SELECT COUNT(*) FROM issues c WHERE c.epic_id = i.id),
	(SELECT COUNT(*) FROM issues c JOIN lanes l ON l.id = c.lane_id WHERE c.epic_id = i.id AND l.is_done = 1)
FROM issues i JOIN projects p ON p.id = i.project_id `

func scanIssue(row interface{ Scan(...any) error }, extra ...any) (*domain.IssueSummary, error) {
	var s domain.IssueSummary
	var sprint, parent, assignee, reporter sql.NullInt64
	var parentKey sql.NullString
	var estimate sql.NullFloat64
	var version sql.NullInt64
	var labels string
	var typ, epic sql.NullInt64
	var epicKey, start, target sql.NullString
	dest := append([]any{&s.ID, &s.ProjectID, &s.Number, &s.Key, &s.Title, &s.LaneID, &sprint, &parent, &parentKey,
		&s.Priority, &assignee, &reporter, &s.Rank, &s.CreatedAt, &s.UpdatedAt,
		&s.SubtaskCount, &s.SubtaskDone, &s.CommentCount, &s.AttachmentCount, &estimate, &version, &labels, &typ,
		&epic, &epicKey, &start, &target, &s.ChildCount, &s.ChildDone}, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	s.SprintID, s.ParentID, s.AssigneeID, s.ReporterID = store.NullInt(sprint), store.NullInt(parent), store.NullInt(assignee), store.NullInt(reporter)
	s.ParentKey = store.NullStr(parentKey)
	s.VersionID = store.NullInt(version)
	s.LabelIDs = planning.ParseLabelIDs(labels)
	s.TypeID = store.NullInt(typ)
	s.EpicID, s.EpicKey = store.NullInt(epic), store.NullStr(epicKey)
	s.StartDate, s.TargetDate = store.NullStr(start), store.NullStr(target)
	if estimate.Valid {
		v := estimate.Float64
		s.Estimate = &v
	}
	return &s, nil
}

func queryIssues(q store.Querier, where string, args ...any) ([]domain.IssueSummary, error) {
	rows, err := q.Query(issueSelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.IssueSummary{}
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

// ForUser resolves "KEY-12" and enforces read access; it returns the issue and the user's role.
func (svc *Service) ForUser(u *domain.User, key string) (*domain.IssueSummary, string, error) {
	m := issueKeyRe.FindStringSubmatch(key)
	if m == nil {
		return nil, "", httpx.ErrNotFound
	}
	num, _ := strconv.ParseInt(m[2], 10, 64)
	s, err := scanIssue(svc.DB.QueryRow(issueSelect+`WHERE p.key = ? AND i.number = ?`, strings.ToUpper(m[1]), num))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", httpx.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	role, err := svc.Auth.Role(u, s.ProjectID)
	if err != nil {
		return nil, "", err
	}
	if role == "" {
		return nil, "", httpx.ErrNotFound
	}
	return s, role, nil
}

// IssueByID loads an issue summary by id (httpx.ErrNotFound when missing).
func IssueByID(q store.Querier, id int64) (*domain.IssueSummary, error) {
	s, err := scanIssue(q.QueryRow(issueSelect+`WHERE i.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	return s, err
}

// List serves GET /api/projects/{key}/issues (closed sprints only with ?include_closed=1). Epics
// are always listed: a closed sprint is history they may keep, and the roadmap needs them all.
func (svc *Service) List(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	where := `WHERE i.project_id = ?`
	if r.URL.Query().Get("include_closed") != "1" {
		where += ` AND (i.sprint_id IS NULL OR i.sprint_id NOT IN (SELECT id FROM sprints WHERE project_id = i.project_id AND state = 'closed')
			OR i.type_id IN (SELECT id FROM issue_types WHERE project_id = i.project_id AND is_epic = 1))`
	}
	issues, err := queryIssues(svc.DB, where+` ORDER BY i.rank, i.id`, p.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, issues)
	return nil
}

// ---------- helpers for names in activity log ----------

func sprintName(q store.Querier, id *int64) string {
	return store.ScalarString(q, `SELECT name FROM sprints WHERE id = ?`, id)
}
func issueKeyOf(q store.Querier, id *int64) string {
	return store.ScalarString(q, `SELECT p.key || '-' || i.number FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, id)
}

// AddActivity records an entry in an issue's history.
func AddActivity(q store.Querier, issueID, userID int64, action, field, oldV, newV string) error {
	_, err := q.Exec(`INSERT INTO activities (issue_id, user_id, action, field, old_value, new_value, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		issueID, userID, action, field, oldV, newV, store.Now())
	return err
}

// AddWatcher subscribes a user to an issue's notifications (idempotent).
func AddWatcher(q store.Querier, issueID, userID int64) error {
	_, err := q.Exec(`INSERT OR IGNORE INTO watchers (issue_id, user_id) VALUES (?, ?)`, issueID, userID)
	return err
}

func eqPtr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// validation helpers (all scoped to the issue's project)

func checkSprint(q store.Querier, pid int64, sprintID *int64) error {
	if sprintID == nil {
		return nil
	}
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM sprints WHERE id = ? AND project_id = ? AND state != 'closed'`, *sprintID, pid).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return httpx.BadRequest("invalid sprint")
	}
	return nil
}

func (svc *Service) checkAssignee(pid int64, uid *int64) error {
	if uid == nil {
		return nil
	}
	u, err := access.UserByID(svc.DB, *uid)
	if err != nil {
		return httpx.BadRequest("invalid assignee")
	}
	role, err := svc.Auth.Role(u, pid)
	if err != nil {
		return err
	}
	if role == "" || !u.IsActive {
		return httpx.BadRequest("assignee has no access to this project")
	}
	return nil
}

// checkParent validates a parent for issueID (0 for new issues) and returns the parent's sprint.
func checkParent(q store.Querier, pid, issueID, parentID int64) (*int64, error) {
	var ppid int64
	var grand, sprint, ptype sql.NullInt64
	err := q.QueryRow(`SELECT project_id, parent_id, sprint_id, type_id FROM issues WHERE id = ?`, parentID).Scan(&ppid, &grand, &sprint, &ptype)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && ppid != pid) {
		return nil, httpx.BadRequest("invalid parent")
	}
	if err != nil {
		return nil, err
	}
	if parentID == issueID {
		return nil, httpx.BadRequest("an issue cannot be its own parent")
	}
	if grand.Valid {
		return nil, httpx.NewError(400, "nested_subtask", "subtasks cannot have subtasks")
	}
	if epic, err := planning.IsEpicType(q, store.NullInt(ptype)); err != nil {
		return nil, err
	} else if epic {
		return nil, errEpicParent // epics collect issues; they have no subtasks
	}
	if issueID != 0 {
		var children int
		if err := q.QueryRow(`SELECT COUNT(*) FROM issues WHERE parent_id = ?`, issueID).Scan(&children); err != nil {
			return nil, err
		}
		if children > 0 {
			return nil, httpx.NewError(400, "nested_subtask", "an issue with subtasks cannot become a subtask")
		}
	}
	return store.NullInt(sprint), nil
}

// ---------- ranking ----------

// ---------- create ----------

// Create serves POST /api/projects/{key}/issues.
func (svc *Service) Create(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(p.Role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Title       string     `json:"title"`
		Description string     `json:"description"`
		LaneID      *int64     `json:"lane_id"`
		SprintID    *int64     `json:"sprint_id"`
		ParentID    *int64     `json:"parent_id"`
		Priority    string     `json:"priority"`
		AssigneeID  *int64     `json:"assignee_id"`
		Position    string     `json:"position"` // "top" | "bottom"
		Estimate    *float64   `json:"estimate"`
		VersionID   *int64     `json:"version_id"`
		LabelIDs    []int64    `json:"label_ids"`
		TypeID      optionalID `json:"type_id"` // omitted: the project's default type; null: none
		EpicID      *int64     `json:"epic_id"`
		StartDate   *string    `json:"start_date"` // epics only
		TargetDate  *string    `json:"target_date"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	in.Title = textx.CleanTitle(in.Title)
	if in.Title == "" {
		return httpx.BadRequest("title required")
	}
	if err := textx.TooLong(in.Description, textx.MaxDescription, "description"); err != nil {
		return err
	}
	if in.Priority == "" {
		in.Priority = "medium"
	}
	if !priorities[in.Priority] {
		return httpx.BadRequest("invalid priority")
	}
	if err := svc.checkAssignee(p.ID, in.AssigneeID); err != nil {
		return err
	}
	if in.StartDate, err = normalizeDate(in.StartDate); err != nil {
		return err
	}
	if in.TargetDate, err = normalizeDate(in.TargetDate); err != nil {
		return err
	}
	if err := checkDateOrder(in.StartDate, in.TargetDate); err != nil {
		return err
	}

	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	typeID := in.TypeID.V
	if !in.TypeID.Set {
		typeID = planning.DefaultTypeID(tx, p.ID)
	} else if err := planning.CheckType(tx, p.ID, typeID); err != nil {
		return err
	}
	isEpic, err := planning.IsEpicType(tx, typeID)
	if err != nil {
		return err
	}
	if isEpic {
		// An epic is never a subtask, never in a sprint and belongs to no epic.
		if in.ParentID != nil {
			return errEpicParent
		}
		if in.EpicID != nil {
			return errEpicNested
		}
		if in.SprintID != nil {
			return errEpicSprint
		}
	} else {
		if in.StartDate != nil || in.TargetDate != nil {
			return errEpicDates
		}
		if in.EpicID != nil {
			if in.ParentID != nil {
				return errSubtaskEpic
			}
			if err := checkEpic(tx, p.ID, *in.EpicID); err != nil {
				return err
			}
		}
	}

	if in.LaneID == nil {
		var first int64
		if err := tx.QueryRow(`SELECT id FROM lanes WHERE project_id = ? ORDER BY position, id LIMIT 1`, p.ID).Scan(&first); err != nil {
			return err
		}
		in.LaneID = &first
	} else if err := projects.CheckLane(tx, p.ID, *in.LaneID); err != nil {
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
	if err := ValidEstimate(in.Estimate); err != nil {
		return err
	}
	if err := planning.CheckVersion(tx, p.ID, in.VersionID); err != nil {
		return err
	}
	labels, err := planning.CheckLabels(tx, p.ID, in.LabelIDs)
	if err != nil {
		return err
	}
	if in.Position == "top" {
		var m sql.NullFloat64
		_ = tx.QueryRow(`SELECT MIN(rank) FROM issues WHERE project_id = ?`, p.ID).Scan(&m)
		rank = m.Float64 - RankStep
	} else {
		var m sql.NullFloat64
		_ = tx.QueryRow(`SELECT MAX(rank) FROM issues WHERE project_id = ?`, p.ID).Scan(&m)
		rank = m.Float64 + RankStep
	}
	now := store.Now()
	res, err := tx.Exec(`INSERT INTO issues (project_id, number, title, description, lane_id, sprint_id, parent_id, priority, assignee_id, reporter_id, rank, created_at, updated_at, estimate, version_id, type_id, epic_id, start_date, target_date)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, num, in.Title, in.Description, *in.LaneID, in.SprintID, in.ParentID, in.Priority, in.AssigneeID, u.ID, rank, now, now, in.Estimate, in.VersionID, typeID, in.EpicID, in.StartDate, in.TargetDate)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	if err := AddActivity(tx, id, u.ID, "created", "", "", ""); err != nil {
		return err
	}
	if err := setLabels(tx, id, labels); err != nil {
		return err
	}
	if err := AddWatcher(tx, id, u.ID); err != nil {
		return err
	}
	if in.AssigneeID != nil {
		if err := AddWatcher(tx, id, *in.AssigneeID); err != nil {
			return err
		}
	}
	if in.ParentID != nil {
		_ = AddActivity(tx, *in.ParentID, u.ID, "subtask_added", "", "", p.Key+"-"+strconv.FormatInt(num, 10))
	}
	if in.EpicID != nil {
		if err := AddActivity(tx, id, u.ID, "updated", "epic", "", issueKeyOf(tx, in.EpicID)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	issue, err := IssueByID(svc.DB, id)
	if err != nil {
		return err
	}
	svc.Events.Publish(p.ID, realtime.Event{Type: realtime.TypeIssue, IssueKey: issue.Key, ActorID: u.ID})
	if in.AssigneeID != nil {
		svc.Notifier.Notify(notify.Notification{Kind: "assigned", IssueID: id, ActorID: u.ID, Recipients: []int64{*in.AssigneeID}})
	}
	httpx.WriteJSON(w, 201, issue)
	return nil
}

// optionalID is an id field that tells "absent" from null.
type optionalID struct {
	Set bool
	V   *int64
}

func (o *optionalID) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.V = nil
		return nil
	}
	var v int64
	if err := json.Unmarshal(b, &v); err != nil {
		return httpx.BadRequest("invalid id")
	}
	o.V = &v
	return nil
}

// setLabels replaces an issue's labels (ids already checked).
func setLabels(q store.Querier, issueID int64, ids []int64) error {
	if _, err := q.Exec(`DELETE FROM issue_labels WHERE issue_id = ?`, issueID); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := q.Exec(`INSERT INTO issue_labels (issue_id, label_id) VALUES (?, ?)`, issueID, id); err != nil {
			return err
		}
	}
	return nil
}

// ---------- detail ----------

func (svc *Service) issueDetail(s *domain.IssueSummary, role string) (*domain.IssueDetail, error) {
	d := &domain.IssueDetail{IssueSummary: *s, Role: role}
	if err := svc.DB.QueryRow(`SELECT i.description, p.key FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.id = ?`, s.ID).Scan(&d.Description, &d.ProjectKey); err != nil {
		return nil, err
	}
	var err error
	if d.Subtasks, err = queryIssues(svc.DB, `WHERE i.parent_id = ? ORDER BY i.rank, i.id`, s.ID); err != nil {
		return nil, err
	}
	if epic, err := planning.IsEpicType(svc.DB, s.TypeID); err != nil {
		return nil, err
	} else if epic {
		if d.Children, err = queryIssues(svc.DB, `WHERE i.epic_id = ? ORDER BY i.rank, i.id`, s.ID); err != nil {
			return nil, err
		}
	}

	d.Comments = []domain.Comment{}
	rows, err := svc.DB.Query(`SELECT c.id, c.user_id, COALESCE(u.name, ''), c.body, c.created_at, c.updated_at FROM comments c LEFT JOIN users u ON u.id = c.user_id WHERE c.issue_id = ? ORDER BY c.created_at, c.id`, s.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c domain.Comment
		var uid sql.NullInt64
		if err := rows.Scan(&c.ID, &uid, &c.UserName, &c.Body, &c.CreatedAt, &c.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		c.UserID = store.NullInt(uid)
		d.Comments = append(d.Comments, c)
	}
	rows.Close()

	d.Attachments = []domain.Attachment{}
	rows, err = svc.DB.Query(`SELECT a.id, a.user_id, COALESCE(u.name, ''), a.filename, a.mime, a.size, a.created_at FROM attachments a LEFT JOIN users u ON u.id = a.user_id WHERE a.issue_id = ? ORDER BY a.created_at, a.id`, s.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var at domain.Attachment
		var uid sql.NullInt64
		if err := rows.Scan(&at.ID, &uid, &at.UserName, &at.Filename, &at.Mime, &at.Size, &at.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		at.UserID = store.NullInt(uid)
		d.Attachments = append(d.Attachments, at)
	}
	rows.Close()

	d.Activities = []domain.Activity{}
	rows, err = svc.DB.Query(`SELECT a.id, a.user_id, COALESCE(u.name, ''), a.action, a.field, a.old_value, a.new_value, a.created_at FROM activities a LEFT JOIN users u ON u.id = a.user_id WHERE a.issue_id = ? ORDER BY a.created_at DESC, a.id DESC LIMIT 200`, s.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ac domain.Activity
		var uid sql.NullInt64
		if err := rows.Scan(&ac.ID, &uid, &ac.UserName, &ac.Action, &ac.Field, &ac.OldValue, &ac.NewValue, &ac.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		ac.UserID = store.NullInt(uid)
		d.Activities = append(d.Activities, ac)
	}
	rows.Close()

	d.WatcherIDs = []int64{}
	rows, err = svc.DB.Query(`SELECT user_id FROM watchers WHERE issue_id = ?`, s.ID)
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

// Get serves GET /api/issues/{key} with subtasks, comments, attachments, activity and watchers.
func (svc *Service) Get(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	d, err := svc.issueDetail(s, role)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, d)
	return nil
}

// ---------- update ----------

// Update serves PATCH /api/issues/{key}; only the sent fields change.
func (svc *Service) Update(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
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
	// Validate the assignee before opening the write transaction: checkAssignee reads via
	// a.db, and doing that while holding a tx can exhaust the connection pool under load.
	var newAssignee *int64
	if v, ok := raw["assignee_id"]; ok {
		if newAssignee, err = httpx.NullableInt(v); err != nil {
			return err
		}
		if !eqPtr(newAssignee, s.AssigneeID) {
			if err := svc.checkAssignee(s.ProjectID, newAssignee); err != nil {
				return err
			}
		}
	}

	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var notes []notify.Notification
	sets := []string{}
	args := []any{}
	set := func(col string, v any) {
		sets = append(sets, col+" = ?")
		args = append(args, v)
	}

	if v, ok := raw["title"]; ok {
		var t string
		if json.Unmarshal(v, &t) != nil || strings.TrimSpace(t) == "" {
			return httpx.BadRequest("title required")
		}
		t = textx.CleanTitle(t)
		if t != s.Title {
			set("title", t)
			if err := AddActivity(tx, s.ID, u.ID, "updated", "title", s.Title, t); err != nil {
				return err
			}
		}
	}
	if v, ok := raw["description"]; ok {
		var d string
		if json.Unmarshal(v, &d) != nil {
			return httpx.BadRequest("invalid description")
		}
		if err := textx.TooLong(d, textx.MaxDescription, "description"); err != nil {
			return err
		}
		set("description", d)
		if err := AddActivity(tx, s.ID, u.ID, "updated", "description", "", ""); err != nil {
			return err
		}
	}
	if v, ok := raw["priority"]; ok {
		var pr string
		if json.Unmarshal(v, &pr) != nil || !priorities[pr] {
			return httpx.BadRequest("invalid priority")
		}
		if pr != s.Priority {
			set("priority", pr)
			if err := AddActivity(tx, s.ID, u.ID, "updated", "priority", s.Priority, pr); err != nil {
				return err
			}
		}
	}
	if v, ok := raw["version_id"]; ok {
		vid, err := httpx.NullableInt(v)
		if err != nil {
			return err
		}
		if !eqPtr(vid, s.VersionID) {
			if err := planning.CheckVersion(tx, s.ProjectID, vid); err != nil {
				return err
			}
			set("version_id", vid)
			if err := AddActivity(tx, s.ID, u.ID, "updated", "version", planning.VersionName(tx, s.VersionID), planning.VersionName(tx, vid)); err != nil {
				return err
			}
		}
	}
	newType := s.TypeID
	if v, ok := raw["type_id"]; ok {
		tid, err := httpx.NullableInt(v)
		if err != nil {
			return err
		}
		if !eqPtr(tid, s.TypeID) {
			if err := planning.CheckType(tx, s.ProjectID, tid); err != nil {
				return err
			}
			set("type_id", tid)
			if err := AddActivity(tx, s.ID, u.ID, "updated", "type", planning.TypeName(tx, s.TypeID), planning.TypeName(tx, tid)); err != nil {
				return err
			}
			newType = tid
		}
	}
	if err := svc.applyEpicFields(tx, s, u.ID, raw, newType, set); err != nil {
		return err
	}
	touched := false
	if v, ok := raw["label_ids"]; ok {
		var ids []int64
		if json.Unmarshal(v, &ids) != nil {
			return httpx.BadRequest("label_ids must be a list of label ids")
		}
		ids, err := planning.CheckLabels(tx, s.ProjectID, ids)
		if err != nil {
			return err
		}
		if !slices.Equal(ids, s.LabelIDs) {
			if err := setLabels(tx, s.ID, ids); err != nil {
				return err
			}
			if err := AddActivity(tx, s.ID, u.ID, "updated", "labels", planning.LabelNames(tx, s.LabelIDs), planning.LabelNames(tx, ids)); err != nil {
				return err
			}
			touched = true
		}
	}
	if v, ok := raw["estimate"]; ok {
		var est *float64
		if json.Unmarshal(v, &est) != nil {
			return httpx.BadRequest("estimate must be a number or null")
		}
		if err := ValidEstimate(est); err != nil {
			return err
		}
		if !eqFloatPtr(est, s.Estimate) {
			set("estimate", est)
			if err := AddActivity(tx, s.ID, u.ID, "updated", "estimate", fmtEstimate(s.Estimate), fmtEstimate(est)); err != nil {
				return err
			}
		}
	}
	if v, ok := raw["lane_id"]; ok {
		var l int64
		if json.Unmarshal(v, &l) != nil {
			return httpx.BadRequest("invalid lane")
		}
		if l != s.LaneID {
			if err := projects.CheckLane(tx, s.ProjectID, l); err != nil {
				return err
			}
			set("lane_id", l)
			oldN, newN := projects.LaneName(tx, s.LaneID), projects.LaneName(tx, l)
			if err := AddActivity(tx, s.ID, u.ID, "updated", "lane", oldN, newN); err != nil {
				return err
			}
			notes = append(notes, notify.Notification{Kind: "status", IssueID: s.ID, ActorID: u.ID, Detail: oldN + " → " + newN})
		}
	}
	if _, ok := raw["assignee_id"]; ok {
		as := newAssignee
		if !eqPtr(as, s.AssigneeID) {
			set("assignee_id", as)
			if err := AddActivity(tx, s.ID, u.ID, "updated", "assignee", access.UserName(tx, s.AssigneeID), access.UserName(tx, as)); err != nil {
				return err
			}
			if as != nil {
				if err := AddWatcher(tx, s.ID, *as); err != nil {
					return err
				}
				notes = append(notes, notify.Notification{Kind: "assigned", IssueID: s.ID, ActorID: u.ID, Recipients: []int64{*as}})
			}
		}
	}
	newSprint := s.SprintID
	sprintChanged := false
	effectiveParent := s.ParentID
	if v, ok := raw["parent_id"]; ok {
		pid, err := httpx.NullableInt(v)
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
			if err := AddActivity(tx, s.ID, u.ID, "updated", "parent", issueKeyOf(tx, s.ParentID), issueKeyOf(tx, pid)); err != nil {
				return err
			}
			// A subtask belongs to its parent's epic, not to one of its own.
			if pid != nil && s.EpicID != nil && raw["epic_id"] == nil {
				set("epic_id", nil)
				if err := AddActivity(tx, s.ID, u.ID, "updated", "epic", issueKeyOf(tx, s.EpicID), ""); err != nil {
					return err
				}
			}
			// A subtask that becomes a top-level issue keeps the epic it belonged to through its
			// parent, unless the request sets the epic itself.
			if pid == nil && s.ParentID != nil && raw["epic_id"] == nil {
				var pe sql.NullInt64
				if err := tx.QueryRow(`SELECT epic_id FROM issues WHERE id = ?`, *s.ParentID).Scan(&pe); err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				if pe.Valid {
					set("epic_id", pe.Int64)
					if err := AddActivity(tx, s.ID, u.ID, "updated", "epic", "", issueKeyOf(tx, &pe.Int64)); err != nil {
						return err
					}
				}
			}
		}
	}
	if v, ok := raw["sprint_id"]; ok && !sprintChanged {
		sp, err := httpx.NullableInt(v)
		if err != nil {
			return err
		}
		if !eqPtr(sp, s.SprintID) {
			if effectiveParent != nil {
				return httpx.NewError(400, "subtask_sprint", "subtasks follow their parent's sprint")
			}
			if err := checkSprint(tx, s.ProjectID, sp); err != nil {
				return err
			}
			newSprint, sprintChanged = sp, true
		}
	}
	if sprintChanged {
		set("sprint_id", newSprint)
		if err := AddActivity(tx, s.ID, u.ID, "updated", "sprint", sprintName(tx, s.SprintID), sprintName(tx, newSprint)); err != nil {
			return err
		}
		// Subtasks follow their parent.
		if _, err := tx.Exec(`UPDATE issues SET sprint_id = ? WHERE parent_id = ?`, newSprint, s.ID); err != nil {
			return err
		}
	}

	if len(sets) > 0 || touched {
		set("updated_at", store.Now())
		args = append(args, s.ID)
		if _, err := tx.Exec(`UPDATE issues SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(sets) > 0 {
		svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
		for _, n := range notes {
			svc.Notifier.Notify(n)
		}
	}
	ns, err := IssueByID(svc.DB, s.ID)
	if err != nil {
		return err
	}
	d, err := svc.issueDetail(ns, role)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, d)
	return nil
}

// moveIssue handles drag & drop: optional lane change, optional sprint change, new rank.
// Move serves POST /api/issues/{key}/move (drag & drop: lane, sprint and rank).
func (svc *Service) Move(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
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
	var prevID, nextID *int64
	if v, ok := raw["prev_id"]; ok {
		if prevID, err = httpx.NullableInt(v); err != nil {
			return err
		}
	}
	if v, ok := raw["next_id"]; ok {
		if nextID, err = httpx.NullableInt(v); err != nil {
			return err
		}
	}

	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var notes []notify.Notification
	lane := s.LaneID
	if v, ok := raw["lane_id"]; ok {
		if json.Unmarshal(v, &lane) != nil {
			return httpx.BadRequest("invalid lane")
		}
		if lane != s.LaneID {
			if err := projects.CheckLane(tx, s.ProjectID, lane); err != nil {
				return err
			}
			oldN, newN := projects.LaneName(tx, s.LaneID), projects.LaneName(tx, lane)
			if err := AddActivity(tx, s.ID, u.ID, "updated", "lane", oldN, newN); err != nil {
				return err
			}
			notes = append(notes, notify.Notification{Kind: "status", IssueID: s.ID, ActorID: u.ID, Detail: oldN + " → " + newN})
		}
	}
	sprint := s.SprintID
	if v, ok := raw["sprint_id"]; ok {
		sp, err := httpx.NullableInt(v)
		if err != nil {
			return err
		}
		if !eqPtr(sp, s.SprintID) {
			if s.ParentID != nil {
				return httpx.NewError(400, "subtask_sprint", "subtasks follow their parent's sprint")
			}
			if epic, err := planning.IsEpicType(tx, s.TypeID); err != nil {
				return err
			} else if epic && sp != nil {
				return errEpicSprint
			}
			if err := checkSprint(tx, s.ProjectID, sp); err != nil {
				return err
			}
			sprint = sp
			if err := AddActivity(tx, s.ID, u.ID, "updated", "sprint", sprintName(tx, s.SprintID), sprintName(tx, sp)); err != nil {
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
	if _, err := tx.Exec(`UPDATE issues SET lane_id = ?, sprint_id = ?, rank = ?, updated_at = ? WHERE id = ?`, lane, sprint, rank, store.Now(), s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
	for _, n := range notes {
		svc.Notifier.Notify(n)
	}
	ns, err := IssueByID(svc.DB, s.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, ns)
	return nil
}

// Delete serves DELETE /api/issues/{key}, including subtasks and attachment files.
func (svc *Service) Delete(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	files, err := storedNames(svc.DB, `SELECT stored_name FROM attachments WHERE issue_id = ? OR issue_id IN (SELECT id FROM issues WHERE parent_id = ?)`, s.ID, s.ID)
	if err != nil {
		return err
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.ChildCount > 0 { // an epic: its issues stay, without epic (recorded on each of them)
		if err := releaseChildren(tx, s.ID, u.ID, s.Key); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM issues WHERE id = ?`, s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.removeFiles(files)
	if s.ParentID != nil {
		_ = AddActivity(svc.DB, *s.ParentID, u.ID, "subtask_deleted", "", s.Key, "")
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssueDeleted, IssueKey: s.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// Watch subscribes the current user to the issue.
func (svc *Service) Watch(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, _, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if err := AddWatcher(svc.DB, s.ID, u.ID); err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, map[string]any{"watching": true})
	return nil
}

// Unwatch unsubscribes the current user.
func (svc *Service) Unwatch(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, _, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if _, err := svc.DB.Exec(`DELETE FROM watchers WHERE issue_id = ? AND user_id = ?`, s.ID, u.ID); err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, map[string]any{"watching": false})
	return nil
}

// ---------- search ----------

// Search serves GET /api/search?q=…&project=KEY&epic=KEY|none&limit=N across visible projects. epic
// narrows the hits to one epic's issues (subtasks count with their parent) or, with "none", to issues
// without epic (epics themselves excluded); limit is 1–100 (default 30).
func (svc *Service) Search(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 2 {
		httpx.WriteJSON(w, 200, []domain.IssueSummary{})
		return nil
	}
	like := textx.LikeContains(q)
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
	// An issue's epic: its own, or (subtasks) its parent's.
	const epicOf = `COALESCE(i.epic_id, (SELECT pi.epic_id FROM issues pi WHERE pi.id = i.parent_id))`
	switch ek := strings.TrimSpace(r.URL.Query().Get("epic")); {
	case ek == "":
	case strings.EqualFold(ek, "none"):
		where += ` AND ` + epicOf + ` IS NULL AND NOT EXISTS (SELECT 1 FROM issue_types t WHERE t.id = i.type_id AND t.is_epic = 1)`
	default:
		e, _, err := svc.ForUser(u, ek) // 404 for unknown issues and projects the caller can't see
		if err != nil {
			return err
		}
		if err := checkEpic(svc.DB, e.ProjectID, e.ID); err != nil {
			return err
		}
		where += ` AND ` + epicOf + ` = ?`
		args = append(args, e.ID)
	}
	limit := 30
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return httpx.NewError(400, "validation", "limit must be between 1 and 100")
		}
		limit = n
	}
	res, err := queryIssues(svc.DB, where+` ORDER BY (p.key || '-' || i.number) = ? COLLATE NOCASE DESC, i.updated_at DESC LIMIT ?`, append(args, q, limit)...)
	if err != nil {
		return err
	}
	hits, err := searchHits(svc.DB, res, q)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, hits)
	return nil
}

// searchHits adds project, status, type, assignee, epic and a description snippet to search results.
func searchHits(q store.Querier, res []domain.IssueSummary, query string) ([]domain.SearchHit, error) {
	hits := make([]domain.SearchHit, len(res))
	if len(res) == 0 {
		return hits, nil
	}
	idx := map[int64]int{}
	ph := make([]string, len(res))
	args := make([]any, len(res))
	for n, s := range res {
		hits[n].IssueSummary = s
		idx[s.ID] = n
		ph[n], args[n] = "?", s.ID
	}
	rows, err := q.Query(`SELECT i.id, p.name, l.name, l.is_done,
		l.id = (SELECT f.id FROM lanes f WHERE f.project_id = i.project_id ORDER BY f.position, f.id LIMIT 1),
		t.name, t.icon, t.color, COALESCE(t.is_epic, 0), u.name, e.title, i.description
		FROM issues i JOIN projects p ON p.id = i.project_id JOIN lanes l ON l.id = i.lane_id
		LEFT JOIN issue_types t ON t.id = i.type_id LEFT JOIN users u ON u.id = i.assignee_id
		LEFT JOIN issues e ON e.id = COALESCE(i.epic_id, (SELECT pi.epic_id FROM issues pi WHERE pi.id = i.parent_id))
		WHERE i.id IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var done, first bool
		var desc string
		var h domain.SearchHit
		if err := rows.Scan(&id, &h.ProjectName, &h.Status, &done, &first, &h.TypeName, &h.TypeIcon, &h.TypeColor, &h.IsEpic,
			&h.AssigneeName, &h.EpicTitle, &desc); err != nil {
			return nil, err
		}
		n, ok := idx[id]
		if !ok {
			continue
		}
		h.IssueSummary = hits[n].IssueSummary
		h.StatusTone = map[bool]string{true: "todo", false: "active"}[first]
		if done {
			h.StatusTone = "done"
		}
		if !containsFold(h.Title, query) {
			h.Snippet = snippet(desc, query)
		}
		hits[n] = h
	}
	return hits, rows.Err()
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// snippet returns about 120 characters of text around the first match of query (whitespace collapsed).
func snippet(text, query string) string {
	text = strings.Join(strings.Fields(text), " ")
	r, lr := []rune(text), []rune(strings.ToLower(text))
	qr := []rune(strings.ToLower(query))
	at := -1
	for i := 0; i+len(qr) <= len(lr); i++ {
		if string(lr[i:i+len(qr)]) == string(qr) {
			at = i
			break
		}
	}
	if at < 0 {
		return ""
	}
	const before, total = 40, 120
	from := max(0, at-before)
	to := min(len(r), from+total)
	out := string(r[from:to])
	if from > 0 {
		out = "…" + out
	}
	if to < len(r) {
		out += "…"
	}
	return out
}

// ---------- estimates (story points / hours) ----------

// ValidEstimate checks 0 ≤ v ≤ 9999 and rounds to two decimals (nil is valid).
func ValidEstimate(v *float64) error {
	if v == nil {
		return nil
	}
	if *v < 0 || *v > 9999 || *v != *v {
		return httpx.NewError(400, "invalid_estimate", "estimate must be between 0 and 9999")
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

// UnassignUser clears userID as assignee on all issues (used when a user is deleted), records
// the change in each issue's history as actorID and returns the affected issue keys per project.
func (svc *Service) UnassignUser(q store.Querier, userID, actorID int64) (map[int64][]string, error) {
	rows, err := q.Query(`SELECT i.id, i.project_id, p.key || '-' || i.number FROM issues i JOIN projects p ON p.id = i.project_id WHERE i.assignee_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	type hit struct {
		id, project int64
		key         string
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if err := rows.Scan(&h.id, &h.project, &h.key); err != nil {
			rows.Close()
			return nil, err
		}
		hits = append(hits, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	name := access.UserName(q, &userID)
	out := map[int64][]string{}
	for _, h := range hits {
		if _, err := q.Exec(`UPDATE issues SET assignee_id = NULL, updated_at = ? WHERE id = ?`, store.Now(), h.id); err != nil {
			return nil, err
		}
		if err := AddActivity(q, h.id, actorID, "updated", "assignee", name, ""); err != nil {
			return nil, err
		}
		out[h.project] = append(out[h.project], h.key)
	}
	return out, nil
}
