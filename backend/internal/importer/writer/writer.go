// Package writer turns an importer.Bundle (from any source adapter) into projects, lanes,
// users, sprints, versions, issues, comments, attachments and links, and exports a project
// back into a bundle (the JSON exchange format).
package writer

// Import writer: turns an *ImportBundle (from any source adapter) into projects, lanes, users,
// sprints, versions, issues, comments, attachments and links.
//
// - External IDs are recorded in import_map, so re-running an import updates instead of duplicating.
// - Writes happen in short transactions (batches) so a running server stays responsive.
//   A dry run executes everything in ONE transaction that is rolled back (exact preview, nothing stored).
// - Attachments are downloaded outside of transactions.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"kanban/internal/access"
	"kanban/internal/blob"
	"kanban/internal/domain"
	"kanban/internal/importer"
	"kanban/internal/issues"
	"kanban/internal/planning"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/textx"
	"kanban/internal/tokenutil"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Site is the runtime configuration the writer needs (implemented by *settings.Service).
type Site interface {
	AppURL() string
	MaxUploadMB() int64
}

// Writer imports and exports projects.
type Writer struct {
	DB          *store.DB
	Auth        access.Authorizer
	Site        Site
	Events      realtime.Publisher
	Attachments blob.Store
}

// Options control an import.
type Options struct {
	Into          string            // existing project key
	Key           string            // key for a new project
	CreateUsers   bool              // create missing users (no local password)
	As            string            // acting admin/owner (username or email); default: first active admin
	DryRun        bool              // roll everything back
	NoAttachments bool              // skip attachment downloads
	StatusMap     map[string]string // lower(source status name) → lane name
	UserMap       map[string]string // lower(source username, e-mail or name) → local username or e-mail
}

// Count is the per-kind result of an import.
type Count struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

// UserRow reports how a source user was mapped.
type UserRow struct {
	Name   string `json:"name"`
	Email  string `json:"email,omitempty"`
	Result string `json:"result"` // matched | created | unmapped | skipped
	Local  string `json:"local,omitempty"`
	Note   string `json:"note,omitempty"` // why a person was not mapped, e.g. "inactive in source"
}

// StatusRow reports how a source status was mapped to a lane.
type StatusRow struct {
	Source  string `json:"source"`
	Lane    string `json:"lane"`
	Created bool   `json:"created"`
}

// KeyChange is an issue whose key changed on import.
type KeyChange struct {
	Old string `json:"old"`
	New string `json:"new"`
}

// Report summarizes an import (also printed by the CLI and emitted with --json).
type Report struct {
	Source         string            `json:"source"`
	SourceURL      string            `json:"source_url,omitempty"`
	DryRun         bool              `json:"dry_run"`
	ProjectKey     string            `json:"project_key"`
	ProjectCreated bool              `json:"project_created"`
	Counts         map[string]*Count `json:"counts"`
	Users          []UserRow         `json:"users"`
	Statuses       []StatusRow       `json:"statuses"`
	KeyChanges     []KeyChange       `json:"key_changes"`
	Warnings       []string          `json:"warnings"`
}

// importKinds defines the report rows (and their order in the printed report).
var importKinds = []struct{ key, label string }{
	{"lanes", "Lanes"},
	{"users", "Users"},
	{"sprints", "Sprints"},
	{"versions", "Versions"},
	{"issues", "Issues"},
	{"epics", "  of them epics"}, // epics are counted under "issues" too
	{"memberships", "Epic members"},
	{"comments", "Comments"},
	{"attachments", "Attachments"},
	{"links", "Links"},
}

func (r *Report) count(kind string) *Count {
	c := r.Counts[kind]
	if c == nil {
		c = &Count{}
		r.Counts[kind] = c
	}
	return c
}

func (r *Report) warn(format string, args ...any) {
	r.Warnings = append(r.Warnings, fmt.Sprintf(format, args...))
}

const importBatchSize = 200

type importWriter struct {
	svc  *Writer
	ctx  context.Context
	b    *importer.Bundle
	opt  Options
	rep  *Report
	logf func(string, ...any)

	source, sourceURL string
	dryTx             *sql.Tx
	maps              map[string]map[string]int64 // kind → external id → local id

	actor      *domain.User
	pid        int64
	newProject bool
	projectKey string
	srcKey     string // source project key (for old issue keys)
	useSprints bool

	users     map[string]int64 // ImportUser.ExternalID → local user id (absent/0 = unmapped)
	userNames map[string]string
	mentions  map[string]string // lower(source username) → local username, where they differ
	lanes     map[string]int64  // ImportStatus.ExternalID → lane id
	firstLane int64
	sprints   map[string]int64
	versions  map[string]int64
	labels    map[string]int64 // lower-case label name → label id (created on first use)
	types     map[string]int64 // lower-case issue type name → type id (created on first use)
	epicType  int64            // the project's epic type (0: none)

	byExt      map[string]*importer.Issue
	issues     map[string]int64 // ImportIssue.ExternalID → local issue id
	numbers    map[string]int64 // ImportIssue.ExternalID → local number
	existing   map[string]bool  // issue was already imported before (update path)
	epics      map[int64]bool   // local issue id → is an epic (issues of this import)
	parentEpic map[string]int64 // ImportIssue.ExternalID → epic it joins because its source parent is an epic
	keyChanges map[string]string
	keyRe      *regexp.Regexp

	touchedIssues   map[int64]bool // issues whose description may need attachment ref rewriting
	createdComments []int64
	attachments     map[string]localAttachment // ImportAttachment external id → stored attachment
}

// localAttachment is an imported (or earlier imported) attachment that `attachment:<id>`
// references in texts point to.
type localAttachment struct {
	id    int64
	image bool
}

// Apply writes a bundle. The returned report is filled even when an error occurs midway.
func (svc *Writer) Apply(ctx context.Context, b *importer.Bundle, opt Options, logf func(string, ...any)) (*Report, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if opt.StatusMap == nil {
		opt.StatusMap = map[string]string{}
	}
	rep := &Report{Counts: map[string]*Count{}, DryRun: opt.DryRun, Users: []UserRow{}, Statuses: []StatusRow{}, KeyChanges: []KeyChange{}, Warnings: []string{}}
	if err := normalizeBundle(b); err != nil {
		return rep, err
	}
	rep.Source, rep.SourceURL = b.Source, b.SourceURL
	rep.Warnings = append(rep.Warnings, b.Warnings...)
	w := &importWriter{
		svc: svc, ctx: ctx, b: b, opt: opt, rep: rep, logf: logf,
		source: b.Source, sourceURL: strings.TrimRight(b.SourceURL, "/"),
		maps: map[string]map[string]int64{}, users: map[string]int64{}, userNames: map[string]string{}, mentions: map[string]string{},
		lanes: map[string]int64{}, sprints: map[string]int64{}, versions: map[string]int64{}, labels: map[string]int64{}, types: map[string]int64{},
		byExt: map[string]*importer.Issue{}, issues: map[string]int64{}, numbers: map[string]int64{},
		existing: map[string]bool{}, epics: map[int64]bool{}, parentEpic: map[string]int64{}, keyChanges: map[string]string{}, touchedIssues: map[int64]bool{},
		attachments: map[string]localAttachment{},
	}
	for i := range b.Issues {
		w.byExt[b.Issues[i].ExternalID] = &b.Issues[i]
	}
	maxBytes := svc.Site.MaxUploadMB() << 20

	// Reads before any transaction.
	if err := w.resolveActor(); err != nil {
		return rep, err
	}
	if err := w.loadMaps(); err != nil {
		return rep, err
	}
	if err := w.resolveTarget(); err != nil {
		return rep, err
	}
	rep.ProjectKey, rep.ProjectCreated = w.projectKey, w.newProject

	if opt.DryRun {
		tx, err := svc.DB.Begin()
		if err != nil {
			return rep, err
		}
		w.dryTx = tx
		defer tx.Rollback()
	}

	steps := []struct {
		name string
		fn   func() error
	}{
		{"project, lanes, users, sprints, versions", func() error { return w.batch(w.setup) }},
		{"issues", w.writeIssues},
		{"subtasks", func() error { return w.batch(w.writeParents) }},
		{"epics", func() error { return w.batch(w.writeEpics) }},
		{"comments", w.writeComments},
		{"links", func() error { return w.batch(w.writeLinks) }},
		{"attachments", func() error { return w.writeAttachments(maxBytes) }},
		{"finishing", func() error { return w.batch(w.finish) }},
	}
	for _, s := range steps {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		logf("· %s …", s.name)
		if err := s.fn(); err != nil {
			return rep, fmt.Errorf("%s: %w", s.name, err)
		}
	}
	if !opt.DryRun {
		svc.Events.Publish(w.pid, realtime.Event{Type: realtime.TypeProject, ActorID: w.actor.ID})
	}
	return rep, nil
}

// batch runs fn in its own transaction (or inside the single dry-run transaction).
func (w *importWriter) batch(fn func(tx *sql.Tx) error) error {
	if w.dryTx != nil {
		return fn(w.dryTx)
	}
	tx, err := w.svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ---------- preparation ----------

func normalizeBundle(b *importer.Bundle) error {
	if b == nil {
		return errors.New("leerer Import")
	}
	b.Source = strings.ToLower(strings.TrimSpace(b.Source))
	if b.Source == "" {
		b.Source = "import"
	}
	seen := map[string]bool{}
	for i := range b.Issues {
		is := &b.Issues[i]
		is.ExternalID = strings.TrimSpace(is.ExternalID)
		if is.ExternalID == "" {
			return fmt.Errorf("issue %d (%q) has no external_id", i+1, is.Title)
		}
		if seen[is.ExternalID] {
			return fmt.Errorf("doppelte external_id %q bei Tickets", is.ExternalID)
		}
		seen[is.ExternalID] = true
	}
	sort.SliceStable(b.Statuses, func(i, j int) bool { return b.Statuses[i].Position < b.Statuses[j].Position })
	return nil
}

// NormalizeProjectKey turns a source key/identifier into a valid project key (2-10 A-Z0-9, letter first).
func NormalizeProjectKey(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
		}
	}
	k := sb.String()
	for k != "" && (k[0] < 'A' || k[0] > 'Z') {
		k = k[1:]
	}
	if len(k) > 10 {
		k = k[:10]
	}
	if len(k) < 2 {
		k = (k + "PX")[:2]
	}
	return k
}

func (w *importWriter) resolveActor() error {
	var row *sql.Row
	if w.opt.As != "" {
		row = w.svc.DB.QueryRow(`SELECT `+access.UserCols+` FROM users WHERE username = ? OR email = ?`, w.opt.As, w.opt.As)
	} else {
		row = w.svc.DB.QueryRow(`SELECT ` + access.UserCols + ` FROM users WHERE is_admin = 1 AND is_active = 1 ORDER BY id LIMIT 1`)
	}
	u, err := access.ScanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		if w.opt.As != "" {
			return fmt.Errorf("user %q not found", w.opt.As)
		}
		return errors.New("no active admin found — complete the initial setup in the browser first, or pass --as")
	}
	if err != nil {
		return err
	}
	if !u.IsActive {
		return fmt.Errorf("user %q is deactivated", u.Username)
	}
	w.actor = u
	return nil
}

func (w *importWriter) loadMaps() error {
	rows, err := w.svc.DB.Query(`SELECT kind, external_id, local_id FROM import_map WHERE source = ? AND source_url = ?`, w.source, w.sourceURL)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, ext string
		var id int64
		if err := rows.Scan(&kind, &ext, &id); err != nil {
			return err
		}
		if w.maps[kind] == nil {
			w.maps[kind] = map[string]int64{}
		}
		w.maps[kind][ext] = id
	}
	return rows.Err()
}

func (w *importWriter) mapped(kind, ext string) (int64, bool) {
	id, ok := w.maps[kind][ext]
	return id, ok
}

func (w *importWriter) setMap(q store.Querier, kind, ext string, id int64) error {
	if w.maps[kind] == nil {
		w.maps[kind] = map[string]int64{}
	}
	w.maps[kind][ext] = id
	_, err := q.Exec(`INSERT INTO import_map (source, source_url, kind, external_id, local_id) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(source, source_url, kind, external_id) DO UPDATE SET local_id = excluded.local_id`,
		w.source, w.sourceURL, kind, ext, id)
	return err
}

func (w *importWriter) projectExt() string {
	if w.b.Project.ExternalID != "" {
		return w.b.Project.ExternalID
	}
	return strings.ToUpper(w.b.Project.Key)
}

func (w *importWriter) resolveTarget() error {
	w.srcKey = strings.ToUpper(strings.TrimSpace(w.b.Project.Key))
	useExisting := func(key string) error {
		p, err := w.svc.Auth.Project(w.actor, key)
		if err != nil {
			return fmt.Errorf("project %s not found or not accessible for %s", strings.ToUpper(key), w.actor.Username)
		}
		if !access.CanManage(p.Role) {
			return fmt.Errorf("%s may not import into %s (owner or admin rights required)", w.actor.Username, p.Key)
		}
		w.pid, w.projectKey, w.useSprints = p.ID, p.Key, p.UseSprints
		return nil
	}
	if w.opt.Into != "" {
		return useExisting(w.opt.Into)
	}
	// Re-run of an earlier import into a new project → continue in that project.
	if pid, ok := w.mapped("project", w.projectExt()); ok {
		var key string
		if err := w.svc.DB.QueryRow(`SELECT key FROM projects WHERE id = ?`, pid).Scan(&key); err == nil &&
			(w.opt.Key == "" || NormalizeProjectKey(w.opt.Key) == key) { // an explicit different --key means: new project
			w.rep.warn("re-import: updating project %s from an earlier run", key)
			return useExisting(key)
		}
	}
	if !w.actor.IsAdmin {
		return fmt.Errorf("only admins may create projects (%s is not an admin) — or use --into to import into a project you own", w.actor.Username)
	}
	key := w.opt.Key
	if key == "" {
		key = w.b.Project.Key
	}
	if key == "" {
		key = w.b.Project.Name
	}
	key = NormalizeProjectKey(key)
	if !domain.ProjectKeyRe.MatchString(key) {
		return fmt.Errorf("invalid project key %q — pass one with --key", key)
	}
	var n int
	if err := w.svc.DB.QueryRow(`SELECT COUNT(*) FROM projects WHERE key = ?`, key).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("project %s already exists — import into it with --into %s or choose another key with --key", key, key)
	}
	w.newProject, w.projectKey = true, key
	w.useSprints = w.b.Project.UseSprints || len(w.b.Sprints) > 0
	return nil
}

// ---------- setup: project, lanes, users, members, sprints, versions ----------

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
		res, err := tx.Exec(`INSERT INTO projects (key, name, description, use_sprints, estimation, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			w.projectKey, name, desc, w.useSprints, est, store.Now())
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
		if err := planning.InsertDefaultTypes(tx, w.pid, w.actor.Lang); err != nil {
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
		for i, name := range []string{"Zu erledigen", "In Arbeit", "Erledigt"} {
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
		} else if mid := byUsername[strings.ToLower(strings.TrimSpace(iu.Username))]; iu.Username != "" && mid != 0 {
			id, row.Result = mid, "matched"
		} else if w.opt.CreateUsers && !inactive && textx.ValidEmail(email) {
			uname := w.uniqueUsername(firstNonEmpty(iu.Username, strings.Split(email, "@")[0], name), byUsername)
			res, err := tx.Exec(`INSERT INTO users (email, username, name, password_hash, lang, created_at) VALUES (?, ?, ?, ?, 'de', ?)`,
				email, uname, name, "!import", store.Now())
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

// mentionRe matches @username mentions; not e-mail addresses (word character before the @) nor
// paths in URLs such as https://example.com/@anna.
var mentionRe = regexp.MustCompile(`(^|[^\w@./])@([A-Za-z0-9][A-Za-z0-9._-]*[A-Za-z0-9]|[A-Za-z0-9])`)

// rewriteText adapts imported text: renumbered issue keys and @mentions of people whose
// Kanban username differs from the source. Mentions inside code are left alone (`@Override`).
func (w *importWriter) rewriteText(s string) string {
	s = w.rewriteKeys(s)
	if len(w.mentions) == 0 || !strings.Contains(s, "@") {
		return s
	}
	return outsideCode(s, func(text string) string {
		return mentionRe.ReplaceAllStringFunc(text, func(m string) string {
			p := mentionRe.FindStringSubmatch(m)
			if local, ok := w.mentions[strings.ToLower(p[2])]; ok {
				return p[1] + "@" + local
			}
			return m
		})
	})
}

// outsideCode applies fn to the parts of Markdown text s outside fenced code blocks (``` / ~~~)
// and inline code spans; code is kept verbatim. Every part handed to fn starts at a line start
// or right after a backtick, both of which are word boundaries for fn's patterns.
func outsideCode(s string, fn func(string) string) string {
	var out, prose strings.Builder
	flush := func() {
		out.WriteString(outsideCodeSpans(prose.String(), fn))
		prose.Reset()
	}
	fence := ""
	for _, line := range strings.SplitAfter(s, "\n") {
		t := strings.TrimLeft(line, " \t")
		switch {
		case fence != "":
			out.WriteString(line)
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			flush()
			fence = t[:3]
			out.WriteString(line)
		default:
			prose.WriteString(line)
		}
	}
	flush()
	return out.String()
}

// outsideCodeSpans applies fn outside `inline code` spans (a run of n backticks up to the next
// run of exactly n backticks); unmatched backticks are ordinary text.
func outsideCodeSpans(s string, fn func(string) string) string {
	var out strings.Builder
	for {
		start := strings.IndexByte(s, '`')
		if start < 0 {
			break
		}
		n := start
		for n < len(s) && s[n] == '`' {
			n++
		}
		end := closingBackticks(s[n:], n-start)
		if end < 0 {
			break
		}
		out.WriteString(fn(s[:start]))
		out.WriteString(s[start : n+end])
		s = s[n+end:]
	}
	out.WriteString(fn(s))
	return out.String()
}

// closingBackticks returns the end offset in s of the first run of exactly n backticks (-1: none).
func closingBackticks(s string, n int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		if j-i == n {
			return j
		}
		i = j
	}
	return -1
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
	for id := range ref {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO project_members (project_id, user_id, role) VALUES (?, ?, 'member')`, w.pid, id); err != nil {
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

// ---------- issues ----------

var issueRefRe = regexp.MustCompile(`\b[A-Za-z][A-Za-z0-9]{1,9}-\d+\b`)

func (w *importWriter) oldKey(is *importer.Issue) string {
	if is.Key != "" {
		return strings.ToUpper(is.Key)
	}
	if w.srcKey != "" && is.Number > 0 {
		return w.srcKey + "-" + strconv.FormatInt(is.Number, 10)
	}
	return ""
}

// rewriteKeys replaces references to renumbered/re-keyed issues of this import.
func (w *importWriter) rewriteKeys(s string) string {
	if len(w.keyChanges) == 0 || s == "" {
		return s
	}
	return issueRefRe.ReplaceAllStringFunc(s, func(m string) string {
		if nk, ok := w.keyChanges[strings.ToUpper(m)]; ok {
			return nk
		}
		return m
	})
}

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
		title = "(ohne Titel)"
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
	if sid, ok := sprint.(int64); isEpic && ok && !w.sprintClosed(tx, sid) {
		sprint = nil
		w.rep.warn("%s: epics are not planned in sprints — imported without sprint", firstNonEmpty(is.Key, is.ExternalID))
	}

	if w.existing[is.ExternalID] {
		id := w.issues[is.ExternalID]
		if _, err := tx.Exec(`UPDATE issues SET title = ?, description = ?, lane_id = ?, assignee_id = ?, priority = ?, estimate = ?, sprint_id = ?, version_id = ?, type_id = COALESCE(?, type_id),
			start_date = COALESCE(?, start_date), target_date = COALESCE(?, target_date), updated_at = ? WHERE id = ?`,
			title, desc, lane, assignee, prio, estimate, sprint, version, typeID, start, target, updated, id); err != nil {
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
	res, err := tx.Exec(`INSERT INTO issues (project_id, number, title, description, lane_id, sprint_id, parent_id, priority, assignee_id, reporter_id, rank, created_at, updated_at, estimate, version_id, type_id, start_date, target_date)
		VALUES (?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.pid, w.numbers[is.ExternalID], title, desc, lane, sprint, prio, assignee, reporter, rank, created, updated, estimate, version, typeID, start, target)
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
		if strings.TrimSpace(is.StartDate+is.TargetDate) != "" {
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
	start, target = day(is.StartDate, "start"), day(is.TargetDate, "target")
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
	return w.enforceEpicRules(tx)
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
		{`UPDATE issues SET start_date = NULL, target_date = NULL WHERE project_id = ? AND (type_id IS NULL OR type_id != ?)
			AND (start_date IS NOT NULL OR target_date IS NOT NULL)`,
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

// ---------- comments ----------

func commentExt(is *importer.Issue, i int, c importer.Comment) string {
	if c.ExternalID != "" {
		return c.ExternalID
	}
	return is.ExternalID + "#c" + strconv.Itoa(i)
}

func (w *importWriter) writeComments() error {
	for start := 0; start < len(w.b.Issues); start += importBatchSize {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		chunk := w.b.Issues[start:min(start+importBatchSize, len(w.b.Issues))]
		if err := w.batch(func(tx *sql.Tx) error {
			for ci := range chunk {
				is := &chunk[ci]
				issueID := w.issues[is.ExternalID]
				if issueID == 0 {
					continue
				}
				for i, c := range is.Comments {
					ext := commentExt(is, i, c)
					if id, ok := w.mapped("comment", ext); ok {
						var n int
						if tx.QueryRow(`SELECT COUNT(*) FROM comments WHERE id = ?`, id).Scan(&n); n == 1 {
							w.rep.count("comments").Skipped++
							continue
						}
					}
					body := strings.TrimSpace(w.rewriteText(c.Body))
					if body == "" {
						continue
					}
					var author any
					if uid := w.users[c.AuthorID]; uid != 0 {
						author = uid
					} else {
						name := firstNonEmpty(c.AuthorName, w.userNames[c.AuthorID], "Unbekannt")
						body = "**" + textx.CleanName(name) + "** (importiert):\n\n" + body
					}
					if textx.RuneLen(body) > textx.MaxComment {
						body = textx.CutRunes(body, textx.MaxComment)
						w.rep.warn("%s: comment truncated (too long)", firstNonEmpty(is.Key, is.ExternalID))
					}
					created := importTime(c.CreatedAt, store.Now())
					res, err := tx.Exec(`INSERT INTO comments (issue_id, user_id, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
						issueID, author, body, created, importTime(c.UpdatedAt, created))
					if err != nil {
						return err
					}
					cid, _ := res.LastInsertId()
					w.createdComments = append(w.createdComments, cid)
					if err := w.setMap(tx, "comment", ext, cid); err != nil {
						return err
					}
					w.rep.count("comments").Created++
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// ---------- links ----------

var importLinkTypes = map[string]bool{"blocks": true, "duplicates": true, "relates": true}

func (w *importWriter) writeLinks(tx *sql.Tx) error {
	for _, l := range w.b.Links {
		typ := strings.ToLower(strings.TrimSpace(l.Type))
		ext := typ + "|" + l.SourceID + "|" + l.TargetID
		// either end may be an issue an earlier run imported into this project (e.g. the fallback
		// links for parents and epics of a filtered re-run)
		src, tgt := w.issues[l.SourceID], w.issues[l.TargetID]
		if src == 0 {
			src = w.mappedIssue(tx, l.SourceID)
		}
		if tgt == 0 {
			tgt = w.mappedIssue(tx, l.TargetID)
		}
		if !importLinkTypes[typ] {
			w.rep.warn("link %s → %s: unknown type %q", l.SourceID, l.TargetID, l.Type)
			w.rep.count("links").Skipped++
			continue
		}
		if src == 0 || tgt == 0 || src == tgt {
			w.rep.count("links").Skipped++
			continue
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM issue_links WHERE (source_id = ? AND target_id = ? AND type = ?) OR (type = 'relates' AND ? = 'relates' AND source_id = ? AND target_id = ?)`,
			src, tgt, typ, typ, tgt, src).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			w.rep.count("links").Skipped++
			continue
		}
		res, err := tx.Exec(`INSERT INTO issue_links (source_id, target_id, type, created_by, created_at) VALUES (?, ?, ?, ?, ?)`, src, tgt, typ, w.actor.ID, store.Now())
		if err != nil {
			return err
		}
		id, _ := res.LastInsertId()
		if err := w.setMap(tx, "link", ext, id); err != nil {
			return err
		}
		w.rep.count("links").Created++
	}
	return nil
}

// ---------- attachments ----------

func attachmentExt(is *importer.Issue, i int, at importer.Attachment) string {
	if at.ExternalID != "" {
		return at.ExternalID
	}
	return is.ExternalID + "#a" + strconv.Itoa(i)
}

func sanitizeFilename(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 200 {
		name = string(r[len(r)-200:])
	}
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	return name
}

func (w *importWriter) writeAttachments(maxBytes int64) error {
	total := 0
	for _, is := range w.b.Issues {
		total += len(is.Attachments)
	}
	if total == 0 {
		return nil
	}
	done := 0
	for i := range w.b.Issues {
		is := &w.b.Issues[i]
		issueID := w.issues[is.ExternalID]
		for j, at := range is.Attachments {
			if err := w.ctx.Err(); err != nil {
				return err
			}
			done++
			ext := attachmentExt(is, j, at)
			// Already imported by an earlier run: keep it (and let references point to it),
			// also with --no-attachments.
			if w.knownAttachment(issueID, ext) {
				w.rep.count("attachments").Skipped++
				continue
			}
			if w.opt.NoAttachments {
				w.rep.count("attachments").Skipped++
				continue
			}
			if w.opt.DryRun {
				w.rep.count("attachments").Created++ // would be downloaded
				continue
			}
			if issueID == 0 {
				continue
			}
			id, mt, err := w.storeAttachment(issueID, at, maxBytes)
			if err != nil {
				w.rep.warn("%s: attachment %q skipped: %v", firstNonEmpty(is.Key, is.ExternalID), at.Filename, err)
				w.rep.count("attachments").Skipped++
				continue
			}
			if err := w.setMap(w.svc.DB, "attachment", ext, id); err != nil {
				return err
			}
			w.attachments[ext] = localAttachment{id, strings.HasPrefix(mt, "image/")}
			w.rep.count("attachments").Created++
			if done%25 == 0 {
				w.logf("  %d/%d attachments", done, total)
			}
		}
	}
	return nil
}

// knownAttachment reports whether the attachment was stored by an earlier run on this very issue
// (the import map is per source, so a mapped id may belong to an import into another project)
// and remembers it for the reference rewriting.
func (w *importWriter) knownAttachment(issueID int64, ext string) bool {
	id, ok := w.mapped("attachment", ext)
	if !ok || issueID == 0 {
		return false
	}
	var q store.Querier = w.svc.DB
	if w.dryTx != nil {
		q = w.dryTx // never the DB handle while the dry-run transaction is open
	}
	var mt string
	if q.QueryRow(`SELECT mime FROM attachments WHERE id = ? AND issue_id = ?`, id, issueID).Scan(&mt) != nil {
		return false
	}
	w.attachments[ext] = localAttachment{id, strings.HasPrefix(mt, "image/")}
	return true
}

func (w *importWriter) storeAttachment(issueID int64, at importer.Attachment, maxBytes int64) (int64, string, error) {
	if at.Size > maxBytes {
		return 0, "", fmt.Errorf("larger than %d MB (upload limit)", maxBytes>>20)
	}
	var rc io.ReadCloser
	var err error
	switch {
	case at.Fetch != nil:
		rc, err = at.Fetch(w.ctx)
	case at.Path != "":
		rc, err = os.Open(at.Path)
	default:
		return 0, "", errors.New("no source for the content")
	}
	if err != nil {
		return 0, "", err
	}
	defer rc.Close()

	filename := sanitizeFilename(at.Filename)
	stored := tokenutil.RandomHex(16)
	head := make([]byte, 512)
	n, _ := io.ReadFull(rc, head)
	head = head[:n]
	written, err := w.svc.Attachments.Create(stored, io.MultiReader(bytes.NewReader(head), rc), maxBytes)
	if errors.Is(err, blob.ErrTooLarge) {
		return 0, "", fmt.Errorf("larger than %d MB (upload limit)", maxBytes>>20)
	}
	if err != nil {
		return 0, "", err
	}
	mt := strings.TrimSpace(at.Mime)
	if mt == "" || mt == "application/octet-stream" {
		if byExt := mime.TypeByExtension(filepath.Ext(filename)); byExt != "" {
			mt = byExt
		} else {
			mt = http.DetectContentType(head)
		}
	}
	if base, _, err := mime.ParseMediaType(mt); err == nil {
		mt = base
	} else {
		mt = "application/octet-stream"
	}
	author := w.actor.ID
	if id := w.users[at.AuthorID]; id != 0 {
		author = id
	}
	res, err := w.svc.DB.Exec(`INSERT INTO attachments (issue_id, user_id, filename, mime, size, stored_name, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		issueID, author, filename, mt, written, stored, importTime(at.CreatedAt, store.Now()))
	if err != nil {
		_ = w.svc.Attachments.Remove(stored)
		return 0, "", err
	}
	id, _ := res.LastInsertId()
	return id, mt, nil
}

// ---------- finish: attachment references, numbering ----------

// attachmentRefRe matches the adapter convention `attachment:<ImportAttachment.ExternalID>` in Markdown.
var attachmentRefRe = regexp.MustCompile(`attachment:([^\s)\]"'<>]+)`)

// attachmentLinkRe matches a whole Markdown link or image to an attachment reference:
// [text](attachment:x) / ![text](attachment:x); link texts may contain escaped brackets.
var attachmentLinkRe = regexp.MustCompile(`(!?)\[((?:\\.|[^\]\\])*)\]\(attachment:([^\s)\]"'<>]+)\)`)

// rewriteAttachmentRefs points `attachment:<id>` references to the stored attachments. Links and
// images to attachments that were not imported (--no-attachments, too large, failed download,
// unknown id) degrade to a plain "📎 name" so no dead link remains.
func (w *importWriter) rewriteAttachmentRefs(s string) string {
	if !strings.Contains(s, "attachment:") {
		return s
	}
	s = attachmentLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		p := attachmentLinkRe.FindStringSubmatch(m)
		if _, ok := w.attachments[p[3]]; ok {
			return m // rewritten below
		}
		name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p[2]), "📎"))
		if name == "" {
			name = p[3]
		}
		return "📎 " + name // the link text stays Markdown-escaped, which renders as plain text
	})
	return attachmentRefRe.ReplaceAllStringFunc(s, func(m string) string {
		at, ok := w.attachments[strings.TrimPrefix(m, "attachment:")]
		if !ok {
			return m
		}
		u := "/api/attachments/" + strconv.FormatInt(at.id, 10)
		if at.image {
			u += "?inline=1"
		}
		return u
	})
}

// finish rewrites attachment references in the written texts (also when no attachment was
// imported, so that dead references degrade) and fixes the project's next issue number.
func (w *importWriter) finish(tx *sql.Tx) error {
	rewrite := func(table, col string, id int64) error {
		var text string
		if err := tx.QueryRow(`SELECT `+col+` FROM `+table+` WHERE id = ?`, id).Scan(&text); err != nil {
			return nil // deleted meanwhile
		}
		if nt := w.rewriteAttachmentRefs(text); nt != text {
			_, err := tx.Exec(`UPDATE `+table+` SET `+col+` = ? WHERE id = ?`, nt, id)
			return err
		}
		return nil
	}
	for id := range w.touchedIssues {
		if err := rewrite("issues", "description", id); err != nil {
			return err
		}
	}
	for _, id := range w.createdComments {
		if err := rewrite("comments", "body", id); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`UPDATE projects SET next_number = MAX(next_number, (SELECT COALESCE(MAX(number), 0) + 1 FROM issues WHERE project_id = ?)) WHERE id = ?`, w.pid, w.pid)
	return err
}

// ---------- small helpers ----------

// Written returns how many items were created or updated (used to report partial imports).
func (r *Report) Written() int {
	n := 0
	for _, c := range r.Counts {
		n += c.Created + c.Updated
	}
	return n
}
