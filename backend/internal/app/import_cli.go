package app

// Command line: `kanban [serve]`, `kanban import <source> …`, `kanban export json …`, `kanban help|version`.
//
// The CLI opens the same SQLite database as the server (DATA_DIR). Running it while the server
// is up is fine (WAL mode + busy timeout); in Docker: `docker compose exec kanban kanban import …`.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"kanban/internal/importer"
	_ "kanban/internal/importer/jira"        // registers the "jira" source
	_ "kanban/internal/importer/jsonfile"    // registers the "json" source
	_ "kanban/internal/importer/openproject" // registers the "openproject" source
	"kanban/internal/store"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"syscall"
)

// version can be set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

func versionString() string {
	v := version
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				v += " (" + s.Value[:7] + ")"
			}
		}
	}
	return v
}

const cliUsage = `Kanban – a lean, self-hosted project and issue tracker

Usage:
  kanban [serve]                       start the server (default)
  kanban import <source> [options]     import a project from another tool
  kanban import --help                 list sources and options
  kanban export json --project KEY --out file.json [--with-attachments dir]
                                       export a project as JSON (backup, migration, scripts)
  kanban version                       print the version and license
  kanban help                          show this help

Data directory: environment variable DATA_DIR (default ./data) or --data-dir.
In Docker: docker compose exec kanban kanban import …

License: AGPL-3.0-or-later (see LICENSE).
`

const licenseNotice = `License: AGPL-3.0-or-later — https://www.gnu.org/licenses/agpl-3.0.html
This program comes with ABSOLUTELY NO WARRANTY. This is free software, and you are welcome to redistribute it under certain conditions; see LICENSE.`

// runCommand dispatches subcommands and returns the process exit code.
func runCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "serve" {
		runServer()
		return 0
	}
	switch args[0] {
	case "import":
		return cmdImport(args[1:], stdin, stdout, stderr)
	case "export":
		return cmdExport(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, cliUsage)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, "kanban", versionString())
		fmt.Fprintln(stdout, licenseNotice)
		return 0
	}
	fmt.Fprintf(stderr, "Unknown command %q.\n\n%s", args[0], cliUsage)
	return 2
}

// openStore opens the database of a data directory for CLI use (runs migrations).
func openStore(dataDir string) (*App, func(), error) {
	cfg := loadConfig()
	if dataDir != "" {
		cfg.DataDir = dataDir
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "attachments"), 0o755); err != nil {
		return nil, nil, fmt.Errorf("data directory: %w", err)
	}
	db, err := store.Open(filepath.Join(cfg.DataDir, "kanban.db"))
	if err != nil {
		return nil, nil, fmt.Errorf("database: %w", err)
	}
	app := newApp(cfg, db)
	return app, func() { app.hub.CloseAll(); db.Close() }, nil
}

func cliContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// ---------- import ----------

// importCLIFlags are registered for every import source. Adapters must not reuse these names:
// data-dir, into, key, create-users, as, dry-run, no-attachments, status-map, yes, json.
type importCLIFlags struct {
	dataDir       string
	into          string
	key           string
	createUsers   bool
	as            string
	dryRun        bool
	noAttachments bool
	statusMap     string
	yes           bool
	jsonOut       bool
}

func registerCommonImportFlags(fs *flag.FlagSet) *importCLIFlags {
	c := &importCLIFlags{}
	fs.StringVar(&c.dataDir, "data-dir", env("DATA_DIR", "./data"), "Kanban data directory")
	fs.StringVar(&c.into, "into", "", "import into an existing project (key, e.g. WEB)")
	fs.StringVar(&c.key, "key", "", "key for the new project (default: the source's key)")
	fs.BoolVar(&c.createUsers, "create-users", false, "create missing users (without password: they sign in via SSO or an admin sets one)")
	fs.StringVar(&c.as, "as", "", "acting admin (username; default: first active admin)")
	fs.BoolVar(&c.dryRun, "dry-run", false, "validate and print the report, write nothing")
	fs.BoolVar(&c.noAttachments, "no-attachments", false, "skip attachments")
	fs.StringVar(&c.statusMap, "status-map", "", "status mapping, e.g. 'In Review=Review,Blocked=In Progress'")
	fs.BoolVar(&c.yes, "yes", false, "import without asking for confirmation")
	fs.BoolVar(&c.jsonOut, "json", false, "print the report as JSON")
	return c
}

// parseStatusMap parses 'Source=Lane,Other=Lane 2' into lower(source) → lane.
func parseStatusMap(s string) (map[string]string, error) {
	out := map[string]string{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" || v == "" {
			return nil, fmt.Errorf("invalid --status-map entry %q (expected Source=Lane)", part)
		}
		out[strings.ToLower(k)] = v
	}
	return out, nil
}

func importUsage(w io.Writer) {
	fmt.Fprint(w, "Usage: kanban import <source> [options]\n\nSources:\n")
	for _, n := range importer.SourceNames() {
		fmt.Fprintf(w, "  %-14s %s\n", n, mustSource(n).Usage)
	}
	fmt.Fprint(w, `
Common options:
  --into KEY          import into an existing project
  --key KEY           key for the new project
  --create-users      create missing users
  --as USER           acting admin
  --dry-run           validate only, write nothing
  --no-attachments    skip attachments
  --status-map MAP    'Source=Lane,…' status mapping
  --yes               don't ask for confirmation
  --json              print the report as JSON
  --data-dir DIR      data directory (default: $DATA_DIR or ./data)

Source-specific options: kanban import <source> --help
Re-running is safe: already imported issues are updated, not duplicated.
`)
}

func cmdImport(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		importUsage(stderr)
		return 2
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		importUsage(stdout)
		return 0
	}
	factory, ok := importer.Lookup(args[0])
	if !ok {
		fmt.Fprintf(stderr, "Unknown import source %q.\n\n", args[0])
		importUsage(stderr)
		return 2
	}
	fs := flag.NewFlagSet("kanban import "+factory.Name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	common := registerCommonImportFlags(fs)
	build := factory.Flags(fs)
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "Unexpected arguments: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	statusMap, err := parseStatusMap(common.statusMap)
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 2
	}
	src, err := build()
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 2
	}

	app, closeStore, err := openStore(common.dataDir)
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	defer closeStore()
	ctx, cancel := cliContext()
	defer cancel()
	logf := func(format string, a ...any) { fmt.Fprintf(stderr, format+"\n", a...) }

	logf("Reading data from %s …", factory.Name)
	bundle, err := src.Fetch(ctx, logf)
	if err != nil {
		fmt.Fprintln(stderr, "Error reading the source:", err)
		return 1
	}
	opts := importOptions{
		Into: common.into, Key: common.key, CreateUsers: common.createUsers, As: common.as,
		DryRun: common.dryRun, NoAttachments: common.noAttachments, StatusMap: statusMap,
	}
	if !opts.DryRun && !common.yes && isTerminal(stdin) {
		target := opts.Into
		if target == "" {
			target = opts.Key
		}
		if target == "" {
			target = normalizeProjectKey(bundle.Project.Key)
		}
		fmt.Fprintf(stdout, "Import %d issues into %s? [y/N] ", len(bundle.Issues), strings.ToUpper(target))
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes", "j", "ja":
		default:
			fmt.Fprintln(stdout, "Aborted.")
			return 1
		}
	}
	rep, err := app.applyImport(ctx, bundle, opts, logf)
	if err != nil {
		fmt.Fprintln(stderr, "Import failed:", err)
		if rep != nil && rep.written() > 0 && !rep.DryRun {
			fmt.Fprintf(stderr, "%d items were written before the error; re-running the import is safe.\n", rep.written())
		}
		return 1
	}
	if common.jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		rep.print(stdout)
	}
	return 0
}

func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// ---------- export ----------

func cmdExport(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, "Usage: kanban export json --project KEY --out file.json [--with-attachments dir] [--data-dir DIR]\n")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "json" {
		fmt.Fprintf(stderr, "Unknown export format %q (available: json).\n", args[0])
		return 2
	}
	fs := flag.NewFlagSet("kanban export json", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", env("DATA_DIR", "./data"), "Kanban data directory")
	project := fs.String("project", "", "project key (required)")
	out := fs.String("out", "", "output file (required; - for stdout)")
	attDir := fs.String("with-attachments", "", "copy attachments into this directory and reference them in the JSON")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *project == "" || *out == "" {
		fmt.Fprintln(stderr, "Error: --project and --out are required.")
		return 2
	}
	if *out == "-" && *attDir != "" {
		fmt.Fprintln(stderr, "Error: --with-attachments needs an output file (not stdout).")
		return 2
	}
	app, closeStore, err := openStore(*dataDir)
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	defer closeStore()
	jsonDir := "."
	if *out != "-" {
		jsonDir = filepath.Dir(*out)
	}
	b, err := app.exportBundle(*project, *attDir, jsonDir)
	if err != nil {
		fmt.Fprintln(stderr, "Export failed:", err)
		return 1
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		fmt.Fprintln(stderr, "Export failed:", err)
		return 1
	}
	data = append(data, '\n')
	if *out == "-" {
		_, err = stdout.Write(data)
	} else {
		err = os.WriteFile(*out, data, 0o644)
	}
	if err != nil {
		fmt.Fprintln(stderr, "Export failed:", err)
		return 1
	}
	if *out != "-" {
		fmt.Fprintf(stderr, "Exported %d issues from %s to %s.\n", len(b.Issues), strings.ToUpper(*project), *out)
	}
	return 0
}

// ---------- report output ----------

func (r *importReport) print(w io.Writer) {
	title := fmt.Sprintf("Import from %s", r.Source)
	if r.SourceURL != "" {
		title += " (" + r.SourceURL + ")"
	}
	state := "existing project"
	if r.ProjectCreated {
		state = "new project"
	}
	fmt.Fprintf(w, "\n%s → %s (%s)\n", title, r.ProjectKey, state)
	if r.DryRun {
		fmt.Fprintln(w, "DRY-RUN: nothing was saved, attachments were not downloaded.")
	}
	fmt.Fprintf(w, "\n%-16s %8s %13s %13s\n", "", "created", "updated", "skipped")
	for _, k := range importKinds {
		c := r.Counts[k.key]
		if c == nil {
			continue
		}
		fmt.Fprintf(w, "%-16s %8d %13d %13d\n", k.label, c.Created, c.Updated, c.Skipped)
	}
	if len(r.Users) > 0 {
		fmt.Fprintln(w, "\nUsers:")
		for _, u := range r.Users {
			who := u.Name
			if u.Email != "" {
				who += " <" + u.Email + ">"
			}
			switch u.Result {
			case "matched":
				fmt.Fprintf(w, "  %-44s matched → %s\n", who, u.Local)
			case "created":
				fmt.Fprintf(w, "  %-44s created → %s\n", who, u.Local)
			default:
				fmt.Fprintf(w, "  %-44s unmapped\n", who)
			}
		}
	}
	if len(r.Statuses) > 0 {
		fmt.Fprintln(w, "\nStatus → Lane:")
		for _, s := range r.Statuses {
			suffix := ""
			if s.Created {
				suffix = " (new)"
			}
			fmt.Fprintf(w, "  %-28s → %s%s\n", s.Source, s.Lane, suffix)
		}
	}
	if len(r.KeyChanges) > 0 {
		fmt.Fprintf(w, "\nChanged issue keys (%d; references in texts were rewritten):\n", len(r.KeyChanges))
		for i, k := range r.KeyChanges {
			if i == 20 {
				fmt.Fprintf(w, "  … and %d more\n", len(r.KeyChanges)-20)
				break
			}
			fmt.Fprintf(w, "  %s → %s\n", k.Old, k.New)
		}
	}
	if len(r.Warnings) > 0 {
		fmt.Fprintf(w, "\nWarnings (%d):\n", len(r.Warnings))
		ws := append([]string(nil), r.Warnings...)
		sort.Strings(ws)
		for i, m := range ws {
			if i == 50 {
				fmt.Fprintf(w, "  … and %d more (--json shows all)\n", len(ws)-50)
				break
			}
			fmt.Fprintf(w, "  - %s\n", m)
		}
	}
	if !r.DryRun {
		fmt.Fprintln(w, "\nDone. If Kanban is open in a browser, reload the page.")
	}
}
