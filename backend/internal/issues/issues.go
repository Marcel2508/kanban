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
	(SELECT COUNT(*) FROM issues c JOIN lanes l ON l.id = c.lane_id WHERE c.epic_id = i.id AND l.is_done = 1),
	i.customer_id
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
	var customer sql.NullInt64
	dest := append([]any{&s.ID, &s.ProjectID, &s.Number, &s.Key, &s.Title, &s.LaneID, &sprint, &parent, &parentKey,
		&s.Priority, &assignee, &reporter, &s.Rank, &s.CreatedAt, &s.UpdatedAt,
		&s.SubtaskCount, &s.SubtaskDone, &s.CommentCount, &s.AttachmentCount, &estimate, &version, &labels, &typ,
		&epic, &epicKey, &start, &target, &s.ChildCount, &s.ChildDone, &customer}, extra...)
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
	s.CustomerID = store.NullInt(customer)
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

// statusTone is how a status reads at a glance: done, todo (the first lane) or active.
func statusTone(done, firstLane bool) string {
	switch {
	case done:
		return "done"
	case firstLane:
		return "todo"
	default:
		return "active"
	}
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

// eqPtr reports whether two optional values are equal (both nil or both set to the same value).
func eqPtr[T comparable](a, b *T) bool {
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

	num, err := NextNumber(tx, p.ID)
	if err != nil {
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
		rank = BottomRank(tx, p.ID)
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

// NextNumber takes the next issue number of project pid (in the caller's transaction).
func NextNumber(tx store.Querier, pid int64) (int64, error) {
	var num int64
	err := tx.QueryRow(`UPDATE projects SET next_number = next_number + 1 WHERE id = ? RETURNING next_number - 1`, pid).Scan(&num)
	return num, err
}

// BottomRank is the rank of a new issue at the end of project pid's list.
func BottomRank(q store.Querier, pid int64) float64 {
	var m sql.NullFloat64
	_ = q.QueryRow(`SELECT MAX(rank) FROM issues WHERE project_id = ?`, pid).Scan(&m)
	return m.Float64 + RankStep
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
	rows, err := svc.DB.Query(`SELECT c.id, c.user_id, COALESCE(u.name, ''), c.body, c.created_at, c.updated_at, c.visibility, c.from_customer OR COALESCE(u.customer_id IS NOT NULL, 0)
		FROM comments c LEFT JOIN users u ON u.id = c.user_id WHERE c.issue_id = ? ORDER BY c.created_at, c.id`, s.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c domain.Comment
		var uid sql.NullInt64
		if err := rows.Scan(&c.ID, &uid, &c.UserName, &c.Body, &c.CreatedAt, &c.UpdatedAt, &c.Visibility, &c.ByCustomer); err != nil {
			rows.Close()
			return nil, err
		}
		c.UserID = store.NullInt(uid)
		d.Comments = append(d.Comments, c)
	}
	rows.Close()

	d.Attachments = []domain.Attachment{}
	rows, err = svc.DB.Query(`SELECT a.id, a.user_id, COALESCE(u.name, ''), a.filename, a.mime, a.size, a.created_at, a.external FROM attachments a LEFT JOIN users u ON u.id = a.user_id WHERE a.issue_id = ? ORDER BY a.created_at, a.id`, s.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var at domain.Attachment
		var uid sql.NullInt64
		if err := rows.Scan(&at.ID, &uid, &at.UserName, &at.Filename, &at.Mime, &at.Size, &at.CreatedAt, &at.External); err != nil {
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

	if d.WatcherIDs, err = store.IDs(svc.DB, `SELECT user_id FROM watchers WHERE issue_id = ?`, s.ID); err != nil {
		return nil, err
	}
	if s.CustomerID != nil {
		d.CustomerName = CustomerName(svc.DB, s.CustomerID)
		if d.Contacts, err = ContactsOf(svc.DB, s.ID); err != nil {
			return nil, err
		}
		if !access.CanEdit(role) { // viewers see who, not their addresses
			for i := range d.Contacts {
				d.Contacts[i].Email = ""
			}
		}
	}
	return d, nil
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
	// svc.DB, and doing that while holding a tx can exhaust the connection pool under load.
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

	p := &issuePatch{tx: tx, issue: s, userID: u.ID}
	if err := p.applyText(raw); err != nil {
		return err
	}
	newType, err := p.applyVersionAndType(raw)
	if err != nil {
		return err
	}
	// The epic rules come before parent and sprint: they drop the keys an epic must not change.
	if err := p.applyEpicFields(raw, newType); err != nil {
		return err
	}
	if err := p.applyCustomer(raw, newType); err != nil {
		return err
	}
	if err := p.applyLabels(raw); err != nil {
		return err
	}
	if err := p.applyEstimate(raw); err != nil {
		return err
	}
	if err := p.applyLane(raw); err != nil {
		return err
	}
	if _, ok := raw["assignee_id"]; ok {
		if err := p.applyAssignee(newAssignee); err != nil {
			return err
		}
	}
	if err := p.applyParentAndSprint(raw); err != nil {
		return err
	}
	if err := p.save(); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if p.changed() {
		svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
		for _, n := range p.notes {
			svc.Notifier.Notify(n)
		}
		svc.customerTicketDone(p, u.ID)
	}
	ns, err := IssueByID(svc.DB, s.ID)
	if err != nil {
		return err
	}
	// Files the team links in a customer ticket's description are the customer's to see.
	if _, edited := raw["description"]; edited || p.becameTicket {
		if ok, err := IsCustomerTicket(svc.DB, ns); err != nil {
			return err
		} else if ok {
			desc := store.ScalarString(svc.DB, `SELECT description FROM issues WHERE id = ?`, &ns.ID)
			if err := ShareLinkedFiles(svc.DB, ns.ID, desc); err != nil {
				return err
			}
		}
	}
	d, err := svc.issueDetail(ns, role)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, d)
	return nil
}

// issuePatch collects the column changes of one update (inside its transaction), records each
// change in the issue's history and gathers the notifications to send after the commit.
type issuePatch struct {
	tx     store.Querier
	issue  *domain.IssueSummary
	userID int64
	sets   []string
	args   []any
	// touched: something outside the issue's row changed (its labels), so updated_at moves too.
	touched bool
	notes   []notify.Notification
	// becameTicket: the issue became a customer ticket; newContacts: customer accounts added as
	// contacts (they are told after the commit).
	becameTicket bool
	newContacts  []int64
}

// set changes a column without a history entry.
func (p *issuePatch) set(col string, v any) {
	p.sets = append(p.sets, col+" = ?")
	p.args = append(p.args, v)
}

// record adds a history entry: field changed from oldV to newV.
func (p *issuePatch) record(field, oldV, newV string) error {
	return AddActivity(p.tx, p.issue.ID, p.userID, "updated", field, oldV, newV)
}

// change sets a column and records the change of field.
func (p *issuePatch) change(col string, v any, field, oldV, newV string) error {
	p.set(col, v)
	return p.record(field, oldV, newV)
}

// changed reports whether the update changes anything.
func (p *issuePatch) changed() bool { return len(p.sets) > 0 || p.touched }

// save writes the changed columns and moves updated_at (nothing when nothing changed).
func (p *issuePatch) save() error {
	if !p.changed() {
		return nil
	}
	p.set("updated_at", store.Now())
	_, err := p.tx.Exec(`UPDATE issues SET `+strings.Join(p.sets, ", ")+` WHERE id = ?`, append(p.args, p.issue.ID)...)
	return err
}

// applyText handles title, description and priority.
func (p *issuePatch) applyText(raw map[string]json.RawMessage) error {
	s := p.issue
	if v, ok := raw["title"]; ok {
		var t string
		if json.Unmarshal(v, &t) != nil || strings.TrimSpace(t) == "" {
			return httpx.BadRequest("title required")
		}
		t = textx.CleanTitle(t)
		if t != s.Title {
			if err := p.change("title", t, "title", s.Title, t); err != nil {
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
		if err := p.change("description", d, "description", "", ""); err != nil {
			return err
		}
	}
	if v, ok := raw["priority"]; ok {
		var pr string
		if json.Unmarshal(v, &pr) != nil || !priorities[pr] {
			return httpx.BadRequest("invalid priority")
		}
		if pr != s.Priority {
			if err := p.change("priority", pr, "priority", s.Priority, pr); err != nil {
				return err
			}
		}
	}
	return nil
}

// applyVersionAndType handles version and type; it returns the issue's type after the update.
func (p *issuePatch) applyVersionAndType(raw map[string]json.RawMessage) (*int64, error) {
	s, tx := p.issue, p.tx
	if v, ok := raw["version_id"]; ok {
		vid, err := httpx.NullableInt(v)
		if err != nil {
			return nil, err
		}
		if !eqPtr(vid, s.VersionID) {
			if err := planning.CheckVersion(tx, s.ProjectID, vid); err != nil {
				return nil, err
			}
			if err := p.change("version_id", vid, "version", planning.VersionName(tx, s.VersionID), planning.VersionName(tx, vid)); err != nil {
				return nil, err
			}
		}
	}
	newType := s.TypeID
	if v, ok := raw["type_id"]; ok {
		tid, err := httpx.NullableInt(v)
		if err != nil {
			return nil, err
		}
		if !eqPtr(tid, s.TypeID) {
			if err := planning.CheckType(tx, s.ProjectID, tid); err != nil {
				return nil, err
			}
			if err := p.change("type_id", tid, "type", planning.TypeName(tx, s.TypeID), planning.TypeName(tx, tid)); err != nil {
				return nil, err
			}
			newType = tid
		}
	}
	return newType, nil
}

func (p *issuePatch) applyLabels(raw map[string]json.RawMessage) error {
	v, ok := raw["label_ids"]
	if !ok {
		return nil
	}
	s, tx := p.issue, p.tx
	var ids []int64
	if json.Unmarshal(v, &ids) != nil {
		return httpx.BadRequest("label_ids must be a list of label ids")
	}
	ids, err := planning.CheckLabels(tx, s.ProjectID, ids)
	if err != nil {
		return err
	}
	if slices.Equal(ids, s.LabelIDs) {
		return nil
	}
	if err := setLabels(tx, s.ID, ids); err != nil {
		return err
	}
	p.touched = true
	return p.record("labels", planning.LabelNames(tx, s.LabelIDs), planning.LabelNames(tx, ids))
}

func (p *issuePatch) applyEstimate(raw map[string]json.RawMessage) error {
	v, ok := raw["estimate"]
	if !ok {
		return nil
	}
	var est *float64
	if json.Unmarshal(v, &est) != nil {
		return httpx.BadRequest("estimate must be a number or null")
	}
	if err := ValidEstimate(est); err != nil {
		return err
	}
	if eqPtr(est, p.issue.Estimate) {
		return nil
	}
	return p.change("estimate", est, "estimate", fmtEstimate(p.issue.Estimate), fmtEstimate(est))
}

// applyLane moves the issue to another lane; its watchers hear about the status change.
func (p *issuePatch) applyLane(raw map[string]json.RawMessage) error {
	v, ok := raw["lane_id"]
	if !ok {
		return nil
	}
	s, tx := p.issue, p.tx
	var l int64
	if json.Unmarshal(v, &l) != nil {
		return httpx.BadRequest("invalid lane")
	}
	if l == s.LaneID {
		return nil
	}
	if err := projects.CheckLane(tx, s.ProjectID, l); err != nil {
		return err
	}
	oldN, newN := projects.LaneName(tx, s.LaneID), projects.LaneName(tx, l)
	if err := p.change("lane_id", l, "lane", oldN, newN); err != nil {
		return err
	}
	p.notes = append(p.notes, notify.Notification{Kind: "status", IssueID: s.ID, ActorID: p.userID, Detail: oldN + " → " + newN})
	return nil
}

// applyAssignee sets the (already checked) assignee, who starts watching and gets notified.
func (p *issuePatch) applyAssignee(as *int64) error {
	s, tx := p.issue, p.tx
	if eqPtr(as, s.AssigneeID) {
		return nil
	}
	if err := p.change("assignee_id", as, "assignee", access.UserName(tx, s.AssigneeID), access.UserName(tx, as)); err != nil {
		return err
	}
	if as == nil {
		return nil
	}
	if err := AddWatcher(tx, s.ID, *as); err != nil {
		return err
	}
	p.notes = append(p.notes, notify.Notification{Kind: "assigned", IssueID: s.ID, ActorID: p.userID, Recipients: []int64{*as}})
	return nil
}

// applyParentAndSprint handles parent and sprint together: a subtask follows its parent's sprint
// (and epic), and the issue's subtasks follow its new sprint.
func (p *issuePatch) applyParentAndSprint(raw map[string]json.RawMessage) error {
	s, tx := p.issue, p.tx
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
			if err := p.change("parent_id", pid, "parent", issueKeyOf(tx, s.ParentID), issueKeyOf(tx, pid)); err != nil {
				return err
			}
			// A subtask belongs to its parent's epic, not to one of its own.
			if pid != nil && s.EpicID != nil && raw["epic_id"] == nil {
				if err := p.change("epic_id", nil, "epic", issueKeyOf(tx, s.EpicID), ""); err != nil {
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
					if err := p.change("epic_id", pe.Int64, "epic", "", issueKeyOf(tx, &pe.Int64)); err != nil {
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
	if !sprintChanged {
		return nil
	}
	if err := p.change("sprint_id", newSprint, "sprint", sprintName(tx, s.SprintID), sprintName(tx, newSprint)); err != nil {
		return err
	}
	// Subtasks follow their parent.
	_, err := tx.Exec(`UPDATE issues SET sprint_id = ? WHERE parent_id = ?`, newSprint, s.ID)
	return err
}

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
	// boards of other projects linked to it lose a linked issue (their links cascade away)
	linked, err := store.IDs(svc.DB, linkedProjectsSQL, s.ID, s.ProjectID)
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
	for _, pid := range linked {
		svc.Events.Publish(pid, realtime.Event{Type: realtime.TypeIssue, ActorID: u.ID})
	}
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
