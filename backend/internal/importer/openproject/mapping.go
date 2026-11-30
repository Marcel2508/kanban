package openproject

import (
	"kanban/internal/importer"
	"math"
	"sort"
	"strings"
)

// Mapping helpers: assignee, project key, priorities, sprint states, hierarchy and relations.

func assigneeLink(wp *apiWorkPackage) halLink {
	if wp.Links.Assignee.Href != "" {
		return wp.Links.Assignee
	}
	return wp.Links.Responsible
}

// suggestKey turns an OpenProject identifier into a Kanban project key (2-10 uppercase letters/digits).
func suggestKey(identifier string) string {
	parts := strings.FieldsFunc(strings.ToUpper(identifier), func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	})
	concat := strings.Join(parts, "")
	key := concat
	if len(parts) > 1 && len(concat) > 10 {
		var ini strings.Builder
		for _, p := range parts {
			ini.WriteByte(p[0])
		}
		if ini.Len() >= 2 {
			key = ini.String()
		}
	}
	if len(key) > 10 {
		key = key[:10]
	}
	if key == "" {
		key = "OP"
	}
	if key[0] < 'A' || key[0] > 'Z' {
		key = "P" + key
		if len(key) > 10 {
			key = key[:10]
		}
	}
	if len(key) < 2 {
		key += "P"
	}
	return key
}

// priorityMap maps OpenProject priorities by well-known names, otherwise by relative position.
func priorityMap(prios []apiPriority) map[int64]string {
	out := map[int64]string{}
	sorted := append([]apiPriority(nil), prios...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Position < sorted[j].Position })
	scale := []string{"lowest", "low", "medium", "high", "highest"}
	for i, p := range sorted {
		n := strings.ToLower(p.Name)
		switch {
		case strings.Contains(n, "immediate"), strings.Contains(n, "urgent"), strings.Contains(n, "critical"),
			strings.Contains(n, "sofort"), strings.Contains(n, "dringend"), strings.Contains(n, "kritisch"), strings.Contains(n, "blocker"):
			out[p.ID] = "highest"
		case strings.Contains(n, "highest"):
			out[p.ID] = "highest"
		case strings.Contains(n, "lowest"):
			out[p.ID] = "lowest"
		case strings.Contains(n, "high"), strings.Contains(n, "hoch"):
			out[p.ID] = "high"
		case strings.Contains(n, "normal"), strings.Contains(n, "medium"), strings.Contains(n, "mittel"):
			out[p.ID] = "medium"
		case strings.Contains(n, "low"), strings.Contains(n, "niedrig"):
			out[p.ID] = "low"
		default:
			if len(sorted) == 1 {
				out[p.ID] = "medium"
				continue
			}
			idx := int(math.Round(float64(i) / float64(len(sorted)-1) * 4))
			out[p.ID] = scale[idx]
		}
	}
	return out
}

// computeSprintStates assigns planned/active/closed to versions imported as sprints. At most one is active.
func computeSprintStates(versions map[int64]apiVersion, order []int64, asSprint map[int64]bool, today string) map[int64]string {
	states := map[int64]string{}
	var activeCandidates []int64
	for _, id := range order {
		if !asSprint[id] {
			continue
		}
		v := versions[id]
		switch {
		case v.Status == "closed":
			states[id] = "closed"
		case v.EndDate != "" && v.EndDate < today:
			states[id] = "closed"
		case v.StartDate != "" && v.StartDate <= today && (v.EndDate == "" || v.EndDate >= today):
			activeCandidates = append(activeCandidates, id)
		default:
			states[id] = "planned"
		}
	}
	if len(activeCandidates) > 0 {
		// the most recently started sprint is the active one; overlapping older ones stay planned
		sort.Slice(activeCandidates, func(i, j int) bool {
			return versions[activeCandidates[i]].StartDate > versions[activeCandidates[j]].StartDate
		})
		states[activeCandidates[0]] = "active"
		for _, id := range activeCandidates[1:] {
			states[id] = "planned"
		}
	}
	return states
}

// isEpicType reports whether an OpenProject type (by name) is the epic type.
func isEpicType(name string) bool { return strings.EqualFold(strings.TrimSpace(name), "epic") }

// hierarchy is OpenProject's work package tree mapped onto epics and one level of subtasks.
type hierarchy struct {
	parent      map[int64]int64 // subtask → parent
	epic        map[int64]int64 // member → epic
	links       []importer.Link // relations that do not fit, as "relates" links
	deep        int             // nested deeper than one subtask level
	missing     int             // parent not part of the import
	nestedEpics int             // epics with a parent (epics are never subtasks)
}

// flattenHierarchy maps the parent tree: a child of an epic belongs to that epic (and stays a
// top-level issue), other children become subtasks if their parent is top-level. Children of
// subtasks and epics with a parent become "relates" links.
func flattenHierarchy(parentOf map[int64]int64, imported map[int64]*apiWorkPackage, isEpic func(id int64) bool) hierarchy {
	h := hierarchy{parent: map[int64]int64{}, epic: map[int64]int64{}}
	ids := make([]int64, 0, len(parentOf))
	for id := range parentOf {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	link := func(id, p int64) {
		h.links = append(h.links, importer.Link{Type: "relates", SourceID: idStr(id), TargetID: idStr(p)})
	}
	for _, id := range ids {
		if _, ok := imported[id]; !ok {
			continue
		}
		p := parentOf[id]
		if _, ok := imported[p]; !ok {
			h.missing++
			continue
		}
		switch {
		case isEpic(id):
			h.nestedEpics++
			link(id, p)
		case isEpic(p):
			h.epic[id] = p
		default:
			// the parent is a subtask itself if it has an imported parent that is no epic
			if gp, hasGrand := parentOf[p]; hasGrand && !isEpic(gp) {
				if _, gpImported := imported[gp]; gpImported {
					h.deep++
					link(id, p)
					continue
				}
			}
			h.parent[id] = p
		}
	}
	return h
}

// mapRelations converts OpenProject relations to Kanban link types. Returns links and the number skipped
// because one end is not imported.
func mapRelations(rels []apiRelation, imported map[int64]*apiWorkPackage) ([]importer.Link, int) {
	var out []importer.Link
	outside := 0
	seen := map[int64]bool{}
	for _, r := range rels {
		if r.ID != 0 {
			if seen[r.ID] {
				continue
			}
			seen[r.ID] = true
		}
		_, from, ok1 := hrefID(r.Links.From.Href)
		_, to, ok2 := hrefID(r.Links.To.Href)
		if !ok1 || !ok2 || from == to {
			continue
		}
		if imported[from] == nil || imported[to] == nil {
			outside++
			continue
		}
		f, t := idStr(from), idStr(to)
		switch strings.ToLower(r.Type) {
		case "blocks":
			out = append(out, importer.Link{Type: "blocks", SourceID: f, TargetID: t})
		case "blocked":
			out = append(out, importer.Link{Type: "blocks", SourceID: t, TargetID: f})
		case "duplicates":
			out = append(out, importer.Link{Type: "duplicates", SourceID: f, TargetID: t})
		case "duplicated":
			out = append(out, importer.Link{Type: "duplicates", SourceID: t, TargetID: f})
		default: // relates, follows, precedes, includes, partof, requires, required, …
			out = append(out, importer.Link{Type: "relates", SourceID: f, TargetID: t})
		}
	}
	return out, outside
}

// dedupeLinks removes duplicates; "relates" is undirected.
func dedupeLinks(links []importer.Link) []importer.Link {
	seen := map[string]bool{}
	var out []importer.Link
	for _, l := range links {
		a, b := l.SourceID, l.TargetID
		if l.Type == "relates" && b < a {
			a, b = b, a
		}
		k := l.Type + "|" + a + "|" + b
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, l)
	}
	return out
}
