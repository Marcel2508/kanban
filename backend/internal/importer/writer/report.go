package writer

import (
	"fmt"
	"io"
	"sort"
)

// Print writes the human-readable report (CLI output).
func (r *Report) Print(w io.Writer) {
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
			case "skipped":
				fmt.Fprintf(w, "  %-44s skipped (--user-map)\n", who)
			default:
				if u.Note != "" {
					fmt.Fprintf(w, "  %-44s unmapped (%s)\n", who, u.Note)
				} else {
					fmt.Fprintf(w, "  %-44s unmapped\n", who)
				}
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
