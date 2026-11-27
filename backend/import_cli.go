package main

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

const cliUsage = `Kanban – schlankes Projekt- und Ticket-Tool

Verwendung:
  kanban [serve]                       Server starten (Standard)
  kanban import <quelle> [optionen]    Projekt aus einem anderen Tool importieren
  kanban import --help                 verfügbare Quellen und Optionen
  kanban export json --project KEY --out datei.json [--with-attachments verzeichnis]
                                       Projekt als JSON exportieren (Backup, Umzug, Skripte)
  kanban version                       Version anzeigen
  kanban help                          diese Hilfe

Datenverzeichnis: Umgebungsvariable DATA_DIR (Standard ./data) oder --data-dir.
In Docker: docker compose exec kanban kanban import …
`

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
		return 0
	}
	fmt.Fprintf(stderr, "Unbekannter Befehl %q.\n\n%s", args[0], cliUsage)
	return 2
}

// openStore opens the database of a data directory for CLI use (runs migrations).
func openStore(dataDir string) (*App, func(), error) {
	cfg := loadConfig()
	if dataDir != "" {
		cfg.DataDir = dataDir
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "attachments"), 0o755); err != nil {
		return nil, nil, fmt.Errorf("Datenverzeichnis: %w", err)
	}
	db, err := openDB(filepath.Join(cfg.DataDir, "kanban.db"))
	if err != nil {
		return nil, nil, fmt.Errorf("Datenbank: %w", err)
	}
	app := newApp(cfg, db)
	return app, func() { app.hub.closeAll(); db.Close() }, nil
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
	fs.StringVar(&c.dataDir, "data-dir", env("DATA_DIR", "./data"), "Datenverzeichnis von Kanban")
	fs.StringVar(&c.into, "into", "", "in ein bestehendes Projekt importieren (Schlüssel, z. B. WEB)")
	fs.StringVar(&c.key, "key", "", "Schlüssel für das neue Projekt (Standard: Schlüssel der Quelle)")
	fs.BoolVar(&c.createUsers, "create-users", false, "fehlende Benutzer anlegen (ohne Passwort: Anmeldung per SSO oder Admin setzt eins)")
	fs.StringVar(&c.as, "as", "", "ausführender Admin (Benutzername; Standard: erster aktiver Admin)")
	fs.BoolVar(&c.dryRun, "dry-run", false, "nur prüfen und Bericht anzeigen, nichts speichern")
	fs.BoolVar(&c.noAttachments, "no-attachments", false, "Anhänge nicht übernehmen")
	fs.StringVar(&c.statusMap, "status-map", "", "Status-Zuordnung, z. B. 'In Review=Review,Blocked=In Arbeit'")
	fs.BoolVar(&c.yes, "yes", false, "ohne Rückfrage importieren")
	fs.BoolVar(&c.jsonOut, "json", false, "Bericht als JSON ausgeben")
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
			return nil, fmt.Errorf("ungültige --status-map-Angabe %q (erwartet Quelle=Lane)", part)
		}
		out[strings.ToLower(k)] = v
	}
	return out, nil
}

func importUsage(w io.Writer) {
	fmt.Fprint(w, "Verwendung: kanban import <quelle> [optionen]\n\nQuellen:\n")
	for _, n := range importSourceNames() {
		fmt.Fprintf(w, "  %-14s %s\n", n, importSources[n].Usage)
	}
	fmt.Fprint(w, `
Gemeinsame Optionen:
  --into KEY          in ein bestehendes Projekt importieren
  --key KEY           Schlüssel für das neue Projekt
  --create-users      fehlende Benutzer anlegen
  --as BENUTZER       ausführender Admin
  --dry-run           nur prüfen, nichts speichern
  --no-attachments    Anhänge nicht übernehmen
  --status-map MAP    'Quelle=Lane,…' Status-Zuordnung
  --yes               ohne Rückfrage
  --json              Bericht als JSON
  --data-dir DIR      Datenverzeichnis (Standard: $DATA_DIR oder ./data)

Quellenspezifische Optionen: kanban import <quelle> --help
Mehrfaches Ausführen ist sicher: bereits importierte Tickets werden aktualisiert, nicht verdoppelt.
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
	factory, ok := importSources[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "Unbekannte Import-Quelle %q.\n\n", args[0])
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
		fmt.Fprintf(stderr, "Unerwartete Argumente: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	statusMap, err := parseStatusMap(common.statusMap)
	if err != nil {
		fmt.Fprintln(stderr, "Fehler:", err)
		return 2
	}
	src, err := build()
	if err != nil {
		fmt.Fprintln(stderr, "Fehler:", err)
		return 2
	}

	app, closeStore, err := openStore(common.dataDir)
	if err != nil {
		fmt.Fprintln(stderr, "Fehler:", err)
		return 1
	}
	defer closeStore()
	ctx, cancel := cliContext()
	defer cancel()
	logf := func(format string, a ...any) { fmt.Fprintf(stderr, format+"\n", a...) }

	logf("Lese Daten aus %s …", factory.Name)
	bundle, err := src.Fetch(ctx, logf)
	if err != nil {
		fmt.Fprintln(stderr, "Fehler beim Lesen der Quelle:", err)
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
		fmt.Fprintf(stdout, "%d Tickets nach %s importieren? [j/N] ", len(bundle.Issues), strings.ToUpper(target))
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "j", "ja", "y", "yes":
		default:
			fmt.Fprintln(stdout, "Abgebrochen.")
			return 1
		}
	}
	rep, err := app.applyImport(ctx, bundle, opts, logf)
	if rep != nil {
		if common.jsonOut {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(rep)
		} else {
			rep.print(stdout)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "Import fehlgeschlagen:", err)
		return 1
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
		fmt.Fprint(stdout, "Verwendung: kanban export json --project KEY --out datei.json [--with-attachments verzeichnis] [--data-dir DIR]\n")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "json" {
		fmt.Fprintf(stderr, "Unbekanntes Exportformat %q (verfügbar: json).\n", args[0])
		return 2
	}
	fs := flag.NewFlagSet("kanban export json", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", env("DATA_DIR", "./data"), "Datenverzeichnis von Kanban")
	project := fs.String("project", "", "Projektschlüssel (Pflicht)")
	out := fs.String("out", "", "Zieldatei (Pflicht; - für stdout)")
	attDir := fs.String("with-attachments", "", "Anhänge in dieses Verzeichnis kopieren und im JSON referenzieren")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *project == "" || *out == "" {
		fmt.Fprintln(stderr, "Fehler: --project und --out sind Pflicht.")
		return 2
	}
	if *out == "-" && *attDir != "" {
		fmt.Fprintln(stderr, "Fehler: --with-attachments braucht eine Ausgabedatei (nicht stdout).")
		return 2
	}
	app, closeStore, err := openStore(*dataDir)
	if err != nil {
		fmt.Fprintln(stderr, "Fehler:", err)
		return 1
	}
	defer closeStore()
	jsonDir := "."
	if *out != "-" {
		jsonDir = filepath.Dir(*out)
	}
	b, err := app.exportBundle(*project, *attDir, jsonDir)
	if err != nil {
		fmt.Fprintln(stderr, "Export fehlgeschlagen:", err)
		return 1
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		fmt.Fprintln(stderr, "Export fehlgeschlagen:", err)
		return 1
	}
	data = append(data, '\n')
	if *out == "-" {
		_, err = stdout.Write(data)
	} else {
		err = os.WriteFile(*out, data, 0o644)
	}
	if err != nil {
		fmt.Fprintln(stderr, "Export fehlgeschlagen:", err)
		return 1
	}
	if *out != "-" {
		fmt.Fprintf(stderr, "%d Tickets aus %s nach %s exportiert.\n", len(b.Issues), strings.ToUpper(*project), *out)
	}
	return 0
}

// ---------- report output ----------

func (r *importReport) print(w io.Writer) {
	title := fmt.Sprintf("Import aus %s", r.Source)
	if r.SourceURL != "" {
		title += " (" + r.SourceURL + ")"
	}
	state := "bestehendes Projekt"
	if r.ProjectCreated {
		state = "neues Projekt"
	}
	fmt.Fprintf(w, "\n%s → %s (%s)\n", title, r.ProjectKey, state)
	if r.DryRun {
		fmt.Fprintln(w, "DRY-RUN: es wurde nichts gespeichert, Anhänge wurden nicht heruntergeladen.")
	}
	fmt.Fprintf(w, "\n%-16s %8s %13s %13s\n", "", "neu", "aktualisiert", "übersprungen")
	for _, k := range importKinds {
		c := r.Counts[k.key]
		if c == nil {
			continue
		}
		fmt.Fprintf(w, "%-16s %8d %13d %13d\n", k.label, c.Created, c.Updated, c.Skipped)
	}
	if len(r.Users) > 0 {
		fmt.Fprintln(w, "\nBenutzer:")
		for _, u := range r.Users {
			who := u.Name
			if u.Email != "" {
				who += " <" + u.Email + ">"
			}
			switch u.Result {
			case "matched":
				fmt.Fprintf(w, "  %-44s zugeordnet → %s\n", who, u.Local)
			case "created":
				fmt.Fprintf(w, "  %-44s neu angelegt → %s\n", who, u.Local)
			default:
				fmt.Fprintf(w, "  %-44s nicht zugeordnet\n", who)
			}
		}
	}
	if len(r.Statuses) > 0 {
		fmt.Fprintln(w, "\nStatus → Lane:")
		for _, s := range r.Statuses {
			suffix := ""
			if s.Created {
				suffix = " (neu)"
			}
			fmt.Fprintf(w, "  %-28s → %s%s\n", s.Source, s.Lane, suffix)
		}
	}
	if len(r.KeyChanges) > 0 {
		fmt.Fprintf(w, "\nGeänderte Ticket-Keys (%d, Verweise in Texten wurden angepasst):\n", len(r.KeyChanges))
		for i, k := range r.KeyChanges {
			if i == 20 {
				fmt.Fprintf(w, "  … und %d weitere\n", len(r.KeyChanges)-20)
				break
			}
			fmt.Fprintf(w, "  %s → %s\n", k.Old, k.New)
		}
	}
	if len(r.Warnings) > 0 {
		fmt.Fprintf(w, "\nHinweise (%d):\n", len(r.Warnings))
		ws := append([]string(nil), r.Warnings...)
		sort.Strings(ws)
		for i, m := range ws {
			if i == 50 {
				fmt.Fprintf(w, "  … und %d weitere (--json zeigt alle)\n", len(ws)-50)
				break
			}
			fmt.Fprintf(w, "  - %s\n", m)
		}
	}
	if !r.DryRun {
		fmt.Fprintln(w, "\nFertig. Ist Kanban gerade im Browser geöffnet, die Seite neu laden.")
	}
}
