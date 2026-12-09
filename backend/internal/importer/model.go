// Package importer defines the intermediate model every import source maps into, and the
// registry of sources.
//
//	source adapter (Jira, OpenProject, JSON file, …)  ──►  *Bundle  ──►  import writer (internal/app)
//
// Adapters only fetch and map into this model; they never touch the database. The writer
// validates, maps users and statuses and writes everything in one place. All cross references
// inside a bundle use the source's external IDs (strings).
//
// Conventions for adapters (implemented by the writer):
//   - Inline attachments: in Description / comment Body, use `attachment:<Attachment.ExternalID>`
//     as the Markdown link target, e.g. `![screenshot](attachment:10042)`. After the files are
//     stored the writer rewrites it to `/api/attachments/<id>` (images: `?inline=1`).
//   - Issue references like `ABC-12` in texts are rewritten automatically when keys or numbers change.
//   - Texts are Markdown; adapters must not emit raw HTML (the UI does not render it anyway).
//   - Epics: list the source's epic type in IssueTypes with IsEpic and point top-level issues to
//     their epic with Issue.EpicID (not with a "relates" link, and not with ParentID). Where the
//     source structure does not fit (epic of an epic, subtask with its own epic), emit a "relates"
//     link and a warning instead. The writer re-checks all epic rules against the target project.
//   - CLI flag names reserved by the common import flags — do not register them in a source:
//     data-dir, into, key, create-users, as, dry-run, no-attachments, status-map, user-map, yes, json.
package importer

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"sort"
	"sync"
)

// ArchiveBundle is the bundle's file name inside a project archive (one ZIP file with the
// attachments under attachments/, written by the web export and `Writer.ExportZip`).
const ArchiveBundle = "project.json"

type Bundle struct {
	Source    string `json:"source"`     // "jira" | "openproject" | "json" | …
	SourceURL string `json:"source_url"` // base URL of the source instance (informational)
	// SourceID identifies the exporting instance (Kanban exports): imports remember what they
	// created per source, and two instances may share a URL (e.g. http://localhost:8080).
	SourceID string `json:"source_id,omitempty"`

	Project  Project   `json:"project"`
	Users    []User    `json:"users"`    // everyone referenced by issues/comments/attachments
	Statuses []Status  `json:"statuses"` // in board order (left → right)
	Sprints  []Sprint  `json:"sprints"`
	Versions []Version `json:"versions"`
	Issues   []Issue   `json:"issues"` // parents before children is NOT required
	Links    []Link    `json:"links"`

	// Optional project configuration. Issues may name labels and types not listed here; those
	// are created on first use (icon and colour guessed from the name).
	Labels     []Label     `json:"labels,omitempty"`      // label definitions (colour)
	IssueTypes []IssueType `json:"issue_types,omitempty"` // issue type definitions (icon, colour, default)

	Warnings []string `json:"warnings,omitempty"` // non-fatal mapping notes shown in the report
}

type Project struct {
	ExternalID  string `json:"external_id"`
	Key         string `json:"key"` // suggested key (source key/identifier); writer normalises it
	Name        string `json:"name"`
	Description string `json:"description"`
	UseSprints  bool   `json:"use_sprints"`
	Estimation  string `json:"estimation"` // points | hours | none
	// IsSupport: a support board (customer tickets; Kanban exports). Runs without sprints.
	IsSupport bool `json:"is_support,omitempty"`
}

type User struct {
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
	Email      string `json:"email"`          // primary match key (case-insensitive); may be empty (privacy settings)
	Username   string `json:"username"`       // suggestion for new accounts / secondary match
	Active     bool   `json:"active"`         // false: left the source (not created by --create-users); JSON default true
	Role       string `json:"role,omitempty"` // role in the exported project (Kanban exports): viewers stay viewers
}

// UnmarshalJSON reads a user; a missing "active" means active.
func (u *User) UnmarshalJSON(b []byte) error {
	type plain User
	p := plain{Active: true}
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*u = User(p)
	return nil
}

type Status struct {
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
	IsDone     bool   `json:"is_done"`
	Position   int    `json:"position"` // board order, ascending
}

type Sprint struct {
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
	Goal       string `json:"goal"`
	State      string `json:"state"`      // planned | active | closed
	StartDate  string `json:"start_date"` // YYYY-MM-DD or ""
	EndDate    string `json:"end_date"`   // YYYY-MM-DD or ""
	ClosedAt   string `json:"closed_at"`  // RFC3339 or ""
}

type Version struct {
	ExternalID  string `json:"external_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ReleaseDate string `json:"release_date"` // YYYY-MM-DD or ""
	Released    bool   `json:"released"`
}

// Label is a label definition. Color is one of blue, green, orange, purple, red, teal, pink,
// yellow, indigo, gray ("" picks the next free one).
type Label struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// IssueType is an issue type definition. Icon is one of task, bug, story, feature, epic,
// improvement, question, chore; Color as for labels ("" guesses both from the name).
type IssueType struct {
	Name      string `json:"name"`
	Icon      string `json:"icon,omitempty"`
	Color     string `json:"color,omitempty"`
	IsDefault bool   `json:"is_default,omitempty"` // default type for new issues (new projects only)
	// IsEpic marks the epic type (at most one per project; never the default): its issues collect
	// other issues (Issue.EpicID), are never in a sprint, never subtasks and carry the roadmap dates.
	IsEpic bool `json:"is_epic,omitempty"`
}

type Issue struct {
	ExternalID  string `json:"external_id"`
	Key         string `json:"key"`    // original key, e.g. "ABC-123" (informational / references)
	Number      int64  `json:"number"` // original number; writer keeps it when the target project allows it
	Title       string `json:"title"`
	Description string `json:"description"` // Markdown (adapters convert ADF / wiki markup / HTML)
	StatusID    string `json:"status_id"`   // Status.ExternalID
	Priority    string `json:"priority"`    // highest | high | medium | low | lowest
	Type        string `json:"type"`        // source issue type (Bug, Story, Task, Epic, …); mapped to a project type by name
	AssigneeID  string `json:"assignee_id"` // User.ExternalID or ""
	ReporterID  string `json:"reporter_id"`
	ParentID    string `json:"parent_id"`         // Issue.ExternalID — subtask parent (one level only)
	EpicID      string `json:"epic_id,omitempty"` // Issue.ExternalID of the epic (top-level issues only; subtasks follow their parent)
	// Customer is the name of the customer (company) of a customer ticket: an epic of a support
	// board (Kanban exports). The import gives that customer access to the board; accounts are not
	// part of an export.
	Customer  string   `json:"customer,omitempty"`
	SprintID  string   `json:"sprint_id"`  // Sprint.ExternalID or ""
	VersionID string   `json:"version_id"` // Version.ExternalID or "" (first fix version)
	Estimate  *float64 `json:"estimate"`   // in the project's estimation unit
	Labels    []string `json:"labels"`     // label names; missing project labels are created
	Rank      int      `json:"rank"`       // relative order, ascending (backlog/board order)
	CreatedAt string   `json:"created_at"` // RFC3339
	UpdatedAt string   `json:"updated_at"` // RFC3339
	// Roadmap dates (YYYY-MM-DD, start <= target), only kept for issues of the epic type.
	StartDate  string `json:"start_date,omitempty"`
	TargetDate string `json:"target_date,omitempty"`
	// StartAfterRelease: the epic starts the day after the release before its version (no StartDate).
	StartAfterRelease bool `json:"start_after_release,omitempty"`

	Comments    []Comment    `json:"comments"`
	Attachments []Attachment `json:"attachments"`
}

type Comment struct {
	ExternalID string `json:"external_id"`
	AuthorID   string `json:"author_id"`   // User.ExternalID
	AuthorName string `json:"author_name"` // fallback display name when the author can't be mapped
	Body       string `json:"body"`        // Markdown
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
	External   bool   `json:"external,omitempty"` // a reply to or from the customer (customer tickets)
	// FromCustomer marks a reply written by a customer account (customer accounts are not exported,
	// so the author alone can't tell).
	FromCustomer bool `json:"from_customer,omitempty"`
}

type Attachment struct {
	ExternalID string `json:"external_id"`
	Filename   string `json:"filename"`
	Mime       string `json:"mime"`
	Size       int64  `json:"size"`
	AuthorID   string `json:"author_id"`
	CreatedAt  string `json:"created_at"`
	External   bool   `json:"external,omitempty"` // shown to the customer in the portal
	// Exactly one of these provides the bytes:
	Path  string                                           `json:"path,omitempty"` // local file (JSON imports, relative to the JSON file)
	Fetch func(ctx context.Context) (io.ReadCloser, error) `json:"-"`              // set by API adapters (authenticated download)
}

type Link struct {
	Type     string `json:"type"`      // blocks | duplicates | relates   (source "blocks" target)
	SourceID string `json:"source_id"` // Issue.ExternalID
	TargetID string `json:"target_id"`
}

// ---------- source registry ----------

// Source fetches one source project and maps it into a bundle.
// logf reports progress (it is printed by the CLI); it must never print secrets.
type Source interface {
	Fetch(ctx context.Context, logf func(format string, args ...any)) (*Bundle, error)
}

// SourceFactory registers source-specific CLI flags on fs and returns a constructor
// that is called after flag parsing (validate required flags there).
type SourceFactory struct {
	Name  string // subcommand name, e.g. "jira"
	Usage string // one-line description for `kanban import --help`
	Flags func(fs *flag.FlagSet) func() (Source, error)
}

// registry holds the sources registered by the adapter packages' init functions.
var registry = struct {
	sync.RWMutex
	m map[string]SourceFactory
}{m: map[string]SourceFactory{}}

// Register adds a source; adapters call it from init(). Registering an empty or already
// used name is a programming error and panics (like database/sql.Register).
func Register(f SourceFactory) {
	if f.Name == "" || f.Flags == nil {
		panic("importer: Register needs a name and a flag function")
	}
	registry.Lock()
	defer registry.Unlock()
	if _, dup := registry.m[f.Name]; dup {
		panic("importer: source " + f.Name + " registered twice")
	}
	registry.m[f.Name] = f
}

// Lookup returns the registered source factory with the given name.
func Lookup(name string) (SourceFactory, bool) {
	registry.RLock()
	defer registry.RUnlock()
	f, ok := registry.m[name]
	return f, ok
}

// SourceNames lists the registered source names in alphabetical order.
func SourceNames() []string {
	registry.RLock()
	defer registry.RUnlock()
	names := make([]string, 0, len(registry.m))
	for n := range registry.m {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
