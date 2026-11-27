package main

// Intermediate import model shared by all importers.
//
//   source adapter (Jira, OpenProject, JSON file, …)  ──►  *ImportBundle  ──►  applyImport (writer)
//
// Adapters only FETCH and MAP into this model; they never touch the database.
// The writer validates, maps users/statuses and writes everything in one place.
// All cross references inside a bundle use the source's external IDs (strings).
//
// Conventions for adapters (implemented by the writer, import_writer.go):
//   - Inline attachments: in Description / comment Body, use `attachment:<ImportAttachment.ExternalID>` as the
//     Markdown link target, e.g. `![screenshot](attachment:10042)`. After the files are stored the writer
//     rewrites it to `/api/attachments/<id>` (images: `?inline=1`). Unknown ids are left unchanged.
//   - Issue references like `ABC-12` in texts are rewritten automatically when keys/numbers change.
//   - CLI flag names reserved by the common import flags (import_cli.go) — do not register them in a source:
//     data-dir, into, key, create-users, as, dry-run, no-attachments, status-map, yes, json.

import (
	"context"
	"flag"
	"io"
	"sort"
)

type ImportBundle struct {
	Source    string `json:"source"`     // "jira" | "openproject" | "json" | …
	SourceURL string `json:"source_url"` // base URL of the source instance (informational)

	Project  ImportProject   `json:"project"`
	Users    []ImportUser    `json:"users"`    // everyone referenced by issues/comments/attachments
	Statuses []ImportStatus  `json:"statuses"` // in board order (left → right)
	Sprints  []ImportSprint  `json:"sprints"`
	Versions []ImportVersion `json:"versions"`
	Issues   []ImportIssue   `json:"issues"` // parents before children is NOT required
	Links    []ImportLink    `json:"links"`

	Warnings []string `json:"warnings,omitempty"` // non-fatal mapping notes shown in the report
}

type ImportProject struct {
	ExternalID  string `json:"external_id"`
	Key         string `json:"key"` // suggested key (source key/identifier); writer normalises it
	Name        string `json:"name"`
	Description string `json:"description"`
	UseSprints  bool   `json:"use_sprints"`
	Estimation  string `json:"estimation"` // points | hours | none
}

type ImportUser struct {
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
	Email      string `json:"email"`    // primary match key (case-insensitive); may be empty (privacy settings)
	Username   string `json:"username"` // suggestion for new accounts / secondary match
	Active     bool   `json:"active"`
}

type ImportStatus struct {
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
	IsDone     bool   `json:"is_done"`
	Position   int    `json:"position"` // board order, ascending
}

type ImportSprint struct {
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
	Goal       string `json:"goal"`
	State      string `json:"state"`      // planned | active | closed
	StartDate  string `json:"start_date"` // YYYY-MM-DD or ""
	EndDate    string `json:"end_date"`   // YYYY-MM-DD or ""
	ClosedAt   string `json:"closed_at"`  // RFC3339 or ""
}

type ImportVersion struct {
	ExternalID  string `json:"external_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ReleaseDate string `json:"release_date"` // YYYY-MM-DD or ""
	Released    bool   `json:"released"`
}

type ImportIssue struct {
	ExternalID  string   `json:"external_id"`
	Key         string   `json:"key"`    // original key, e.g. "ABC-123" (informational / references)
	Number      int64    `json:"number"` // original number; writer keeps it when the target project allows it
	Title       string   `json:"title"`
	Description string   `json:"description"` // Markdown (adapters convert ADF / wiki markup / HTML)
	StatusID    string   `json:"status_id"`   // ImportStatus.ExternalID
	Priority    string   `json:"priority"`    // highest | high | medium | low | lowest
	Type        string   `json:"type"`        // source issue type (Bug, Story, Task, Epic, …) — informational
	AssigneeID  string   `json:"assignee_id"` // ImportUser.ExternalID or ""
	ReporterID  string   `json:"reporter_id"`
	ParentID    string   `json:"parent_id"`  // ImportIssue.ExternalID — subtask parent (one level only)
	SprintID    string   `json:"sprint_id"`  // ImportSprint.ExternalID or ""
	VersionID   string   `json:"version_id"` // ImportVersion.ExternalID or "" (first fix version)
	Estimate    *float64 `json:"estimate"`   // in the project's estimation unit
	Labels      []string `json:"labels"`     // no label feature (yet): writer appends them to the description footer
	Rank        int      `json:"rank"`       // relative order, ascending (backlog/board order)
	CreatedAt   string   `json:"created_at"` // RFC3339
	UpdatedAt   string   `json:"updated_at"` // RFC3339

	Comments    []ImportComment    `json:"comments"`
	Attachments []ImportAttachment `json:"attachments"`
}

type ImportComment struct {
	ExternalID string `json:"external_id"`
	AuthorID   string `json:"author_id"`   // ImportUser.ExternalID
	AuthorName string `json:"author_name"` // fallback display name when the author can't be mapped
	Body       string `json:"body"`        // Markdown
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

type ImportAttachment struct {
	ExternalID string `json:"external_id"`
	Filename   string `json:"filename"`
	Mime       string `json:"mime"`
	Size       int64  `json:"size"`
	AuthorID   string `json:"author_id"`
	CreatedAt  string `json:"created_at"`
	// Exactly one of these provides the bytes:
	Path  string                                           `json:"path,omitempty"` // local file (JSON imports, relative to the JSON file)
	Fetch func(ctx context.Context) (io.ReadCloser, error) `json:"-"`              // set by API adapters (authenticated download)
}

type ImportLink struct {
	Type     string `json:"type"`      // blocks | duplicates | relates   (source "blocks" target)
	SourceID string `json:"source_id"` // ImportIssue.ExternalID
	TargetID string `json:"target_id"`
}

// ---------- source registry ----------

// importSource fetches one source project and maps it into a bundle.
// logf reports progress (it is printed by the CLI); it must never print secrets.
type importSource interface {
	Fetch(ctx context.Context, logf func(format string, args ...any)) (*ImportBundle, error)
}

// importSourceFactory registers source-specific CLI flags on fs and returns a constructor
// that is called after flag parsing (validate required flags there).
type importSourceFactory struct {
	Name  string // subcommand name, e.g. "jira"
	Usage string // one-line description for `kanban import --help`
	Flags func(fs *flag.FlagSet) func() (importSource, error)
}

var importSources = map[string]importSourceFactory{}

// registerImportSource is called from init() of each adapter file.
func registerImportSource(f importSourceFactory) { importSources[f.Name] = f }

func importSourceNames() []string {
	names := make([]string, 0, len(importSources))
	for n := range importSources {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
