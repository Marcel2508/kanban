package writer

// Issues: fields, parents, epics and the epic rules.

import (
	"database/sql"
	"errors"
	"fmt"
	"kanban/internal/importer"
	"kanban/internal/issues"
	"kanban/internal/planning"
	"kanban/internal/projects"
	"kanban/internal/store"
	"kanban/internal/textx"
	"sort"
	"strconv"
	"strings"
)

func (w *importWriter) writeIssues() error {
	order := make([]*importer.Issue, 0, len(w.b.Issues))
	for i := range w.b.Issues {
		order = append(order, &w.b.Issues[i])
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].Rank < order[j].Rank })

	// Plan numbers and existing rows in one read transaction.
	if err := w.batch(func(tx *sql.Tx) error { return w.planIssues(tx, order) }); err != nil {
		return err
	}
	var maxRank float64
	if err := w.batch(func(tx *sql.Tx) error {
		var m sql.NullFloat64
		err := tx.QueryRow(`SELECT MAX(rank) FROM issues WHERE project_id = ?`, w.pid).Scan(&m)
		maxRank = m.Float64
		return err
	}); err != nil {
		return err
	}
	pos := 0
	for start := 0; start < len(order); start += importBatchSize {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		end := min(start+importBatchSize, len(order))
		chunk := order[start:end]
		if err := w.batch(func(tx *sql.Tx) error {
			for _, is := range chunk {
				pos++
				if err := w.writeIssue(tx, is, maxRank+float64(pos)*issues.RankStep); err != nil {
					return fmt.Errorf("%s: %w", firstNonEmpty(is.Key, is.ExternalID), err)
				}
			}
			return nil
		}); err != nil {
			return err
		}
		if len(order) > importBatchSize {
			w.logf("  %d/%d issues", end, len(order))
		}
	}
	return nil
}

func (w *importWriter) planIssues(tx *sql.Tx, order []*importer.Issue) error {
	used := map[int64]bool{}
	var maxNum int64
	rows, err := tx.Query(`SELECT number FROM issues WHERE project_id = ?`, w.pid)
	if err != nil {
		return err
	}
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		used[n] = true
		maxNum = max(maxNum, n)
	}
	rows.Close()
	var next int64
	_ = tx.QueryRow(`SELECT next_number FROM projects WHERE id = ?`, w.pid).Scan(&next)
	maxNum = max(maxNum, next-1)

	var needNumber []*importer.Issue
	for _, is := range order {
		if id, ok := w.mapped("issue", is.ExternalID); ok {
			var num int64
			if err := tx.QueryRow(`SELECT number FROM issues WHERE id = ? AND project_id = ?`, id, w.pid).Scan(&num); err == nil {
				w.issues[is.ExternalID], w.numbers[is.ExternalID], w.existing[is.ExternalID] = id, num, true
				continue
			}
		}
		if is.Number > 0 && !used[is.Number] {
			used[is.Number] = true
			w.numbers[is.ExternalID] = is.Number
			maxNum = max(maxNum, is.Number)
		} else {
			needNumber = append(needNumber, is)
		}
	}
	for _, is := range needNumber {
		maxNum++
		used[maxNum] = true
		w.numbers[is.ExternalID] = maxNum
	}
	for _, is := range order {
		old := w.oldKey(is)
		nk := w.projectKey + "-" + strconv.FormatInt(w.numbers[is.ExternalID], 10)
		if old != "" && !strings.EqualFold(old, nk) {
			w.keyChanges[old] = nk
			w.rep.KeyChanges = append(w.rep.KeyChanges, KeyChange{Old: old, New: nk})
		}
	}
	return nil
}

func (w *importWriter) writeIssue(tx *sql.Tx, is *importer.Issue, rank float64) error {
	title := textx.CleanTitle(is.Title)
	if title == "" {
		title = w.tr("(ohne Titel)", "(untitled)")
	}
	desc := strings.TrimSpace(w.rewriteText(is.Description))
	if textx.RuneLen(desc) > textx.MaxDescription {
		desc = textx.CutRunes(desc, textx.MaxDescription)
		w.rep.warn("%s: description truncated (too long)", firstNonEmpty(is.Key, is.ExternalID))
	}
	prio := strings.ToLower(strings.TrimSpace(is.Priority))
	if !issues.ValidPriority(prio) {
		prio = "medium"
	}
	lane := w.lanes[is.StatusID]
	if lane == 0 {
		lane = w.firstLane
		if is.StatusID != "" {
			w.rep.warn("%s: unknown status %q — placed in the first lane", firstNonEmpty(is.Key, is.ExternalID), is.StatusID)
		}
	}
	var assignee, sprint, version any
	typeID, err := w.issueType(tx, is)
	if err != nil {
		return err
	}
	if id := w.users[is.AssigneeID]; id != 0 {
		assignee = id
	}
	reporter := w.actor.ID
	if id := w.users[is.ReporterID]; id != 0 {
		reporter = id
	}
	if id := w.sprints[is.SprintID]; id != 0 {
		sprint = id
	}
	if id := w.versions[is.VersionID]; id != 0 {
		version = id
	}
	var estimate any
	if is.Estimate != nil {
		e := *is.Estimate
		if err := issues.ValidEstimate(&e); err != nil {
			w.rep.warn("%s: invalid estimate %v ignored", firstNonEmpty(is.Key, is.ExternalID), *is.Estimate)
		} else {
			estimate = e
		}
	}
	now := store.Now()
	created := importTime(is.CreatedAt, now)
	updated := importTime(is.UpdatedAt, created)

	// Epics: never in a sprint; only they carry the roadmap dates.
	effType, _ := typeID.(int64)
	if effType == 0 && w.existing[is.ExternalID] { // no type in the source: the issue keeps its own
		var t sql.NullInt64
		if err := tx.QueryRow(`SELECT type_id FROM issues WHERE id = ?`, w.issues[is.ExternalID]).Scan(&t); err != nil {
			return err
		}
		effType = t.Int64
	}
	isEpic := w.epicType != 0 && effType == w.epicType
	start, target := w.epicDates(is, isEpic)
	after := isEpic && is.StartAfterRelease
	if sid, ok := sprint.(int64); isEpic && ok && !w.sprintClosed(tx, sid) {
		sprint = nil
		w.rep.warn("%s: epics are not planned in sprints — imported without sprint", firstNonEmpty(is.Key, is.ExternalID))
	}

	if w.existing[is.ExternalID] {
		id := w.issues[is.ExternalID]
		if _, err := tx.Exec(`UPDATE issues SET title = ?, description = ?, lane_id = ?, assignee_id = ?, priority = ?, estimate = ?, sprint_id = ?, version_id = ?, type_id = COALESCE(?, type_id),
			start_date = CASE WHEN ? THEN NULL ELSE COALESCE(?, start_date) END, target_date = COALESCE(?, target_date),
			start_after_release = CASE WHEN ? THEN 1 WHEN ? IS NOT NULL THEN 0 ELSE start_after_release END, updated_at = ? WHERE id = ?`,
			title, desc, lane, assignee, prio, estimate, sprint, version, typeID, after, start, target, after, start, updated, id); err != nil {
			return err
		}
		w.rep.count("issues").Updated++
		if isEpic {
			w.epics[id] = true
			w.rep.count("epics").Updated++
		}
		w.touchedIssues[id] = true
		return w.writeLabels(tx, id, is)
	}
	res, err := tx.Exec(`INSERT INTO issues (project_id, number, title, description, lane_id, sprint_id, parent_id, priority, assignee_id, reporter_id, rank, created_at, updated_at, estimate, version_id, type_id, start_date, target_date, start_after_release)
		VALUES (?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.pid, w.numbers[is.ExternalID], title, desc, lane, sprint, prio, assignee, reporter, rank, created, updated, estimate, version, typeID, start, target, after)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	w.issues[is.ExternalID] = id
	if isEpic {
		w.epics[id] = true
		w.rep.count("epics").Created++
	}
	w.touchedIssues[id] = true
	if err := w.setMap(tx, "issue", is.ExternalID, id); err != nil {
		return err
	}
	if err := issues.AddActivity(tx, id, w.actor.ID, "imported", "", "", strings.TrimSpace(w.source+" "+w.oldKey(is))); err != nil {
		return err
	}
	if err := issues.AddWatcher(tx, id, reporter); err != nil {
		return err
	}
	if a, ok := assignee.(int64); ok {
		if err := issues.AddWatcher(tx, id, a); err != nil {
			return err
		}
	}
	w.rep.count("issues").Created++
	return w.writeLabels(tx, id, is)
}

// epicDates returns the roadmap dates to store (nil = NULL). Only epics carry them; a start after
// the target is dropped.
func (w *importWriter) epicDates(is *importer.Issue, isEpic bool) (start, target any) {
	ref := firstNonEmpty(is.Key, is.ExternalID)
	if !isEpic {
		if strings.TrimSpace(is.StartDate+is.TargetDate) != "" || is.StartAfterRelease {
			w.rep.warn("%s: start/target date ignored — only epics carry them", ref)
		}
		return nil, nil
	}
	day := func(s, what string) any {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		d := validDay(s)
		if d == nil {
			w.rep.warn("%s: invalid %s date %q ignored", ref, what, s)
		}
		return d
	}
	target = day(is.TargetDate, "target")
	if is.StartAfterRelease { // the start is computed from the versions
		return nil, target
	}
	start = day(is.StartDate, "start")
	if s, ok := start.(string); ok {
		if t, ok := target.(string); ok && s > t {
			w.rep.warn("%s: start date %s is after the target date %s — start date ignored", ref, s, t)
			start = nil
		}
	}
	return start, target
}

// issueType maps the source issue type by name to a project type, creating it if missing
// (nil when the source has none).
func (w *importWriter) issueType(tx *sql.Tx, is *importer.Issue) (any, error) {
	if strings.TrimSpace(is.Type) == "" {
		return nil, nil
	}
	name, err := planning.CleanTypeName(is.Type)
	if err != nil {
		w.rep.warn("%s: issue type %q skipped: %v", firstNonEmpty(is.Key, is.ExternalID), is.Type, err)
		return nil, nil
	}
	id, err := w.ensureType(tx, name, "", "")
	if err != nil {
		return nil, err
	}
	return id, nil
}

// writeLabels gives an issue exactly the bundle's labels, creating missing project labels by name.
func (w *importWriter) writeLabels(tx *sql.Tx, issueID int64, is *importer.Issue) error {
	if _, err := tx.Exec(`DELETE FROM issue_labels WHERE issue_id = ?`, issueID); err != nil {
		return err
	}
	for _, raw := range is.Labels {
		name, err := planning.CleanLabelName(raw)
		if err != nil {
			if strings.TrimSpace(raw) != "" {
				w.rep.warn("%s: label %q skipped: %v", firstNonEmpty(is.Key, is.ExternalID), raw, err)
			}
			continue
		}
		id, err := w.ensureLabel(tx, name, "")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO issue_labels (issue_id, label_id) VALUES (?, ?)`, issueID, id); err != nil {
			return err
		}
	}
	return nil
}

// isEpicIssue reports whether the local issue id is an epic of the target project.
func (w *importWriter) isEpicIssue(tx *sql.Tx, id int64) (bool, error) {
	if w.epicType == 0 || id == 0 {
		return false, nil
	}
	if epic, ok := w.epics[id]; ok {
		return epic, nil
	}
	var tid sql.NullInt64
	err := tx.QueryRow(`SELECT type_id FROM issues WHERE id = ? AND project_id = ?`, id, w.pid).Scan(&tid)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && tid.Int64 == w.epicType, err
}

// becomesSubtask reports whether a bundle issue ends up as a subtask: it has a parent that is
// neither an epic (then it joins the epic instead) nor itself (it is no epic either).
func (w *importWriter) becomesSubtask(tx *sql.Tx, is *importer.Issue) (bool, error) {
	if is.ParentID == "" || is.ParentID == is.ExternalID || w.epics[w.issues[is.ExternalID]] {
		return false, nil
	}
	pid := w.issues[is.ParentID]
	if pid == 0 {
		pid = w.mappedIssue(tx, is.ParentID)
	}
	if pid == 0 { // the parent is neither imported nor known: the issue stays top-level
		return false, nil
	}
	epic, err := w.isEpicIssue(tx, pid)
	return !epic, err
}

// sprintClosed reports whether a local sprint is closed (history an epic may keep).
func (w *importWriter) sprintClosed(tx *sql.Tx, id int64) bool {
	var state string
	return tx.QueryRow(`SELECT state FROM sprints WHERE id = ?`, id).Scan(&state) == nil && state == "closed"
}

// mappedIssue returns the local id of an issue an earlier run imported into the target project
// (0 if there is none; the import map is per source, so an id may belong to another project).
func (w *importWriter) mappedIssue(tx *sql.Tx, ext string) int64 {
	id, ok := w.mapped("issue", ext)
	if !ok {
		return 0
	}
	var n int
	if tx.QueryRow(`SELECT COUNT(*) FROM issues WHERE id = ? AND project_id = ?`, id, w.pid).Scan(&n); n != 1 {
		return 0
	}
	return id
}

// writeParents sets subtask parents (one level). Deeper hierarchies become "relates" links;
// epics are never subtasks, and a subtask of an epic joins the epic instead.
func (w *importWriter) writeParents(tx *sql.Tx) error {
	for i := range w.b.Issues {
		is := &w.b.Issues[i]
		id := w.issues[is.ExternalID]
		if id == 0 {
			continue
		}
		ref := firstNonEmpty(is.Key, is.ExternalID)
		var parent any
		if is.ParentID != "" && is.ParentID != is.ExternalID {
			pid := w.issues[is.ParentID]
			p := w.byExt[is.ParentID]
			if pid == 0 {
				if pid = w.mappedIssue(tx, is.ParentID); pid == 0 {
					w.rep.warn("%s: parent issue %s is not part of the import", ref, is.ParentID)
				}
			}
			parentIsEpic, err := w.isEpicIssue(tx, pid)
			if err != nil {
				return err
			}
			parentIsSubtask := false
			parentRef := is.ParentID
			if p != nil && pid != 0 && !parentIsEpic {
				if parentIsSubtask, err = w.becomesSubtask(tx, p); err != nil {
					return err
				}
				parentRef = firstNonEmpty(p.Key, p.ExternalID)
			} else if pid != 0 && !parentIsEpic { // a parent from an earlier run: is it a subtask there?
				if err := tx.QueryRow(`SELECT parent_id IS NOT NULL FROM issues WHERE id = ?`, pid).Scan(&parentIsSubtask); err != nil {
					return err
				}
			}
			switch {
			case pid == 0:
			case w.epics[id]:
				// epics are never subtasks → keep the relation as a link
				w.b.Links = append(w.b.Links, importer.Link{Type: "relates", SourceID: is.ParentID, TargetID: is.ExternalID})
				w.rep.warn("%s: epics cannot be subtasks — imported as a \"relates\" link to its parent %s", ref, is.ParentID)
				pid = 0
			case parentIsEpic:
				// epics have no subtasks: the subtask becomes a top-level issue of the epic
				w.parentEpic[is.ExternalID] = pid
				w.rep.warn("%s: sub-task of an epic — imported as an issue of the epic", ref)
				pid = 0
			case parentIsSubtask:
				// parent is itself a subtask → keep the relation as a link
				w.b.Links = append(w.b.Links, importer.Link{Type: "relates", SourceID: is.ParentID, TargetID: is.ExternalID})
				w.rep.warn("%s: multi-level hierarchy — imported as a \"relates\" link to %s", ref, parentRef)
				pid = 0
			}
			if pid != 0 && pid != id {
				parent = pid
			}
		}
		if parent == nil {
			if w.existing[is.ExternalID] {
				if _, err := tx.Exec(`UPDATE issues SET parent_id = NULL WHERE id = ? AND parent_id IS NOT NULL`, id); err != nil {
					return err
				}
			}
			continue
		}
		// a subtask follows its parent's sprint and epic (same rule as the UI)
		if _, err := tx.Exec(`UPDATE issues SET parent_id = ?, sprint_id = (SELECT sprint_id FROM issues WHERE id = ?), epic_id = NULL WHERE id = ?`, parent, parent, id); err != nil {
			return err
		}
	}
	return nil
}

// writeEpics sets epic membership once all issues exist. Memberships that the rules do not allow
// (epic of an epic, subtask with an epic of its own, target is no epic) become "relates" links.
// Finally it brings the project's issues in line with the epic rules (an earlier run or a type
// that just became the epic type may have left issues that break them).
func (w *importWriter) writeEpics(tx *sql.Tx) error {
	cnt := func() *Count { return w.rep.count("memberships") } // the report row only when there are epics
	for i := range w.b.Issues {
		is := &w.b.Issues[i]
		id := w.issues[is.ExternalID]
		if id == 0 {
			continue
		}
		// A sub-task of an epic joins that epic, unless it names a (usable) epic of its own.
		parentEpic := w.parentEpic[is.ExternalID]
		skip := func() {
			if parentEpic == 0 {
				cnt().Skipped++
			}
		}
		fallback := func(is *importer.Issue, reason string) {
			w.b.Links = append(w.b.Links, importer.Link{Type: "relates", SourceID: is.EpicID, TargetID: is.ExternalID})
			w.rep.warn("%s: %s — imported as a \"relates\" link to %s", firstNonEmpty(is.Key, is.ExternalID), reason, is.EpicID)
			skip()
		}
		var epic int64
		switch {
		case is.EpicID == "":
		case is.EpicID == is.ExternalID:
			w.rep.warn("%s: an issue cannot be its own epic", firstNonEmpty(is.Key, is.ExternalID))
			skip()
		case w.epics[id]:
			fallback(is, "epics cannot belong to an epic")
		default:
			if epic = w.issues[is.EpicID]; epic == 0 {
				epic = w.mappedIssue(tx, is.EpicID)
			}
			var parent sql.NullInt64
			if err := tx.QueryRow(`SELECT parent_id FROM issues WHERE id = ?`, id).Scan(&parent); err != nil {
				return err
			}
			isEpic, err := w.isEpicIssue(tx, epic)
			if err != nil {
				return err
			}
			switch {
			case epic == 0:
				if parentEpic == 0 {
					w.rep.warn("%s: epic %s is not part of the import — imported without epic", firstNonEmpty(is.Key, is.ExternalID), is.EpicID)
				} else {
					w.rep.warn("%s: epic %s is not part of the import — imported as an issue of its parent's epic", firstNonEmpty(is.Key, is.ExternalID), is.EpicID)
				}
				skip()
			case parent.Valid:
				epic = 0
				fallback(is, "subtasks belong to their parent's epic")
			case !isEpic:
				epic = 0
				fallback(is, fmt.Sprintf("%s is not an epic in project %s", is.EpicID, w.projectKey))
			}
		}
		if epic == 0 {
			epic = parentEpic
		}
		if epic == 0 {
			if w.existing[is.ExternalID] {
				if _, err := tx.Exec(`UPDATE issues SET epic_id = NULL WHERE id = ? AND epic_id IS NOT NULL`, id); err != nil {
					return err
				}
			}
			continue
		}
		if _, err := tx.Exec(`UPDATE issues SET epic_id = ? WHERE id = ?`, epic, id); err != nil {
			return err
		}
		if w.existing[is.ExternalID] {
			cnt().Updated++
		} else {
			cnt().Created++
		}
	}
	if err := w.enforceEpicRules(tx); err != nil {
		return err
	}
	return w.writeCustomers(tx)
}

// writeCustomers makes the epics with a customer customer tickets again (support boards only):
// the customer is found by name, or created, and gets access to the board.
func (w *importWriter) writeCustomers(tx *sql.Tx) error {
	var support bool
	if err := tx.QueryRow(`SELECT is_support FROM projects WHERE id = ?`, w.pid).Scan(&support); err != nil {
		return err
	}
	customers := map[string]int64{}
	for i := range w.b.Issues {
		is := &w.b.Issues[i]
		name := textx.CleanName(is.Customer)
		id := w.issues[is.ExternalID]
		if name == "" || id == 0 {
			continue
		}
		epic, err := w.isEpicIssue(tx, id)
		if err != nil {
			return err
		}
		if !support || !epic {
			w.rep.warn("%s: customer %q dropped (only epics of a support board are customer tickets)", firstNonEmpty(is.Key, is.ExternalID), name)
			continue
		}
		cid, ok := customers[strings.ToLower(name)]
		if !ok {
			err := tx.QueryRow(`SELECT id FROM customers WHERE name = ?`, name).Scan(&cid)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				c, err := projects.InsertCustomer(tx, name, store.Now())
				if err != nil {
					return err
				}
				cid = c.ID
				w.rep.count("customers").Created++
			case err != nil:
				return err
			default:
				// Same name, same customer: its accounts here see the imported tickets.
				w.rep.warn("customer %q exists here already: its accounts see the imported tickets of it", name)
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO project_customers (project_id, customer_id) VALUES (?, ?)`, w.pid, cid); err != nil {
				return err
			}
			customers[strings.ToLower(name)] = cid
		}
		if _, err := tx.Exec(`UPDATE issues SET customer_id = ?, conversation_customer_id = ?, customer_lane_id = lane_id,
			customer_done = (SELECT is_done FROM lanes WHERE id = issues.lane_id) WHERE id = ?`, cid, cid, id); err != nil {
			return err
		}
	}
	return nil
}

// enforceEpicRules makes the project's issues follow the epic rules: subtasks of epics join the
// epic instead, epics have no parent, sprint or epic, only top-level issues belong to an epic (of
// this project), and only epics carry roadmap dates.
func (w *importWriter) enforceEpicRules(tx *sql.Tx) error {
	res, err := tx.Exec(`UPDATE issues SET epic_id = parent_id, parent_id = NULL
		WHERE project_id = ? AND parent_id IN (SELECT id FROM issues WHERE project_id = ? AND type_id = ?) AND (type_id IS NULL OR type_id != ?)`,
		w.pid, w.pid, w.epicType, w.epicType)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		w.rep.warn("%d sub-tasks of epics became issues of the epic (epics have no subtasks)", n)
	}
	// Each correction is reported with the number of issues it changed (also issues that are not
	// part of this import, e.g. issues added to an epic here whose type the source changed).
	for _, st := range []struct {
		q    string
		args []any
		warn string
	}{
		{`UPDATE issues SET parent_id = NULL, epic_id = NULL
			WHERE project_id = ? AND type_id = ? AND (parent_id IS NOT NULL OR epic_id IS NOT NULL)`,
			[]any{w.pid, w.epicType}, "%d epics left their parent or epic (epics are never subtasks and belong to no epic)"},
		{`UPDATE issues SET sprint_id = NULL
			WHERE project_id = ? AND type_id = ? AND sprint_id IN (SELECT id FROM sprints WHERE state != 'closed')`,
			[]any{w.pid, w.epicType}, "%d epics left their open sprint (epics are not planned in sprints)"},
		{`UPDATE issues SET epic_id = NULL WHERE project_id = ? AND epic_id IS NOT NULL
			AND (parent_id IS NOT NULL OR epic_id NOT IN (SELECT id FROM issues WHERE project_id = ? AND type_id = ?))`,
			[]any{w.pid, w.pid, w.epicType}, "%d issues left an epic that is no epic any more, or are subtasks (subtasks follow their parent's epic)"},
		{`UPDATE issues SET start_date = NULL, target_date = NULL, start_after_release = 0 WHERE project_id = ? AND (type_id IS NULL OR type_id != ?)
			AND (start_date IS NOT NULL OR target_date IS NOT NULL OR start_after_release = 1)`,
			[]any{w.pid, w.epicType}, "%d issues that are no epics lost their start / target date (only epics carry them)"},
	} {
		res, err := tx.Exec(st.q, st.args...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			w.rep.warn(st.warn, n)
		}
	}
	return nil
}
