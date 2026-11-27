package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

// Issue links: blocks / duplicates / relates (same project only).
//
// A link is stored once, directed source → target:
//   blocks      source blocks target         (target is "blocked by" source)
//   duplicates  source duplicates target     (target "has duplicate" source)
//   relates     symmetric
//
// The activity log records the link from each side's point of view, using the
// field names blocks|blocked_by|duplicates|duplicated_by|relates.

type IssueLink struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	SourceID  int64  `json:"source_id"`
	TargetID  int64  `json:"target_id"`
	SourceKey string `json:"source_key"`
	TargetKey string `json:"target_key"`
	CreatedAt string `json:"created_at"`
}

var linkTypes = map[string]bool{"blocks": true, "duplicates": true, "relates": true}

// inverseLinkField is the activity field shown on the target side.
func inverseLinkField(t string) string {
	switch t {
	case "blocks":
		return "blocked_by"
	case "duplicates":
		return "duplicated_by"
	}
	return t
}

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
		return "", false, badRequest("type must be blocks, blocked_by, duplicates, duplicated_by or relates")
	}
	if t == "relates" {
		swap = false
	}
	return t, swap, nil
}

func (a *App) linksForProject(pid int64) ([]IssueLink, error) {
	rows, err := a.db.Query(`SELECT l.id, l.type, l.source_id, l.target_id,
			p.key || '-' || s.number, p.key || '-' || t.number, l.created_at
		FROM issue_links l
		JOIN issues s ON s.id = l.source_id
		JOIN issues t ON t.id = l.target_id
		JOIN projects p ON p.id = s.project_id
		WHERE s.project_id = ? AND t.project_id = ?
		ORDER BY l.id`, pid, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IssueLink{}
	for rows.Next() {
		var l IssueLink
		if err := rows.Scan(&l.ID, &l.Type, &l.SourceID, &l.TargetID, &l.SourceKey, &l.TargetKey, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (a *App) listProjectLinks(w http.ResponseWriter, r *http.Request, u *User) error {
	p, err := a.projectForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	links, err := a.linksForProject(p.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, links)
	return nil
}

func (a *App) createLink(w http.ResponseWriter, r *http.Request, u *User) error {
	s, role, err := a.issueForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canEdit(role) {
		return errForbidden
	}
	var in struct {
		TargetKey string `json:"target_key"`
		Type      string `json:"type"`
		Direction string `json:"direction"` // "outgoing" (default) | "incoming"
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	typ, swap, err := normalizeLinkType(in.Type, in.Direction)
	if err != nil {
		return err
	}
	// The target must be visible to the user and live in the same project.
	t, _, err := a.issueForUser(u, strings.TrimSpace(in.TargetKey))
	if err != nil || t.ProjectID != s.ProjectID {
		return badRequest("target issue must be an issue of the same project")
	}
	if t.ID == s.ID {
		return badRequest("an issue cannot be linked to itself")
	}
	src, dst := s, t
	if swap {
		src, dst = t, s
	}

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	q := `SELECT COUNT(*) FROM issue_links WHERE type = ? AND ((source_id = ? AND target_id = ?)`
	if typ == "relates" {
		q += ` OR (source_id = ? AND target_id = ?)`
	}
	q += `)`
	args := []any{typ, src.ID, dst.ID}
	if typ == "relates" {
		args = append(args, dst.ID, src.ID)
	}
	if err := tx.QueryRow(q, args...).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return errStatus(409, "link_exists", "these issues are already linked this way")
	}
	now := nowStr()
	res, err := tx.Exec(`INSERT INTO issue_links (source_id, target_id, type, created_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		src.ID, dst.ID, typ, u.ID, now)
	if isUniqueErr(err) {
		return errStatus(409, "link_exists", "these issues are already linked this way")
	}
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	if err := addActivity(tx, src.ID, u.ID, "link_added", typ, "", dst.Key); err != nil {
		return err
	}
	if err := addActivity(tx, dst.ID, u.ID, "link_added", inverseLinkField(typ), "", src.Key); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id IN (?, ?)`, now, src.ID, dst.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.hub.publish(s.ProjectID, Event{Type: "issue", IssueKey: src.Key, ActorID: u.ID})
	a.hub.publish(s.ProjectID, Event{Type: "issue", IssueKey: dst.Key, ActorID: u.ID})
	writeJSON(w, 201, IssueLink{ID: id, Type: typ, SourceID: src.ID, TargetID: dst.ID, SourceKey: src.Key, TargetKey: dst.Key, CreatedAt: now})
	return nil
}

func (a *App) deleteLink(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	var typ string
	var srcID, dstID int64
	err = a.db.QueryRow(`SELECT type, source_id, target_id FROM issue_links WHERE id = ?`, id).Scan(&typ, &srcID, &dstID)
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	src, err := a.issueByID(a.db, srcID)
	if err != nil {
		return err
	}
	dst, err := a.issueByID(a.db, dstID)
	if err != nil {
		return err
	}
	role, err := a.roleForProjectID(u, src.ProjectID)
	if err != nil {
		return err
	}
	if role == "" {
		return errNotFound
	}
	if !canEdit(role) {
		return errForbidden
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM issue_links WHERE id = ?`, id); err != nil {
		return err
	}
	if err := addActivity(tx, src.ID, u.ID, "link_removed", typ, dst.Key, ""); err != nil {
		return err
	}
	if err := addActivity(tx, dst.ID, u.ID, "link_removed", inverseLinkField(typ), src.Key, ""); err != nil {
		return err
	}
	now := nowStr()
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id IN (?, ?)`, now, src.ID, dst.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.hub.publish(src.ProjectID, Event{Type: "issue", IssueKey: src.Key, ActorID: u.ID})
	a.hub.publish(src.ProjectID, Event{Type: "issue", IssueKey: dst.Key, ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}
