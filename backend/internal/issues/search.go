package issues

import (
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/store"
	"kanban/internal/textx"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxSearchQuery is the longest search query (runes); longer ones answer 400 too_long.
const MaxSearchQuery = 200

// epicOfIssue is the SQL for issue i's epic: its own, or (subtasks) its parent's.
const epicOfIssue = `COALESCE(i.epic_id, (SELECT pi.epic_id FROM issues pi WHERE pi.id = i.parent_id))`

// Search serves GET /api/search?q=…&project=KEY&epic=KEY|none&limit=N across visible projects. epic
// narrows the hits to one epic's issues (subtasks count with their parent) or, with "none", to issues
// without epic (epics themselves excluded); limit is 1–100 (default 30).
func (svc *Service) Search(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) < 2 {
		httpx.WriteJSON(w, 200, []domain.SearchHit{})
		return nil
	}
	// contains_word folds and scans the query once per title and description of every visible
	// issue: a long query (MCP requests may be 32 MB) would tie up the database for minutes.
	if err := textx.TooLong(q, MaxSearchQuery, "query"); err != nil {
		return err
	}
	// The query must start a word ("the" finds "theme", not "whether"); case is ignored for every
	// letter, "über" finds "Über" (contains_word, registered by store).
	where := `WHERE (contains_word(i.title, ?) OR contains_word(i.description, ?) OR (p.key || '-' || i.number) = ? COLLATE NOCASE)`
	args := []any{q, q, q}
	if !u.IsAdmin {
		where += ` AND i.project_id IN (SELECT project_id FROM project_members WHERE user_id = ?)`
		args = append(args, u.ID)
	}
	if pk := r.URL.Query().Get("project"); pk != "" {
		where += ` AND p.key = ?`
		args = append(args, strings.ToUpper(pk))
	}
	switch ek := strings.TrimSpace(r.URL.Query().Get("epic")); {
	case ek == "":
	case strings.EqualFold(ek, "none"):
		where += ` AND ` + epicOfIssue + ` IS NULL AND NOT EXISTS (SELECT 1 FROM issue_types t WHERE t.id = i.type_id AND t.is_epic = 1)`
	default:
		e, _, err := svc.ForUser(u, ek) // 404 for unknown issues and projects the caller can't see
		if err != nil {
			return err
		}
		if err := checkEpic(svc.DB, e.ProjectID, e.ID); err != nil {
			return err
		}
		where += ` AND ` + epicOfIssue + ` = ?`
		args = append(args, e.ID)
	}
	limit := 30
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return httpx.NewError(400, "validation", "limit must be between 1 and 100")
		}
		limit = n
	}
	res, err := queryIssues(svc.DB, where+` ORDER BY (p.key || '-' || i.number) = ? COLLATE NOCASE DESC, i.updated_at DESC LIMIT ?`, append(args, q, limit)...)
	if err != nil {
		return err
	}
	hits, err := searchHits(svc.DB, res, q)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, hits)
	return nil
}

// searchHits adds project, status, type, assignee, epic and a description snippet to search results
// (one query for all of them).
func searchHits(q store.Querier, res []domain.IssueSummary, query string) ([]domain.SearchHit, error) {
	hits := make([]domain.SearchHit, len(res))
	if len(res) == 0 {
		return hits, nil
	}
	idx := make(map[int64]int, len(res))
	ph := make([]string, len(res))
	args := make([]any, len(res))
	for n, s := range res {
		hits[n].IssueSummary = s
		idx[s.ID] = n
		ph[n], args[n] = "?", s.ID
	}
	rows, err := q.Query(`SELECT i.id, p.name, l.name, l.is_done,
		l.id = (SELECT f.id FROM lanes f WHERE f.project_id = i.project_id ORDER BY f.position, f.id LIMIT 1),
		t.name, t.icon, t.color, COALESCE(t.is_epic, 0), u.name, e.title, i.description
		FROM issues i JOIN projects p ON p.id = i.project_id JOIN lanes l ON l.id = i.lane_id
		LEFT JOIN issue_types t ON t.id = i.type_id LEFT JOIN users u ON u.id = i.assignee_id
		LEFT JOIN issues e ON e.id = `+epicOfIssue+`
		WHERE i.id IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var done, first bool
		var desc string
		var h domain.SearchHit
		if err := rows.Scan(&id, &h.ProjectName, &h.Status, &done, &first, &h.TypeName, &h.TypeIcon, &h.TypeColor, &h.IsEpic,
			&h.AssigneeName, &h.EpicTitle, &desc); err != nil {
			return nil, err
		}
		n, ok := idx[id]
		if !ok {
			continue
		}
		h.IssueSummary = hits[n].IssueSummary
		switch {
		case done:
			h.StatusTone = "done"
		case first:
			h.StatusTone = "todo"
		default:
			h.StatusTone = "active"
		}
		if !textx.ContainsWord(h.Title, query) {
			h.Snippet = snippet(desc, query)
		}
		hits[n] = h
	}
	return hits, rows.Err()
}

// Snippet window: runes before the match and in total.
const snippetBefore, snippetLen = 40, 120

// snippet returns about 120 characters of the description around the first match of query, as plain
// text: Markdown markers removed (unless that hides the match) and whitespace collapsed.
func snippet(text, query string) string {
	query = strings.Join(strings.Fields(query), " ")
	if query == "" {
		return ""
	}
	for _, t := range []string{markdownText(text), text} {
		t = strings.Join(strings.Fields(t), " ")
		folded := textx.Fold(t) // same runes as t, so rune positions carry over
		at := textx.WordIndex(folded, textx.Fold(query))
		if at < 0 {
			continue
		}
		r := []rune(t)
		from := max(0, utf8.RuneCountInString(folded[:at])-snippetBefore) // same rune count as t[:at]
		to := min(len(r), from+snippetLen)
		out := string(r[from:to])
		if from > 0 {
			out = "…" + out
		}
		if to < len(r) {
			out += "…"
		}
		return out
	}
	return ""
}

// Markdown markers that markdownText removes (the issue panel renders them; a one-line snippet can't).
var (
	mdFence   = regexp.MustCompile("(?m)^ {0,3}(```|~~~).*$")                                        // fence lines; the code itself stays
	mdRule    = regexp.MustCompile(`(?m)^ {0,3}(-{3,}|\*{3,}|_{3,})\s*$`)                            // horizontal rules
	mdBlock   = regexp.MustCompile(`(?m)^\s*(#{1,6}\s+|(>\s?)+|[-*+]\s+(\[[ xX]\]\s+)?|\d+[.)]\s+)`) // headings, quotes, lists, tasks
	mdImage   = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	mdLink    = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	mdStrong  = regexp.MustCompile(`\*\*([^*\n]+)\*\*|__([^_\n]+)__|~~([^~\n]+)~~`)
	mdEmph    = regexp.MustCompile(`(^|[^\w*])\*([^*\s][^*\n]*?)\*|(^|\W)_([^_\s][^_\n]*?)_(\W|$)`)
	mdBackTik = regexp.MustCompile("`+")
)

// markdownText strips common Markdown syntax: heading, quote and list markers, emphasis, inline code
// ticks, fences and rules; links and images keep their text.
func markdownText(s string) string {
	s = mdFence.ReplaceAllString(s, "")
	s = mdRule.ReplaceAllString(s, "")
	s = mdBlock.ReplaceAllString(s, "")
	s = mdImage.ReplaceAllString(s, "$1")
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdStrong.ReplaceAllString(s, "$1$2$3")
	s = mdEmph.ReplaceAllString(s, "${1}${2}${3}${4}${5}")
	return mdBackTik.ReplaceAllString(s, "")
}
