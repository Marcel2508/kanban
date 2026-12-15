package issues

import (
	"database/sql"
	"errors"
	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"net/http"
	"strconv"
	"strings"
)

// Issue links: blocks / duplicates / relates, also between issues of different projects.
//
// A link is stored once, directed source → target:
//   blocks      source blocks target         (target is "blocked by" source)
//   duplicates  source duplicates target     (target "has duplicate" source)
//   relates     symmetric
//
// The activity log records the link from each side's point of view, using the
// field names blocks|blocked_by|duplicates|duplicated_by|relates.
//
// Across projects (see docs/links.md):
//   - creating needs edit rights on the issue linked from and read access to the other one;
//   - a reader who cannot see the other end gets only its key and whether it is done (Hidden; so a
//     blocked issue still shows as blocked), no title, status or project name;
//   - removing needs edit rights in one of the two projects.

var linkTypes = map[string]bool{"blocks": true, "duplicates": true, "relates": true}

// inverseLinkField is the activity field shown on the target side.
var inverseLinkField = domain.InverseLinkType

// normalizeLinkType maps UI/agent spellings to (stored type, swap source/target).
func normalizeLinkType(t, direction string) (string, bool, error) {
	t = strings.ToLower(strings.TrimSpace(t))
	swap := strings.EqualFold(strings.TrimSpace(direction), "incoming")
	switch t {
	case "blocked_by", "is_blocked_by":
		t, swap = "blocks", !swap
	case "duplicated_by", "has_duplicate":
		t, swap = "duplicates", !swap
	}
	if !linkTypes[t] {
		return "", false, httpx.BadRequest("type must be blocks, blocked_by, duplicates, duplicated_by or relates")
	}
	if t == "relates" {
		swap = false
	}
	return t, swap, nil
}

// canUnlink tells whether a user with these roles in the two projects of a link may remove it.
func canUnlink(srcRole, dstRole string) bool {
	return access.CanEdit(srcRole) || access.CanEdit(dstRole)
}

// linksForProject lists the links touching issues of project pid; the end in another project comes
// as Foreign, hidden (key and done only, id 0) when u cannot see that project.
func (svc *Service) linksForProject(u *domain.User, pid int64) ([]domain.IssueLink, error) {
	type row struct {
		l              domain.IssueLink
		srcPID, dstPID int64
	}
	// two indexed lookups (by source, by target) instead of one OR over the whole table
	rows, err := svc.DB.Query(`SELECT l.id, l.type, l.source_id, l.target_id,
			sp.key || '-' || s.number, tp.key || '-' || t.number, l.created_at, s.project_id, t.project_id
		FROM issue_links l
		JOIN issues s ON s.id = l.source_id JOIN projects sp ON sp.id = s.project_id
		JOIN issues t ON t.id = l.target_id JOIN projects tp ON tp.id = t.project_id
		WHERE l.id IN (
			SELECT l2.id FROM issue_links l2 JOIN issues i ON i.id = l2.source_id WHERE i.project_id = ?
			UNION
			SELECT l2.id FROM issue_links l2 JOIN issues i ON i.id = l2.target_id WHERE i.project_id = ?)
		ORDER BY l.id`, pid, pid)
	if err != nil {
		return nil, err
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.l.ID, &r.l.Type, &r.l.SourceID, &r.l.TargetID, &r.l.SourceKey, &r.l.TargetKey, &r.l.CreatedAt, &r.srcPID, &r.dstPID); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var foreign []int64
	for _, r := range all {
		if id, _, _ := otherEnd(r.l, r.srcPID, r.dstPID, pid); id != 0 {
			foreign = append(foreign, id)
		}
	}
	info, err := linkedIssues(svc.DB, foreign)
	if err != nil {
		return nil, err
	}
	visible := svc.projectVisibility(u)
	out := make([]domain.IssueLink, len(all))
	for n, r := range all {
		out[n] = r.l
		id, otherPID, key := otherEnd(r.l, r.srcPID, r.dstPID, pid)
		if id == 0 {
			continue
		}
		ok, err := visible(otherPID)
		if err != nil {
			return nil, err
		}
		if ok && info[id] != nil {
			out[n].Foreign = info[id]
			continue
		}
		// not visible (or vanished meanwhile): key and done only, never the id
		hidden := &domain.LinkedIssue{Hidden: true, Key: key}
		if info[id] != nil {
			hidden.Done = info[id].Done
		}
		out[n].Foreign = hidden
		if id == r.l.SourceID {
			out[n].SourceID = 0
		} else {
			out[n].TargetID = 0
		}
	}
	return out, nil
}

// otherEnd is the link's end outside project pid (id, project, key); id 0 when both ends are in it.
func otherEnd(l domain.IssueLink, srcPID, dstPID, pid int64) (int64, int64, string) {
	switch {
	case srcPID != pid:
		return l.SourceID, srcPID, l.SourceKey
	case dstPID != pid:
		return l.TargetID, dstPID, l.TargetKey
	}
	return 0, 0, ""
}

// projectVisibility answers "may u read project id?", asking the Authorizer once per project.
func (svc *Service) projectVisibility(u *domain.User) func(pid int64) (bool, error) {
	seen := map[int64]bool{}
	return func(pid int64) (bool, error) {
		if v, ok := seen[pid]; ok {
			return v, nil
		}
		role, err := svc.Auth.Role(u, pid)
		if err != nil {
			return false, err
		}
		seen[pid] = role != ""
		return role != "", nil
	}
}

// linkedIssues loads what the reader of a link needs to know about issues of another project.
func linkedIssues(q store.Querier, ids []int64) (map[int64]*domain.LinkedIssue, error) {
	out := map[int64]*domain.LinkedIssue{}
	if len(ids) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for n, id := range ids {
		args[n] = id
	}
	// An issue of a closed sprint counts as done, as on its own board (it is no longer in play).
	rows, err := q.Query(`SELECT i.id, p.key || '-' || i.number, p.key, p.name, i.title, l.name,
			l.is_done OR COALESCE(sp.state = 'closed', 0),
			l.id = (SELECT f.id FROM lanes f WHERE f.project_id = i.project_id ORDER BY f.position, f.id LIMIT 1)
		FROM issues i JOIN projects p ON p.id = i.project_id JOIN lanes l ON l.id = i.lane_id
		LEFT JOIN sprints sp ON sp.id = i.sprint_id
		WHERE i.id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var li domain.LinkedIssue
		var first bool
		if err := rows.Scan(&li.ID, &li.Key, &li.ProjectKey, &li.ProjectName, &li.Title, &li.Status, &li.Done, &first); err != nil {
			return nil, err
		}
		li.StatusTone = statusTone(li.Done, first)
		out[li.ID] = &li
	}
	return out, rows.Err()
}

// linkedProjectsSQL lists the other projects holding issues linked to issue ?1 (of project ?2).
const linkedProjectsSQL = `SELECT o.project_id FROM issue_links l JOIN issues o ON o.id = l.target_id WHERE l.source_id = ?1 AND o.project_id != ?2
	UNION SELECT o.project_id FROM issue_links l JOIN issues o ON o.id = l.source_id WHERE l.target_id = ?1 AND o.project_id != ?2`

// LinkedProjects returns the ids of other projects with issues linked to the issue with this key, so
// a change of it can refresh their boards (blocked markers, linked titles and status).
func LinkedProjects(q store.Querier, key string) ([]int64, error) {
	m := issueKeyRe.FindStringSubmatch(key)
	if m == nil {
		return nil, nil
	}
	num, _ := strconv.ParseInt(m[2], 10, 64)
	var id, pid int64
	err := q.QueryRow(`SELECT i.id, i.project_id FROM issues i JOIN projects p ON p.id = i.project_id WHERE p.key = ? AND i.number = ?`,
		strings.ToUpper(m[1]), num).Scan(&id, &pid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return store.IDs(q, linkedProjectsSQL, id, pid)
}

// ListLinks serves GET /api/projects/{key}/links.
func (svc *Service) ListLinks(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	links, err := svc.linksForProject(u, p.ID)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, links)
	return nil
}

// CreateLink links two issues, also of different projects (blocks, duplicates, relates; "incoming" flips the direction).
func (svc *Service) CreateLink(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	var in struct {
		TargetKey string `json:"target_key"`
		Type      string `json:"type"`
		Direction string `json:"direction"` // "outgoing" (default) | "incoming"
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	typ, swap, err := normalizeLinkType(in.Type, in.Direction)
	if err != nil {
		return err
	}
	// The target must be visible to the user (ForUser checks read access), in any project.
	t, _, err := svc.ForUser(u, strings.TrimSpace(in.TargetKey))
	if err != nil {
		return httpx.BadRequest("target issue not found")
	}
	if t.ID == s.ID {
		return httpx.BadRequest("an issue cannot be linked to itself")
	}
	src, dst := s, t
	if swap {
		src, dst = t, s
	}

	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if exists, err := linkExists(tx, typ, src.ID, dst.ID); err != nil {
		return err
	} else if exists {
		return errLinkExists
	}
	now := store.Now()
	res, err := tx.Exec(`INSERT INTO issue_links (source_id, target_id, type, created_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		src.ID, dst.ID, typ, u.ID, now)
	if store.IsUniqueErr(err) {
		return errLinkExists
	}
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	if err := AddActivity(tx, src.ID, u.ID, "link_added", typ, "", dst.Key); err != nil {
		return err
	}
	if err := AddActivity(tx, dst.ID, u.ID, "link_added", inverseLinkField(typ), "", src.Key); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id IN (?, ?)`, now, src.ID, dst.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(src.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: src.Key, ActorID: u.ID})
	svc.Events.Publish(dst.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: dst.Key, ActorID: u.ID})
	out := domain.IssueLink{ID: id, Type: typ, SourceID: src.ID, TargetID: dst.ID, SourceKey: src.Key, TargetKey: dst.Key, CreatedAt: now}
	if t.ProjectID != s.ProjectID {
		info, err := linkedIssues(svc.DB, []int64{t.ID})
		if err != nil {
			return err
		}
		out.Foreign = info[t.ID]
	}
	httpx.WriteJSON(w, 201, out)
	return nil
}

var errLinkExists = httpx.NewError(409, "link_exists", "these issues are already linked this way")

// linkExists tells whether src and dst are already linked with typ (relates either way round).
func linkExists(q store.Querier, typ string, srcID, dstID int64) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM issue_links WHERE type = ?
		AND ((source_id = ? AND target_id = ?) OR (type = 'relates' AND source_id = ? AND target_id = ?))`,
		typ, srcID, dstID, dstID, srcID).Scan(&n)
	return n > 0, err
}

// storedLink reads link id again inside tx: its type, source and creation time, or 404 when it is gone
// or no longer joins the two issues linkEnds found (link ids are reused after the highest is deleted).
func storedLink(tx store.Querier, id int64, ends [2]*domain.IssueSummary) (typ string, sourceID int64, createdAt string, err error) {
	var targetID int64
	err = tx.QueryRow(`SELECT type, source_id, target_id, created_at FROM issue_links WHERE id = ?`, id).
		Scan(&typ, &sourceID, &targetID, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, "", httpx.ErrNotFound
	}
	if err != nil {
		return "", 0, "", err
	}
	a, b := ends[0].ID, ends[1].ID
	if !(sourceID == a && targetID == b) && !(sourceID == b && targetID == a) {
		return "", 0, "", httpx.ErrNotFound
	}
	return typ, sourceID, createdAt, nil
}

// linkEnds loads a link (its stored type and its two issues, source first) and u's role in their
// projects: 404 when u sees neither project, 403 when u may edit neither (removing or changing a link
// needs edit rights in one of them).
func (svc *Service) linkEnds(u *domain.User, id int64) (string, [2]*domain.IssueSummary, [2]string, error) {
	var typ string
	var ids [2]int64
	var ends [2]*domain.IssueSummary
	var roles [2]string
	err := svc.DB.QueryRow(`SELECT type, source_id, target_id FROM issue_links WHERE id = ?`, id).Scan(&typ, &ids[0], &ids[1])
	if errors.Is(err, sql.ErrNoRows) {
		return "", ends, roles, httpx.ErrNotFound
	}
	if err != nil {
		return "", ends, roles, err
	}
	for n, issueID := range ids {
		if ends[n], err = IssueByID(svc.DB, issueID); err != nil {
			return "", ends, roles, err
		}
		if roles[n], err = svc.Auth.Role(u, ends[n].ProjectID); err != nil {
			return "", ends, roles, err
		}
	}
	if roles[0] == "" && roles[1] == "" {
		return "", ends, roles, httpx.ErrNotFound
	}
	if !canUnlink(roles[0], roles[1]) {
		return "", ends, roles, httpx.ErrForbidden
	}
	return typ, ends, roles, nil
}

// UpdateLink serves PATCH /api/links/{id}: changes a link's type, seen from one of its issues
// ({"issue_key": "WEB-1", "type": "blocked_by"} turns it into "WEB-1 is blocked by the other end").
// The same rights as creating it from that issue: edit that issue, read the other one. The history of
// both issues gets one entry each (link_changed: field = the new type, old_value = the old one, both
// from that issue's side; new_value = the other issue).
func (svc *Service) UpdateLink(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	_, ends, roles, err := svc.linkEnds(u, id)
	if err != nil {
		return err
	}
	var in struct {
		IssueKey string `json:"issue_key"`
		Type     string `json:"type"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	// From the side of issue_key: edit it, read the other end (a link to an issue the user cannot see
	// stays as it is).
	n := -1
	for i, e := range ends {
		if strings.EqualFold(e.Key, strings.TrimSpace(in.IssueKey)) {
			n = i
		}
	}
	if n < 0 {
		return httpx.BadRequest("issue_key must be one of the link's issues")
	}
	s, o := ends[n], ends[1-n]
	if !access.CanEdit(roles[n]) || roles[1-n] == "" {
		return httpx.ErrForbidden
	}
	typ, swap, err := normalizeLinkType(in.Type, "")
	if err != nil {
		return err
	}
	src, dst := s, o
	if swap {
		src, dst = o, s
	}
	// The types as each issue sees them (blocks / blocked_by …), before and after.
	seen := func(stored string, sourceID, issueID int64) string {
		if issueID == sourceID {
			return stored
		}
		return inverseLinkField(stored)
	}

	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Its type and direction may have changed meanwhile.
	oldType, oldSrcID, createdAt, err := storedLink(tx, id, ends)
	if err != nil {
		return err
	}
	link := domain.IssueLink{ID: id, Type: typ, SourceID: src.ID, TargetID: dst.ID, SourceKey: src.Key, TargetKey: dst.Key, CreatedAt: createdAt}
	if o.ProjectID != s.ProjectID {
		info, err := linkedIssues(tx, []int64{o.ID})
		if err != nil {
			return err
		}
		link.Foreign = info[o.ID]
	}
	if typ == oldType && (src.ID == oldSrcID || typ == "relates") {
		if typ == "relates" && src.ID != oldSrcID { // stays as stored: relates has no direction
			link.SourceID, link.TargetID, link.SourceKey, link.TargetKey = dst.ID, src.ID, dst.Key, src.Key
		}
		httpx.WriteJSON(w, 200, link)
		return nil
	}
	if exists, err := linkExists(tx, typ, src.ID, dst.ID); err != nil {
		return err
	} else if exists {
		return errLinkExists
	}
	if _, err = tx.Exec(`UPDATE issue_links SET type = ?, source_id = ?, target_id = ? WHERE id = ?`, typ, src.ID, dst.ID, id); err != nil {
		return err
	}
	for _, side := range []struct {
		issue, other *domain.IssueSummary
	}{{s, o}, {o, s}} {
		issueID := side.issue.ID
		if err := AddActivity(tx, issueID, u.ID, "link_changed", seen(typ, src.ID, issueID), seen(oldType, oldSrcID, issueID), side.other.Key); err != nil {
			return err
		}
	}
	now := store.Now()
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id IN (?, ?)`, now, s.ID, o.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
	svc.Events.Publish(o.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: o.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 200, link)
	return nil
}

// DeleteLink removes a link.
func (svc *Service) DeleteLink(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	_, ends, _, err := svc.linkEnds(u, id)
	if err != nil {
		return err
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Its type and direction may have changed meanwhile.
	typ, srcID, _, err := storedLink(tx, id, ends)
	if err != nil {
		return err
	}
	src, dst := ends[0], ends[1]
	if srcID != src.ID {
		src, dst = dst, src
	}
	if _, err := tx.Exec(`DELETE FROM issue_links WHERE id = ?`, id); err != nil {
		return err
	}
	if err := AddActivity(tx, src.ID, u.ID, "link_removed", typ, dst.Key, ""); err != nil {
		return err
	}
	if err := AddActivity(tx, dst.ID, u.ID, "link_removed", inverseLinkField(typ), src.Key, ""); err != nil {
		return err
	}
	now := store.Now()
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id IN (?, ?)`, now, src.ID, dst.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	svc.Events.Publish(src.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: src.Key, ActorID: u.ID})
	svc.Events.Publish(dst.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: dst.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
	return nil
}
