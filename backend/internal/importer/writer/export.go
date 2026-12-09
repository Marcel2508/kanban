package writer

// JSON export: writes a project in the generic exchange format (= importer.Bundle as JSON,
// read back by internal/importer/jsonfile).
//
//	kanban export json --project WEB --out web.json --with-attachments web-files
//	kanban import json --file web.json
//
// ExportZip packs the same into one file (project.json + attachments/), the format of the export
// and import in the web UI.
//
// This is also the path for scripts: convert anything (Trello, GitHub Issues, CSV …) into this
// format and import it. See docs/import.md for the schema.

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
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
	if attDir == "" {
		return svc.export(projectKey, nil)
	}
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		return nil, err
	}
	return svc.export(projectKey, func(at *importer.Attachment, stored string) error {
		dst := filepath.Join(attDir, at.ExternalID+"_"+sanitizeFilename(at.Filename))
		if err := svc.copyAttachment(stored, dst); err != nil {
			return fmt.Errorf("copy attachment %s: %w", at.Filename, err)
		}
		rel, err := filepath.Rel(jsonDir, dst)
		if err != nil {
			rel = dst
		}
		at.Path = filepath.ToSlash(rel)
		return nil
	})
}

// ExportZip writes a project as one ZIP file: the bundle as project.json (importer.ArchiveBundle) and
// the attachment files under attachments/. `kanban import json` and the web import read it back.
func (svc *Writer) ExportZip(w io.Writer, projectKey string) error {
	a, err := svc.PrepareArchive(projectKey)
	if err != nil {
		return err
	}
	return a.Write(w)
}

// Archive is a project export ready to be written as ZIP (see PrepareArchive).
type Archive struct {
	svc    *Writer
	bundle *importer.Bundle
	files  []archiveFile
}

type archiveFile struct{ path, stored string }

// PrepareArchive reads the project (everything that can fail on the database side), so that the
// web export can still answer with an error before the download starts.
func (svc *Writer) PrepareArchive(projectKey string) (*Archive, error) {
	a := &Archive{svc: svc}
	b, err := svc.export(projectKey, func(at *importer.Attachment, stored string) error {
		at.Path = "attachments/" + at.ExternalID + "_" + sanitizeFilename(at.Filename)
		a.files = append(a.files, archiveFile{at.Path, stored})
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.bundle = b
	return a, nil
}

// Key is the exported project's key.
func (a *Archive) Key() string { return a.bundle.Project.Key }

// Write streams the ZIP: the attachment files first (stored as they are: mostly compressed already),
// then project.json. An attachment whose file is missing in the store keeps its entry without file.
func (a *Archive) Write(w io.Writer) error {
	now := a.svc.now()
	zw := zip.NewWriter(w)
	missing := map[string]bool{}
	for _, f := range a.files {
		in, err := a.svc.Attachments.Open(f.stored)
		if err != nil {
			missing[f.path] = true
			continue
		}
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: f.path, Method: zip.Store, Modified: now})
		if err == nil {
			_, err = io.Copy(fw, in)
		}
		in.Close()
		if err != nil {
			return err
		}
	}
	for i := range a.bundle.Issues {
		for j := range a.bundle.Issues[i].Attachments {
			if at := &a.bundle.Issues[i].Attachments[j]; missing[at.Path] {
				at.Path = ""
			}
		}
	}
	jw, err := zw.CreateHeader(&zip.FileHeader{Name: importer.ArchiveBundle, Method: zip.Deflate, Modified: now})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(jw)
	enc.SetIndent("", "  ")
	if err := enc.Encode(a.bundle); err != nil {
		return err
	}
	return zw.Close()
}

// export builds the bundle; place (optional) puts each attachment file somewhere and sets its Path.
func (svc *Writer) export(projectKey string, place func(at *importer.Attachment, stored string) error) (*importer.Bundle, error) {
	var p domain.Project
	err := svc.DB.QueryRow(`SELECT id, key, name, description, use_sprints, estimation, is_support FROM projects WHERE key = ?`, strings.ToUpper(projectKey)).
		Scan(&p.ID, &p.Key, &p.Name, &p.Description, &p.UseSprints, &p.Estimation, &p.IsSupport)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("project %s not found", strings.ToUpper(projectKey))
	}
	if err != nil {
		return nil, err
	}
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	b := &importer.Bundle{
		Source: "kanban", SourceURL: svc.Site.AppURL(), SourceID: svc.Site.InstanceID(),
		Project:  importer.Project{ExternalID: id(p.ID), Key: p.Key, Name: p.Name, Description: p.Description, UseSprints: p.UseSprints, Estimation: p.Estimation, IsSupport: p.IsSupport},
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
		COALESCE((SELECT t.name FROM issue_types t WHERE t.id = issues.type_id), ''), epic_id, COALESCE(start_date, ''), COALESCE(target_date, ''),
		COALESCE((SELECT c.name FROM customers c WHERE c.id = issues.customer_id), ''), start_after_release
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
			&epic, &is.StartDate, &is.TargetDate, &is.Customer, &is.StartAfterRelease); err != nil {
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

	rows, err = svc.DB.Query(`SELECT c.id, c.issue_id, c.user_id, COALESCE(u.name, ''), c.body, c.created_at, c.updated_at, c.visibility = 'external',
		c.from_customer OR COALESCE(u.customer_id IS NOT NULL, 0)
		FROM comments c JOIN issues i ON i.id = c.issue_id LEFT JOIN users u ON u.id = c.user_id WHERE i.project_id = ? ORDER BY c.created_at, c.id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c importer.Comment
		var cid, iid int64
		var uid sql.NullInt64
		if err := rows.Scan(&cid, &iid, &uid, &c.AuthorName, &c.Body, &c.CreatedAt, &c.UpdatedAt, &c.External, &c.FromCustomer); err != nil {
			rows.Close()
			return nil, err
		}
		c.ExternalID, c.AuthorID = id(cid), ref(uid)
		if k, ok := issueIdx[iid]; ok {
			b.Issues[k].Comments = append(b.Issues[k].Comments, c)
		}
	}
	rows.Close()

	rows, err = svc.DB.Query(`SELECT a.id, a.issue_id, a.user_id, a.filename, a.mime, a.size, a.stored_name, a.created_at, a.external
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
		if err := rows.Scan(&aid, &iid, &uid, &at.Filename, &at.Mime, &at.Size, &stored, &at.CreatedAt, &at.External); err != nil {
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
		if place != nil {
			if err := place(&at, pa.stored); err != nil {
				return nil, err
			}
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
	roles := map[int64]string{}
	rows, err = svc.DB.Query(`SELECT user_id, role FROM project_members WHERE project_id = ?`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid int64
		var role string
		if err := rows.Scan(&uid, &role); err != nil {
			rows.Close()
			return nil, err
		}
		users[uid], roles[uid] = true, role
	}
	rows.Close()
	// Customer accounts are not exported: an import must never turn them into team accounts with
	// access to internal notes. Their comments keep the author's name.
	urows, err := svc.DB.Query(`SELECT id, name, email, username, is_active FROM users WHERE deleted_at IS NULL AND customer_id IS NULL ORDER BY id`)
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
			u.ExternalID, u.Role = id(uid), roles[uid]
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
