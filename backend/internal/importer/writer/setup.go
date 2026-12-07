package writer

// Setup: project, labels and types, lanes, users, members, sprints and versions.

import (
	"database/sql"
	"errors"
	"fmt"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/importer"
	"kanban/internal/planning"
	"kanban/internal/store"
	"kanban/internal/textx"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func (w *importWriter) setup(tx *sql.Tx) error {
	if w.newProject {
		name := textx.CleanName(w.b.Project.Name)
		if name == "" {
			name = w.projectKey
		}
		desc := textx.CutRunes(strings.TrimSpace(w.b.Project.Description), textx.MaxMediumText)
		est := w.b.Project.Estimation
		if !domain.ValidEstimation(est) {
			est = "points"
		}
		if w.b.Project.IsSupport && w.useSprints {
			w.rep.warn("project %s is a support board: support boards run without sprints", w.projectKey)
			w.useSprints = false
		}
		res, err := tx.Exec(`INSERT INTO projects (key, name, description, use_sprints, estimation, is_support, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			w.projectKey, name, desc, w.useSprints, est, w.b.Project.IsSupport, store.Now())
		if err != nil {
			if store.IsUniqueErr(err) {
				return fmt.Errorf("project %s already exists", w.projectKey)
			}
			return err
		}
		w.pid, _ = res.LastInsertId()
		if _, err := tx.Exec(`INSERT INTO project_members (project_id, user_id, role) VALUES (?, ?, 'owner')`, w.pid, w.actor.ID); err != nil {
			return err
		}
		if err := w.setMap(tx, "project", w.projectExt(), w.pid); err != nil {
			return err
		}
	} else if len(w.b.Sprints) > 0 && !w.useSprints {
		w.rep.warn("project %s does not use sprints — sprints were imported but only show up once sprints are enabled in the project settings", w.projectKey)
	}
	if err := w.setupLanes(tx); err != nil {
		return err
	}
	if err := w.setupUsers(tx); err != nil {
		return err
	}
	if err := w.setupMembers(tx); err != nil {
		return err
	}
	if err := w.setupSprints(tx); err != nil {
		return err
	}
	if err := w.setupVersions(tx); err != nil {
		return err
	}
	return w.setupLabelsAndTypes(tx)
}

// setupLabelsAndTypes creates the bundle's label and issue type definitions (existing ones keep
// their configuration). A new project without any type information gets the default types.
func (w *importWriter) setupLabelsAndTypes(tx *sql.Tx) error {
	for _, l := range w.b.Labels {
		name, err := planning.CleanLabelName(l.Name)
		if err != nil {
			w.rep.warn("label %q skipped: %v", l.Name, err)
			continue
		}
		if _, err := w.ensureLabel(tx, name, l.Color); err != nil {
			return err
		}
	}
	var epicDefs []importer.IssueType
	for _, t := range w.b.IssueTypes {
		if t.IsEpic { // after the others, so that another type is (or becomes) the default
			epicDefs = append(epicDefs, t)
		}
	}
	// hasTypes: type information besides the epic type (the epic type cannot be the default)
	hasTypes := len(w.b.IssueTypes) > len(epicDefs)
	for _, t := range w.b.IssueTypes {
		if t.IsEpic {
			continue
		}
		name, err := planning.CleanTypeName(t.Name)
		if err != nil {
			w.rep.warn("issue type %q skipped: %v", t.Name, err)
			continue
		}
		id, err := w.ensureType(tx, name, t.Icon, t.Color)
		if err != nil {
			return err
		}
		// Only a new project takes over the bundle's default; an existing one keeps its own
		// (also on re-runs into the project an earlier run created).
		if t.IsDefault && w.newProject {
			if err := planning.MakeDefaultType(tx, w.pid, id); err != nil {
				return err
			}
		}
	}
	for i := range w.b.Issues {
		if typ := strings.TrimSpace(w.b.Issues[i].Type); typ != "" && !isEpicDef(epicDefs, typ) {
			hasTypes = true
		}
	}
	if w.newProject && !hasTypes {
		if err := planning.InsertDefaultTypes(tx, w.pid, w.lang()); err != nil {
			return err
		}
	}
	if len(epicDefs) > 0 {
		// The project's first type becomes its default, and the default can never be the epic
		// type: create the other types the issues use first (in the order the issues are written).
		order := make([]*importer.Issue, 0, len(w.b.Issues))
		for i := range w.b.Issues {
			order = append(order, &w.b.Issues[i])
		}
		sort.SliceStable(order, func(i, j int) bool { return order[i].Rank < order[j].Rank })
		for _, is := range order {
			name, err := planning.CleanTypeName(is.Type)
			if err != nil || isEpicDef(epicDefs, name) {
				continue // invalid names are reported per issue later
			}
			if _, err := w.ensureType(tx, name, "", ""); err != nil {
				return err
			}
		}
		for _, t := range epicDefs {
			if err := w.setupEpicType(tx, t); err != nil {
				return err
			}
		}
	}
	if id := planning.EpicTypeID(tx, w.pid); id != nil {
		w.epicType = *id
	}
	return nil
}

// epicsImportedAs reports whether an earlier run imported an issue of the source's epic type
// (by name) that is now of the project's epic type epicType.
func (w *importWriter) epicsImportedAs(tx *sql.Tx, name string, epicType int64) (bool, error) {
	for i := range w.b.Issues {
		is := &w.b.Issues[i]
		if n, err := planning.CleanTypeName(is.Type); err != nil || !strings.EqualFold(n, name) {
			continue
		}
		id, ok := w.mapped("issue", is.ExternalID)
		if !ok {
			continue
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM issues WHERE id = ? AND project_id = ? AND type_id = ?`, id, w.pid, epicType).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

func isEpicDef(defs []importer.IssueType, name string) bool {
	for _, t := range defs {
		if n, err := planning.CleanTypeName(t.Name); err == nil && strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// setupEpicType makes the bundle's epic type the project's epic type. A project has at most one:
// if it already has one, the bundle's type maps to it when the names are equal and is imported as
// a normal type otherwise (its issues are then no epics; memberships fall back to links).
func (w *importWriter) setupEpicType(tx *sql.Tx, t importer.IssueType) error {
	name, err := planning.CleanTypeName(t.Name)
	if err != nil {
		w.rep.warn("issue type %q skipped: %v", t.Name, err)
		return nil
	}
	if cur := planning.EpicTypeID(tx, w.pid); cur != nil {
		var curName string
		if err := tx.QueryRow(`SELECT name FROM issue_types WHERE id = ?`, *cur).Scan(&curName); err != nil {
			return err
		}
		if strings.EqualFold(curName, name) {
			w.types[strings.ToLower(name)] = *cur
			return nil
		}
		// A re-run after the epic type was renamed here: the source's epics, imported earlier,
		// are of the project's epic type. Keep mapping to it, or the re-run would turn them into
		// normal issues and drop their dates and members.
		renamed, err := w.epicsImportedAs(tx, name, *cur)
		if err != nil {
			return err
		}
		if renamed {
			w.types[strings.ToLower(name)] = *cur
			w.rep.warn("the source's epic type %q is mapped to the epic type %q of project %s (renamed after an earlier run)", name, curName, w.projectKey)
			return nil
		}
		if _, err := w.ensureType(tx, name, t.Icon, t.Color); err != nil {
			return err
		}
		w.rep.warn("project %s already has the epic type %q — the source's epic type %q was imported as a normal type; its issues are no epics and their members are linked (\"relates\") instead", w.projectKey, curName, name)
		return nil
	}
	id, err := w.ensureType(tx, name, t.Icon, t.Color)
	if err != nil {
		return err
	}
	var isDefault bool
	if err := tx.QueryRow(`SELECT is_default FROM issue_types WHERE id = ?`, id).Scan(&isDefault); err != nil {
		return err
	}
	if isDefault {
		w.rep.warn("issue type %q is the default type of project %s and cannot be its epic type — imported as a normal type", name, w.projectKey)
		return nil
	}
	// Same rule as in the project settings: issues that are subtasks or have subtasks cannot be epics.
	var conflicts int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM issues i WHERE i.type_id = ? AND (i.parent_id IS NOT NULL OR EXISTS (SELECT 1 FROM issues c WHERE c.parent_id = i.id))`, id).Scan(&conflicts); err != nil {
		return err
	}
	if conflicts > 0 {
		w.rep.warn("issue type %q cannot become the epic type of project %s: %d of its issues are subtasks or have subtasks — imported as a normal type", name, w.projectKey, conflicts)
		return nil
	}
	// Epics leave open sprints (a closed sprint is history they keep) and their epic.
	if _, err := tx.Exec(`UPDATE issues SET sprint_id = NULL WHERE type_id = ? AND sprint_id IN (SELECT id FROM sprints WHERE state != 'closed')`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE issues SET epic_id = NULL WHERE type_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE issue_types SET is_epic = 1 WHERE id = ?`, id); err != nil {
		return err
	}
	if !w.newProject {
		w.rep.warn("issue type %q is now the epic type of project %s", name, w.projectKey)
	}
	return nil
}

// ensureLabel returns the project label with this (clean) name, creating it if missing.
func (w *importWriter) ensureLabel(tx *sql.Tx, name, color string) (int64, error) {
	if id, ok := w.labels[strings.ToLower(name)]; ok {
		return id, nil
	}
	var id int64
	err := tx.QueryRow(`SELECT id FROM labels WHERE project_id = ? AND name = ?`, w.pid, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if !planning.ValidColor(color) {
			if color != "" {
				w.rep.warn("label %q: unknown colour %q replaced", name, color)
			}
			if color, err = planning.NextLabelColor(tx, w.pid); err != nil {
				return 0, err
			}
		}
		res, err := tx.Exec(`INSERT INTO labels (project_id, name, color, created_at) VALUES (?, ?, ?, ?)`, w.pid, name, color, store.Now())
		if err != nil {
			return 0, err
		}
		id, _ = res.LastInsertId()
	} else if err != nil {
		return 0, err
	}
	w.labels[strings.ToLower(name)] = id
	return id, nil
}

// ensureType returns the project issue type with this (clean) name, creating it if missing
// (the project's first type becomes its default).
func (w *importWriter) ensureType(tx *sql.Tx, name, icon, color string) (int64, error) {
	if id, ok := w.types[strings.ToLower(name)]; ok {
		return id, nil
	}
	var id int64
	err := tx.QueryRow(`SELECT id FROM issue_types WHERE project_id = ? AND name = ?`, w.pid, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		var pos, n int
		if err := tx.QueryRow(`SELECT COALESCE(MAX(position), -1) + 1, COUNT(*) FROM issue_types WHERE project_id = ?`, w.pid).Scan(&pos, &n); err != nil {
			return 0, err
		}
		gi, gc := planning.GuessTypeIcon(name)
		if !planning.ValidIcon(icon) {
			icon = gi
		}
		if !planning.ValidColor(color) {
			color = gc
		}
		res, err := tx.Exec(`INSERT INTO issue_types (project_id, name, icon, color, position, is_default, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			w.pid, name, icon, color, pos, n == 0, store.Now())
		if err != nil {
			return 0, err
		}
		id, _ = res.LastInsertId()
	} else if err != nil {
		return 0, err
	}
	w.types[strings.ToLower(name)] = id
	return id, nil
}

func (w *importWriter) setupLanes(tx *sql.Tx) error {
	type lane struct {
		id     int64
		name   string
		isDone bool
	}
	var lanes []*lane
	rows, err := tx.Query(`SELECT id, name, is_done FROM lanes WHERE project_id = ? ORDER BY position, id`, w.pid)
	if err != nil {
		return err
	}
	for rows.Next() {
		l := &lane{}
		if err := rows.Scan(&l.id, &l.name, &l.isDone); err != nil {
			rows.Close()
			return err
		}
		lanes = append(lanes, l)
	}
	rows.Close()
	find := func(name string) *lane {
		for _, l := range lanes {
			if strings.EqualFold(l.name, name) {
				return l
			}
		}
		return nil
	}
	usedMap := map[string]bool{}
	created := 0
	for _, st := range w.b.Statuses {
		target := textx.CleanName(st.Name)
		if m, ok := w.opt.StatusMap[strings.ToLower(strings.TrimSpace(st.Name))]; ok {
			target = textx.CleanName(m)
			usedMap[strings.ToLower(strings.TrimSpace(st.Name))] = true
		}
		if target == "" {
			target = "Status"
		}
		target = textx.CutRunes(target, textx.MaxShortText)
		l := find(target)
		isNew := false
		if l == nil {
			res, err := tx.Exec(`INSERT INTO lanes (project_id, name, position, is_done) VALUES (?, ?, (SELECT COALESCE(MAX(position), -1) + 1 FROM lanes WHERE project_id = ?), ?)`,
				w.pid, target, w.pid, st.IsDone)
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			l = &lane{id: id, name: target, isDone: st.IsDone}
			lanes = append(lanes, l)
			isNew = true
			created++
		} else if w.newProject && st.IsDone && !l.isDone {
			// several source statuses merged into one new lane: done if any of them is done
			if _, err := tx.Exec(`UPDATE lanes SET is_done = 1 WHERE id = ?`, l.id); err != nil {
				return err
			}
			l.isDone = true
		}
		w.lanes[st.ExternalID] = l.id
		w.rep.Statuses = append(w.rep.Statuses, StatusRow{Source: st.Name, Lane: l.name, Created: isNew && !w.newProject})
	}
	for k := range w.opt.StatusMap {
		if !usedMap[k] {
			w.rep.warn("--status-map: status %q does not occur in the source", k)
		}
	}
	if len(lanes) == 0 { // new project without statuses: sensible defaults
		names := []string{"Zu erledigen", "In Arbeit", "Erledigt"}
		if w.lang() == "en" {
			names = []string{"To Do", "In Progress", "Done"}
		}
		for i, name := range names {
			res, err := tx.Exec(`INSERT INTO lanes (project_id, name, position, is_done) VALUES (?, ?, ?, ?)`, w.pid, name, i, i == 2)
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			lanes = append(lanes, &lane{id: id, name: name, isDone: i == 2})
			created++
		}
	}
	if w.newProject {
		hasDone := false
		for _, l := range lanes {
			hasDone = hasDone || l.isDone
		}
		if !hasDone {
			last := lanes[len(lanes)-1]
			if _, err := tx.Exec(`UPDATE lanes SET is_done = 1 WHERE id = ?`, last.id); err != nil {
				return err
			}
			w.rep.warn("no done status in the source — %q was marked as the done lane", last.name)
		}
		created = len(lanes)
	}
	w.firstLane = lanes[0].id
	w.rep.count("lanes").Created += created
	return nil
}

var importUsernameClean = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

func (w *importWriter) setupUsers(tx *sql.Tx) error {
	byEmail, byUsername := map[string]int64{}, map[string]int64{}
	usernames := map[int64]string{}
	rows, err := tx.Query(`SELECT id, email, username FROM users WHERE deleted_at IS NULL`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var email, username string
		if err := rows.Scan(&id, &email, &username); err != nil {
			rows.Close()
			return err
		}
		byEmail[strings.ToLower(email)] = id
		byUsername[strings.ToLower(username)] = id
		usernames[id] = username
	}
	rows.Close()

	for _, iu := range w.b.Users {
		name := textx.CleanName(iu.Name)
		email := strings.TrimSpace(iu.Email)
		if name == "" {
			name = firstNonEmpty(iu.Username, email, iu.ExternalID)
		}
		w.userNames[iu.ExternalID] = name
		row := UserRow{Name: name, Email: email}
		var id int64
		// people who left the source (deactivated, or renamed "[x] Name" as many Jira admins do)
		// are still matched to existing accounts, but never created
		inactive := !iu.Active || removedUserRe.MatchString(iu.Name)
		if target, ok := w.userMapFor(iu); ok && target == "-" {
			row.Result, row.Note = "skipped", "--user-map"
			w.rep.count("users").Skipped++
		} else if ok {
			mid := byUsername[strings.ToLower(target)]
			if mid == 0 {
				mid = byEmail[strings.ToLower(target)]
			}
			if mid == 0 {
				return fmt.Errorf("--user-map: no Kanban user %q (for %s)", target, name)
			}
			id, row.Result = mid, "matched"
		} else if mid, ok := w.mapped("user", iu.ExternalID); ok && usernames[mid] != "" {
			id, row.Result = mid, "matched"
		} else if mid := byEmail[strings.ToLower(email)]; email != "" && mid != 0 {
			id, row.Result = mid, "matched"
		} else if mid := byUsername[strings.ToLower(strings.TrimSpace(iu.Username))]; !w.opt.EmailOnly && iu.Username != "" && mid != 0 {
			id, row.Result = mid, "matched"
		} else if w.opt.CreateUsers && !inactive && textx.ValidEmail(email) {
			uname := w.uniqueUsername(firstNonEmpty(iu.Username, strings.Split(email, "@")[0], name), byUsername)
			res, err := tx.Exec(`INSERT INTO users (email, username, name, password_hash, lang, is_active, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				email, uname, name, "!import", w.lang(), !w.opt.InactiveUsers, store.Now())
			if err != nil {
				return fmt.Errorf("create user %s: %w", email, err)
			}
			id, _ = res.LastInsertId()
			byEmail[strings.ToLower(email)], byUsername[strings.ToLower(uname)], usernames[id] = id, id, uname
			row.Result = "created"
			w.rep.count("users").Created++
		} else {
			row.Result = "unmapped"
			if inactive {
				row.Note = "inactive in source"
			} else if w.opt.CreateUsers && email == "" {
				w.rep.warn("user %s has no e-mail address in the source and could not be created", name)
			}
			w.rep.count("users").Skipped++
		}
		if id != 0 {
			w.users[iu.ExternalID] = id
			row.Local = usernames[id]
			// mentions name the source username (Jira Server sometimes the user key, e.g. JIRAUSER10100)
			for _, src := range []string{iu.Username, iu.ExternalID} {
				if src = strings.TrimSpace(src); src != "" && unicode.IsLetter(rune(src[0])) && !strings.EqualFold(src, usernames[id]) {
					w.mentions[strings.ToLower(src)] = usernames[id]
				}
			}
			if err := w.setMap(tx, "user", iu.ExternalID, id); err != nil {
				return err
			}
		}
		w.rep.Users = append(w.rep.Users, row)
	}
	return nil
}

// removedUserRe matches display names of people who left, e.g. "[X] Anna Schmidt".
var removedUserRe = regexp.MustCompile(`^\s*\[\s*[xX]\s*\]`)

// userMapFor looks a source user up in --user-map (by username, e-mail, name or external id).
func (w *importWriter) userMapFor(iu importer.User) (string, bool) {
	for _, k := range []string{iu.Username, iu.Email, iu.Name, iu.ExternalID} {
		if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
			if v, ok := w.opt.UserMap[k]; ok {
				return strings.TrimSpace(v), true
			}
		}
	}
	return "", false
}

func (w *importWriter) uniqueUsername(base string, taken map[string]int64) string {
	base = strings.Trim(importUsernameClean.ReplaceAllString(base, "."), ".-_")
	if len(base) > 28 {
		base = base[:28]
	}
	if len(base) < 2 {
		base = "user"
	}
	name := base
	for i := 2; taken[strings.ToLower(name)] != 0; i++ {
		name = base + strconv.Itoa(i)
	}
	return name
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// setupMembers gives every mapped user that appears in the import read/write access (role member).
// Existing memberships (and roles) are never changed.
func (w *importWriter) setupMembers(tx *sql.Tx) error {
	ref := map[int64]bool{}
	add := func(ext string) {
		if id := w.users[ext]; id != 0 {
			ref[id] = true
		}
	}
	for _, is := range w.b.Issues {
		add(is.AssigneeID)
		add(is.ReporterID)
		for _, c := range is.Comments {
			add(c.AuthorID)
		}
		for _, at := range is.Attachments {
			add(at.AuthorID)
		}
	}
	// members of the exported project (Kanban exports) join too; viewers stay viewers, everyone
	// else becomes a member (owners are appointed here, not by a file); existing memberships stay
	role := map[int64]string{}
	for _, iu := range w.b.Users {
		if id := w.users[iu.ExternalID]; id != 0 && iu.Role != "" {
			ref[id] = true
			if iu.Role == access.RoleViewer {
				role[id] = access.RoleViewer
			}
		}
	}
	for id := range ref {
		r := role[id]
		if r == "" {
			r = access.RoleMember
		}
		// Customer accounts (matched by e-mail) never become members.
		if _, err := tx.Exec(`INSERT OR IGNORE INTO project_members (project_id, user_id, role)
			SELECT ?, id, ? FROM users WHERE id = ? AND customer_id IS NULL`, w.pid, r, id); err != nil {
			return err
		}
	}
	return nil
}

func validDay(s string) any {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		s = s[:10]
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return nil
	}
	return s
}

// importTime normalises a source timestamp to RFC3339 UTC (falls back to def).
func importTime(s, def string) string {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05-0700", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return def
}

func (w *importWriter) setupSprints(tx *sql.Tx) error {
	// Only one sprint per project may be active: keep the one that started last.
	winner := -1
	for i, s := range w.b.Sprints {
		if s.State == "active" && (winner < 0 || s.StartDate >= w.b.Sprints[winner].StartDate) {
			winner = i
		}
	}
	var activeID int64
	_ = tx.QueryRow(`SELECT id FROM sprints WHERE project_id = ? AND state = 'active'`, w.pid).Scan(&activeID)
	for i, s := range w.b.Sprints {
		state := s.State
		if state != "planned" && state != "active" && state != "closed" {
			state = "planned"
		}
		if state == "active" && i != winner {
			state = "closed"
			w.rep.warn("sprint %q was active too — only one sprint can be active, it was imported as closed", s.Name)
		}
		name := textx.CutRunes(textx.CleanName(s.Name), textx.MaxShortText)
		if name == "" {
			name = "Sprint " + strconv.Itoa(i+1)
		}
		goal := textx.CutRunes(strings.TrimSpace(s.Goal), textx.MaxMediumText)
		var closedAt any
		if state == "closed" {
			closedAt = importTime(s.ClosedAt, importTime(s.EndDate, store.Now()))
		}
		id, ok := w.mapped("sprint", s.ExternalID)
		if ok {
			var n int
			_ = tx.QueryRow(`SELECT COUNT(*) FROM sprints WHERE id = ? AND project_id = ?`, id, w.pid).Scan(&n)
			ok = n == 1
		}
		if state == "active" && activeID != 0 && activeID != id {
			state = "planned"
			closedAt = nil
			w.rep.warn("sprint %q is active in the source but the project already has an active sprint — it was imported as planned", name)
		}
		if ok {
			if _, err := tx.Exec(`UPDATE sprints SET name = ?, goal = ?, state = ?, start_date = ?, end_date = ?, closed_at = ? WHERE id = ?`,
				name, goal, state, validDay(s.StartDate), validDay(s.EndDate), closedAt, id); err != nil {
				return err
			}
			w.rep.count("sprints").Updated++
		} else {
			res, err := tx.Exec(`INSERT INTO sprints (project_id, name, goal, state, start_date, end_date, created_at, closed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				w.pid, name, goal, state, validDay(s.StartDate), validDay(s.EndDate), store.Now(), closedAt)
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
			w.rep.count("sprints").Created++
			if err := w.setMap(tx, "sprint", s.ExternalID, id); err != nil {
				return err
			}
		}
		if state == "active" {
			activeID = id
		}
		w.sprints[s.ExternalID] = id
	}
	return nil
}

func (w *importWriter) setupVersions(tx *sql.Tx) error {
	for _, v := range w.b.Versions {
		name, err := planning.CleanVersionName(v.Name)
		if err != nil {
			w.rep.warn("version %q skipped: invalid name", v.Name)
			w.rep.count("versions").Skipped++
			continue
		}
		desc := textx.CutRunes(strings.TrimSpace(v.Description), textx.MaxMediumText)
		id, ok := w.mapped("version", v.ExternalID)
		if ok {
			var n int
			_ = tx.QueryRow(`SELECT COUNT(*) FROM versions WHERE id = ? AND project_id = ?`, id, w.pid).Scan(&n)
			ok = n == 1
		}
		if !ok { // match by name (e.g. --into a project that already has this version)
			if err := tx.QueryRow(`SELECT id FROM versions WHERE project_id = ? AND name = ? COLLATE NOCASE`, w.pid, name).Scan(&id); err == nil {
				ok = true
				if err := w.setMap(tx, "version", v.ExternalID, id); err != nil {
					return err
				}
			}
		}
		if ok {
			if _, err := tx.Exec(`UPDATE versions SET description = ?, release_date = ?, released = ? WHERE id = ?`, desc, validDay(v.ReleaseDate), v.Released, id); err != nil {
				return err
			}
			w.rep.count("versions").Updated++
		} else {
			res, err := tx.Exec(`INSERT INTO versions (project_id, name, description, release_date, released, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				w.pid, name, desc, validDay(v.ReleaseDate), v.Released, store.Now())
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
			w.rep.count("versions").Created++
			if err := w.setMap(tx, "version", v.ExternalID, id); err != nil {
				return err
			}
		}
		w.versions[v.ExternalID] = id
	}
	return nil
}
