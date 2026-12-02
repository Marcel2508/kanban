package writer

// JSON export: writes a project in the generic exchange format (= importer.Bundle as JSON,
// read back by internal/importer/jsonfile).
//
//	kanban export json --project WEB --out web.json --with-attachments web-files
//	kanban import json --file web.json
//
// This is also the path for scripts: convert anything (Trello, GitHub Issues, CSV …) into this
// format and import it. See docs/import.md for the schema.

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"kanban/internal/domain"
	"kanban/internal/importer"
	"kanban/internal/planning"
	"kanban/internal/projects"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Export builds a bundle from a project. attDir (optional) receives copies of the
// attachment files; their paths in the JSON are relative to jsonDir.
func (svc *Writer) Export(projectKey, attDir, jsonDir string) (*importer.Bundle, error) {
	var p domain.Project
	err := svc.DB.QueryRow(`SELECT id, key, name, description, use_sprints, estimation FROM projects WHERE key = ?`, strings.ToUpper(projectKey)).
		Scan(&p.ID, &p.Key, &p.Name, &p.Description, &p.UseSprints, &p.Estimation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("project %s not found", strings.ToUpper(projectKey))
	}
	if err != nil {
		return nil, err
	}
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	b := &importer.Bundle{
		Source: "kanban", SourceURL: svc.Site.AppURL(),
		Project:  importer.Project{ExternalID: id(p.ID), Key: p.Key, Name: p.Name, Description: p.Description, UseSprints: p.UseSprints, Estimation: p.Estimation},
		Users:    []importer.User{},
		Statuses: []importer.Status{}, Sprints: []importer.Sprint{}, Versions: []importer.Version{}, Issues: []importer.Issue{}, Links: []importer.Link{},
	}

	lanes, err := projects.LanesFor(svc.DB, p.ID)
	if err != nil {
		return nil, err
	}
	for i, l := range lanes {
		b.Statuses = append(b.Statuses, importer.Status{ExternalID: id(l.ID), Name: l.Name, IsDone: l.IsDone, Position: i})
	}

	rows, err := svc.DB.Query(`SELECT id, name, goal, state, COALESCE(start_date, ''), COALESCE(end_date, ''), COALESCE(closed_at, '') FROM sprints WHERE project_id = ? ORDER BY id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s importer.Sprint
		var sid int64
		if err := rows.Scan(&sid, &s.Name, &s.Goal, &s.State, &s.StartDate, &s.EndDate, &s.ClosedAt); err != nil {
			rows.Close()
			return nil, err
		}
		s.ExternalID = id(sid)
		b.Sprints = append(b.Sprints, s)
	}
	rows.Close()

	rows, err = svc.DB.Query(`SELECT id, name, description, COALESCE(release_date, ''), released FROM versions WHERE project_id = ? ORDER BY id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v importer.Version
		var vid int64
		if err := rows.Scan(&vid, &v.Name, &v.Description, &v.ReleaseDate, &v.Released); err != nil {
			rows.Close()
			return nil, err
		}
		v.ExternalID = id(vid)
		b.Versions = append(b.Versions, v)
	}
	rows.Close()

	labels, err := planning.LabelsFor(svc.DB, p.ID)
	if err != nil {
		return nil, err
	}
	for _, l := range labels {
		b.Labels = append(b.Labels, importer.Label{Name: l.Name, Color: l.Color})
	}
	types, err := planning.TypesFor(svc.DB, p.ID)
	if err != nil {
		return nil, err
	}
	for _, t := range types {
		b.IssueTypes = append(b.IssueTypes, importer.IssueType{Name: t.Name, Icon: t.Icon, Color: t.Color, IsDefault: t.IsDefault, IsEpic: t.IsEpic})
	}

	users := map[int64]bool{}
	ref := func(n sql.NullInt64) string {
		if !n.Valid {
			return ""
		}
		users[n.Int64] = true
		return id(n.Int64)
	}
	issueIdx := map[int64]int{}
	rows, err = svc.DB.Query(`SELECT id, number, title, description, lane_id, sprint_id, parent_id, priority, assignee_id, reporter_id, created_at, updated_at, estimate, version_id,
		COALESCE((SELECT t.name FROM issue_types t WHERE t.id = issues.type_id), ''), epic_id, COALESCE(start_date, ''), COALESCE(target_date, '')
		FROM issues WHERE project_id = ? ORDER BY rank, id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var is importer.Issue
		var iid, lane int64
		var sprint, parent, assignee, reporter, version, epic sql.NullInt64
		var est sql.NullFloat64
		if err := rows.Scan(&iid, &is.Number, &is.Title, &is.Description, &lane, &sprint, &parent, &is.Priority, &assignee, &reporter, &is.CreatedAt, &is.UpdatedAt, &est, &version, &is.Type,
			&epic, &is.StartDate, &is.TargetDate); err != nil {
			rows.Close()
			return nil, err
		}
		is.ExternalID = id(iid)
		is.Key = p.Key + "-" + strconv.FormatInt(is.Number, 10)
		is.StatusID = id(lane)
		if sprint.Valid {
			is.SprintID = id(sprint.Int64)
		}
		if parent.Valid {
			is.ParentID = id(parent.Int64)
		}
		if epic.Valid {
			is.EpicID = id(epic.Int64)
		}
		if version.Valid {
			is.VersionID = id(version.Int64)
		}
		is.AssigneeID, is.ReporterID = ref(assignee), ref(reporter)
		if est.Valid {
			e := est.Float64
			is.Estimate = &e
		}
		is.Rank = len(b.Issues)
		is.Comments, is.Attachments, is.Labels = []importer.Comment{}, []importer.Attachment{}, []string{}
		issueIdx[iid] = len(b.Issues)
		b.Issues = append(b.Issues, is)
	}
	rows.Close()

	// issue labels in one query (not one per issue while the issue rows are still open)
	rows, err = svc.DB.Query(`SELECT il.issue_id, l.name FROM issue_labels il JOIN labels l ON l.id = il.label_id
		WHERE l.project_id = ? ORDER BY l.name COLLATE NOCASE, l.id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var iid int64
		var name string
		if err := rows.Scan(&iid, &name); err != nil {
			rows.Close()
			return nil, err
		}
		if k, ok := issueIdx[iid]; ok {
			b.Issues[k].Labels = append(b.Issues[k].Labels, name)
		}
	}
	rows.Close()

	rows, err = svc.DB.Query(`SELECT c.id, c.issue_id, c.user_id, COALESCE(u.name, ''), c.body, c.created_at, c.updated_at
		FROM comments c JOIN issues i ON i.id = c.issue_id LEFT JOIN users u ON u.id = c.user_id WHERE i.project_id = ? ORDER BY c.created_at, c.id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c importer.Comment
		var cid, iid int64
		var uid sql.NullInt64
		if err := rows.Scan(&cid, &iid, &uid, &c.AuthorName, &c.Body, &c.CreatedAt, &c.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		c.ExternalID, c.AuthorID = id(cid), ref(uid)
		if k, ok := issueIdx[iid]; ok {
			b.Issues[k].Comments = append(b.Issues[k].Comments, c)
		}
	}
	rows.Close()

	if attDir != "" {
		if err := os.MkdirAll(attDir, 0o755); err != nil {
			return nil, err
		}
	}
	rows, err = svc.DB.Query(`SELECT a.id, a.issue_id, a.user_id, a.filename, a.mime, a.size, a.stored_name, a.created_at
		FROM attachments a JOIN issues i ON i.id = a.issue_id WHERE i.project_id = ? ORDER BY a.id`, p.ID)
	if err != nil {
		return nil, err
	}
	type pending struct {
		at     importer.Attachment
		issue  int
		stored string
	}
	var atts []pending
	for rows.Next() {
		var at importer.Attachment
		var aid, iid int64
		var uid sql.NullInt64
		var stored string
		if err := rows.Scan(&aid, &iid, &uid, &at.Filename, &at.Mime, &at.Size, &stored, &at.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		at.ExternalID, at.AuthorID = id(aid), ref(uid)
		if k, ok := issueIdx[iid]; ok {
			atts = append(atts, pending{at, k, stored})
		}
	}
	rows.Close()
	for _, pa := range atts {
		at := pa.at
		if attDir != "" {
			dst := filepath.Join(attDir, at.ExternalID+"_"+sanitizeFilename(at.Filename))
			if err := svc.copyAttachment(pa.stored, dst); err != nil {
				return nil, fmt.Errorf("copy attachment %s: %w", at.Filename, err)
			}
			rel, err := filepath.Rel(jsonDir, dst)
			if err != nil {
				rel = dst
			}
			at.Path = filepath.ToSlash(rel)
		}
		b.Issues[pa.issue].Attachments = append(b.Issues[pa.issue].Attachments, at)
	}

	// links to issues of other projects stay out: the file holds one project
	rows, err = svc.DB.Query(`SELECT l.type, l.source_id, l.target_id FROM issue_links l
		JOIN issues i ON i.id = l.source_id JOIN issues t ON t.id = l.target_id
		WHERE i.project_id = ? AND t.project_id = i.project_id ORDER BY l.id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l importer.Link
		var src, tgt int64
		if err := rows.Scan(&l.Type, &src, &tgt); err != nil {
			rows.Close()
			return nil, err
		}
		l.SourceID, l.TargetID = id(src), id(tgt)
		b.Links = append(b.Links, l)
	}
	rows.Close()

	// members are exported too, so their accounts can be matched on import
	rows, err = svc.DB.Query(`SELECT user_id FROM project_members WHERE project_id = ?`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid int64
		if err := rows.Scan(&uid); err != nil {
			rows.Close()
			return nil, err
		}
		users[uid] = true
	}
	rows.Close()
	urows, err := svc.DB.Query(`SELECT id, name, email, username, is_active FROM users WHERE deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer urows.Close()
	for urows.Next() {
		var u importer.User
		var uid int64
		if err := urows.Scan(&uid, &u.Name, &u.Email, &u.Username, &u.Active); err != nil {
			return nil, err
		}
		if users[uid] {
			u.ExternalID = id(uid)
			b.Users = append(b.Users, u)
		}
	}
	return b, urows.Err()
}

// copyAttachment copies a stored attachment to a file.
func (svc *Writer) copyAttachment(stored, dst string) error {
	in, err := svc.Attachments.Open(stored)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
