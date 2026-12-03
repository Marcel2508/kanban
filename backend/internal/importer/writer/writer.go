// Package writer turns an importer.Bundle (from any source adapter) into projects, lanes,
// users, sprints, versions, issues, comments, attachments and links, and exports a project
// back into a bundle (the JSON exchange format).
package writer

// How the import works:
//
// - External IDs are recorded in import_map, so re-running an import updates instead of duplicating.
// - Writes happen in short transactions (batches) so a running server stays responsive.
//   A dry run executes everything in ONE transaction that is rolled back (exact preview, nothing stored).
// - Attachments are downloaded outside of transactions.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"kanban/internal/access"
	"kanban/internal/blob"
	"kanban/internal/clock"
	"kanban/internal/domain"
	"kanban/internal/importer"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"regexp"
	"sort"
	"strings"
)

// Site is the runtime configuration the writer needs (implemented by *settings.Service).
type Site interface {
	AppURL() string
	MaxUploadMB() int64
	InstanceID() string
}

// Writer imports and exports projects.
type Writer struct {
	DB          *store.DB
	Auth        access.Authorizer
	Site        Site
	Events      realtime.Publisher
	Attachments blob.Store
	Clock       clock.Clock // date of export files and their entries; nil = system time
	// MaxImportBytes limits a web import upload (0: DefaultMaxImportBytes).
	MaxImportBytes int64
}

// Options control an import.
type Options struct {
	Into          string            // existing project key
	Key           string            // key for a new project
	CreateUsers   bool              // create missing users (no local password)
	InactiveUsers bool              // create them deactivated (an admin activates them later)
	EmailOnly     bool              // match people by e-mail only, never by username alone
	FreshProject  bool              // without Into: always a new project; an earlier import stays the one linked to the file
	UpdateOnly    bool              // with Into: the project must hold an earlier import of this file's project
	As            string            // acting admin/owner (username or email); default: first active admin
	DryRun        bool              // roll everything back
	NoAttachments bool              // skip attachment downloads
	StatusMap     map[string]string // lower(source status name) → lane name
	UserMap       map[string]string // lower(source username, e-mail or name) → local username or e-mail
	Lang          string            // "de" or "en" for texts the import writes; default: the acting user's language
}

// ErrProjectExists: a new project was asked for, but its key is taken.
var ErrProjectExists = errors.New("project already exists")

// ErrNotImported: Options.UpdateOnly, but the target project has issues and none from this source,
// so an update would add every issue a second time.
var ErrNotImported = errors.New("project holds no earlier import of this file")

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
	attachments     map[string]localAttachment // importer.Attachment external id → stored attachment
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
		source: b.Source, sourceURL: sourceKey(b),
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

// sourceKey identifies where a bundle comes from in import_map: its URL, plus the exporting
// instance's id when the bundle has one (Kanban exports).
func sourceKey(b *importer.Bundle) string {
	u := strings.TrimRight(b.SourceURL, "/")
	if b.SourceID != "" {
		u += "#" + b.SourceID
	}
	return u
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

// lang is the language of the texts the import writes (default lanes and types, comment prefixes,
// placeholders) and of the users it creates: --lang, else the acting user's language.
func (w *importWriter) lang() string {
	l := w.opt.Lang
	if l == "" && w.actor != nil {
		l = w.actor.Lang
	}
	if l == "en" {
		return "en"
	}
	return "de"
}

// tr picks the German or English text.
func (w *importWriter) tr(de, en string) string {
	if w.lang() == "en" {
		return en
	}
	return de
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
	// A fresh copy of an earlier import (Options.FreshProject) leaves the earlier one linked, so
	// that one can still be updated from the file.
	onConflict := `DO UPDATE SET local_id = excluded.local_id`
	if w.opt.FreshProject {
		onConflict = `DO NOTHING`
	}
	_, err := q.Exec(`INSERT INTO import_map (source, source_url, kind, external_id, local_id) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(source, source_url, kind, external_id) `+onConflict,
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
		if err := useExisting(w.opt.Into); err != nil {
			return err
		}
		return w.checkUpdate()
	}
	// Re-run of an earlier import into a new project → continue in that project.
	if pid, ok := w.mapped("project", w.projectExt()); ok && !w.opt.FreshProject {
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
		return fmt.Errorf("%w: %s — import into it with --into %s or choose another key with --key", ErrProjectExists, key, key)
	}
	w.newProject, w.projectKey = true, key
	w.useSprints = w.b.Project.UseSprints || len(w.b.Sprints) > 0
	return nil
}

// checkUpdate enforces Options.UpdateOnly: an existing project with issues must hold at least one
// issue imported from this source, else every issue of the file would be added again.
func (w *importWriter) checkUpdate() error {
	if !w.opt.UpdateOnly {
		return nil
	}
	var n int
	if err := w.svc.DB.QueryRow(`SELECT COUNT(*) FROM issues WHERE project_id = ?`, w.pid).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	var found int
	if err := w.svc.DB.QueryRow(`SELECT COUNT(*) FROM import_map m JOIN issues i ON i.id = m.local_id
		WHERE m.source = ? AND m.source_url = ? AND m.kind = 'issue' AND i.project_id = ? LIMIT 1`,
		w.source, w.sourceURL, w.pid).Scan(&found); err != nil {
		return err
	}
	if found == 0 {
		return fmt.Errorf("%w: %s", ErrNotImported, w.projectKey)
	}
	return nil
}

// ---------- finish: attachment references, numbering ----------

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
