package main

// JSON import/export: the generic exchange format (= ImportBundle as JSON).
//
//	kanban export json --project WEB --out web.json --with-attachments web-files
//	kanban import json --file web.json
//
// This is also the path for scripts: convert anything (Trello, GitHub Issues, CSV …) into this
// format and import it. See docs/import.md for the schema.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func init() {
	registerImportSource(importSourceFactory{
		Name:  "json",
		Usage: "Kanban-JSON-Datei (Export einer anderen Instanz oder eigenes Skript)",
		Flags: func(fs *flag.FlagSet) func() (importSource, error) {
			file := fs.String("file", "", "JSON-Datei im Kanban-Importformat (Pflicht)")
			return func() (importSource, error) {
				if *file == "" {
					return nil, errors.New("--file ist Pflicht")
				}
				return &jsonImportSource{path: *file}, nil
			}
		},
	})
}

type jsonImportSource struct{ path string }

func (s *jsonImportSource) Fetch(_ context.Context, logf func(string, ...any)) (*ImportBundle, error) {
	return readBundleFile(s.path)
}

// readBundleFile decodes a bundle and resolves attachment paths relative to the JSON file.
func readBundleFile(path string) (*ImportBundle, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var b ImportBundle
	dec := json.NewDecoder(f)
	if err := dec.Decode(&b); err != nil {
		return nil, fmt.Errorf("%s: kein gültiges Importformat: %w", path, err)
	}
	if b.Source == "" {
		b.Source = "json"
	}
	base := filepath.Dir(path)
	for i := range b.Issues {
		for j := range b.Issues[i].Attachments {
			at := &b.Issues[i].Attachments[j]
			if at.Path != "" && !filepath.IsAbs(at.Path) {
				at.Path = filepath.Join(base, filepath.FromSlash(at.Path))
			}
		}
	}
	return &b, nil
}

// exportBundle builds an ImportBundle from a project. attDir (optional) receives copies of the
// attachment files; their paths in the JSON are relative to jsonDir.
func (a *App) exportBundle(projectKey, attDir, jsonDir string) (*ImportBundle, error) {
	var p Project
	err := a.db.QueryRow(`SELECT id, key, name, description, use_sprints, estimation FROM projects WHERE key = ?`, strings.ToUpper(projectKey)).
		Scan(&p.ID, &p.Key, &p.Name, &p.Description, &p.UseSprints, &p.Estimation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("Projekt %s nicht gefunden", strings.ToUpper(projectKey))
	}
	if err != nil {
		return nil, err
	}
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	b := &ImportBundle{
		Source: "kanban", SourceURL: a.appURL(),
		Project:  ImportProject{ExternalID: id(p.ID), Key: p.Key, Name: p.Name, Description: p.Description, UseSprints: p.UseSprints, Estimation: p.Estimation},
		Users:    []ImportUser{},
		Statuses: []ImportStatus{}, Sprints: []ImportSprint{}, Versions: []ImportVersion{}, Issues: []ImportIssue{}, Links: []ImportLink{},
	}

	lanes, err := a.lanesFor(a.db, p.ID)
	if err != nil {
		return nil, err
	}
	for i, l := range lanes {
		b.Statuses = append(b.Statuses, ImportStatus{ExternalID: id(l.ID), Name: l.Name, IsDone: l.IsDone, Position: i})
	}

	rows, err := a.db.Query(`SELECT id, name, goal, state, COALESCE(start_date, ''), COALESCE(end_date, ''), COALESCE(closed_at, '') FROM sprints WHERE project_id = ? ORDER BY id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s ImportSprint
		var sid int64
		if err := rows.Scan(&sid, &s.Name, &s.Goal, &s.State, &s.StartDate, &s.EndDate, &s.ClosedAt); err != nil {
			rows.Close()
			return nil, err
		}
		s.ExternalID = id(sid)
		b.Sprints = append(b.Sprints, s)
	}
	rows.Close()

	rows, err = a.db.Query(`SELECT id, name, description, COALESCE(release_date, ''), released FROM versions WHERE project_id = ? ORDER BY id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v ImportVersion
		var vid int64
		if err := rows.Scan(&vid, &v.Name, &v.Description, &v.ReleaseDate, &v.Released); err != nil {
			rows.Close()
			return nil, err
		}
		v.ExternalID = id(vid)
		b.Versions = append(b.Versions, v)
	}
	rows.Close()

	users := map[int64]bool{}
	ref := func(n sql.NullInt64) string {
		if !n.Valid {
			return ""
		}
		users[n.Int64] = true
		return id(n.Int64)
	}
	issueIdx := map[int64]int{}
	rows, err = a.db.Query(`SELECT id, number, title, description, lane_id, sprint_id, parent_id, priority, assignee_id, reporter_id, created_at, updated_at, estimate, version_id
		FROM issues WHERE project_id = ? ORDER BY rank, id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var is ImportIssue
		var iid, lane int64
		var sprint, parent, assignee, reporter, version sql.NullInt64
		var est sql.NullFloat64
		if err := rows.Scan(&iid, &is.Number, &is.Title, &is.Description, &lane, &sprint, &parent, &is.Priority, &assignee, &reporter, &is.CreatedAt, &is.UpdatedAt, &est, &version); err != nil {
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
		if version.Valid {
			is.VersionID = id(version.Int64)
		}
		is.AssigneeID, is.ReporterID = ref(assignee), ref(reporter)
		if est.Valid {
			e := est.Float64
			is.Estimate = &e
		}
		is.Rank = len(b.Issues)
		is.Comments, is.Attachments, is.Labels = []ImportComment{}, []ImportAttachment{}, []string{}
		issueIdx[iid] = len(b.Issues)
		b.Issues = append(b.Issues, is)
	}
	rows.Close()

	rows, err = a.db.Query(`SELECT c.id, c.issue_id, c.user_id, COALESCE(u.name, ''), c.body, c.created_at, c.updated_at
		FROM comments c JOIN issues i ON i.id = c.issue_id LEFT JOIN users u ON u.id = c.user_id WHERE i.project_id = ? ORDER BY c.created_at, c.id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c ImportComment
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
	rows, err = a.db.Query(`SELECT a.id, a.issue_id, a.user_id, a.filename, a.mime, a.size, a.stored_name, a.created_at
		FROM attachments a JOIN issues i ON i.id = a.issue_id WHERE i.project_id = ? ORDER BY a.id`, p.ID)
	if err != nil {
		return nil, err
	}
	type pending struct {
		at     ImportAttachment
		issue  int
		stored string
	}
	var atts []pending
	for rows.Next() {
		var at ImportAttachment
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
			if err := copyFile(a.attachmentPath(pa.stored), dst); err != nil {
				return nil, fmt.Errorf("Anhang %s kopieren: %w", at.Filename, err)
			}
			rel, err := filepath.Rel(jsonDir, dst)
			if err != nil {
				rel = dst
			}
			at.Path = filepath.ToSlash(rel)
		}
		b.Issues[pa.issue].Attachments = append(b.Issues[pa.issue].Attachments, at)
	}

	rows, err = a.db.Query(`SELECT l.type, l.source_id, l.target_id FROM issue_links l JOIN issues i ON i.id = l.source_id WHERE i.project_id = ? ORDER BY l.id`, p.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l ImportLink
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
	rows, err = a.db.Query(`SELECT user_id FROM project_members WHERE project_id = ?`, p.ID)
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
	urows, err := a.db.Query(`SELECT id, name, email, username, is_active FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer urows.Close()
	for urows.Next() {
		var u ImportUser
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

func copyFile(src, dst string) error {
	in, err := os.Open(src)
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
