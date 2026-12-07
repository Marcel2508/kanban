package writer

// Comments, links and attachments.

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"kanban/internal/blob"
	"kanban/internal/domain"
	"kanban/internal/importer"
	"kanban/internal/store"
	"kanban/internal/textx"
	"kanban/internal/tokenutil"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func commentExt(is *importer.Issue, i int, c importer.Comment) string {
	if c.ExternalID != "" {
		return c.ExternalID
	}
	return is.ExternalID + "#c" + strconv.Itoa(i)
}

func (w *importWriter) writeComments() error {
	for start := 0; start < len(w.b.Issues); start += importBatchSize {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		chunk := w.b.Issues[start:min(start+importBatchSize, len(w.b.Issues))]
		if err := w.batch(func(tx *sql.Tx) error {
			for ci := range chunk {
				is := &chunk[ci]
				issueID := w.issues[is.ExternalID]
				if issueID == 0 {
					continue
				}
				for i, c := range is.Comments {
					ext := commentExt(is, i, c)
					if id, ok := w.mapped("comment", ext); ok {
						var n int
						if tx.QueryRow(`SELECT COUNT(*) FROM comments WHERE id = ?`, id).Scan(&n); n == 1 {
							w.rep.count("comments").Skipped++
							continue
						}
					}
					body := strings.TrimSpace(w.rewriteText(c.Body))
					if body == "" {
						continue
					}
					var author any
					if uid := w.users[c.AuthorID]; uid != 0 {
						author = uid
					} else {
						name := firstNonEmpty(c.AuthorName, w.userNames[c.AuthorID], w.tr("Unbekannt", "Unknown"))
						body = "**" + textx.CleanName(name) + "** " + w.tr("(importiert)", "(imported)") + ":\n\n" + body
					}
					if textx.RuneLen(body) > textx.MaxComment {
						body = textx.CutRunes(body, textx.MaxComment)
						w.rep.warn("%s: comment truncated (too long)", firstNonEmpty(is.Key, is.ExternalID))
					}
					created := importTime(c.CreatedAt, store.Now())
					vis := domain.VisibilityInternal
					if c.External {
						vis = domain.VisibilityExternal
					}
					res, err := tx.Exec(`INSERT INTO comments (issue_id, user_id, body, created_at, updated_at, visibility, from_customer) VALUES (?, ?, ?, ?, ?, ?, ?)`,
						issueID, author, body, created, importTime(c.UpdatedAt, created), vis, c.FromCustomer)
					if err != nil {
						return err
					}
					cid, _ := res.LastInsertId()
					w.createdComments = append(w.createdComments, cid)
					if err := w.setMap(tx, "comment", ext, cid); err != nil {
						return err
					}
					w.rep.count("comments").Created++
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// ---------- links ----------

var importLinkTypes = map[string]bool{"blocks": true, "duplicates": true, "relates": true}

func (w *importWriter) writeLinks(tx *sql.Tx) error {
	for _, l := range w.b.Links {
		typ := strings.ToLower(strings.TrimSpace(l.Type))
		ext := typ + "|" + l.SourceID + "|" + l.TargetID
		// either end may be an issue an earlier run imported into this project (e.g. the fallback
		// links for parents and epics of a filtered re-run)
		src, tgt := w.issues[l.SourceID], w.issues[l.TargetID]
		if src == 0 {
			src = w.mappedIssue(tx, l.SourceID)
		}
		if tgt == 0 {
			tgt = w.mappedIssue(tx, l.TargetID)
		}
		if !importLinkTypes[typ] {
			w.rep.warn("link %s → %s: unknown type %q", l.SourceID, l.TargetID, l.Type)
			w.rep.count("links").Skipped++
			continue
		}
		if src == 0 || tgt == 0 || src == tgt {
			w.rep.count("links").Skipped++
			continue
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM issue_links WHERE (source_id = ? AND target_id = ? AND type = ?) OR (type = 'relates' AND ? = 'relates' AND source_id = ? AND target_id = ?)`,
			src, tgt, typ, typ, tgt, src).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			w.rep.count("links").Skipped++
			continue
		}
		res, err := tx.Exec(`INSERT INTO issue_links (source_id, target_id, type, created_by, created_at) VALUES (?, ?, ?, ?, ?)`, src, tgt, typ, w.actor.ID, store.Now())
		if err != nil {
			return err
		}
		id, _ := res.LastInsertId()
		if err := w.setMap(tx, "link", ext, id); err != nil {
			return err
		}
		w.rep.count("links").Created++
	}
	return nil
}

// ---------- attachments ----------

func attachmentExt(is *importer.Issue, i int, at importer.Attachment) string {
	if at.ExternalID != "" {
		return at.ExternalID
	}
	return is.ExternalID + "#a" + strconv.Itoa(i)
}

func sanitizeFilename(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 200 {
		name = string(r[len(r)-200:])
	}
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	return name
}

func (w *importWriter) writeAttachments(maxBytes int64) error {
	total := 0
	for _, is := range w.b.Issues {
		total += len(is.Attachments)
	}
	if total == 0 {
		return nil
	}
	done := 0
	for i := range w.b.Issues {
		is := &w.b.Issues[i]
		issueID := w.issues[is.ExternalID]
		for j, at := range is.Attachments {
			if err := w.ctx.Err(); err != nil {
				return err
			}
			done++
			ext := attachmentExt(is, j, at)
			// Already imported by an earlier run: keep it (and let references point to it),
			// also with --no-attachments.
			if w.knownAttachment(issueID, ext) {
				w.rep.count("attachments").Skipped++
				continue
			}
			if w.opt.NoAttachments {
				w.rep.count("attachments").Skipped++
				continue
			}
			if w.opt.DryRun {
				w.rep.count("attachments").Created++ // would be downloaded
				continue
			}
			if issueID == 0 {
				continue
			}
			id, mt, err := w.storeAttachment(issueID, at, maxBytes)
			if err != nil {
				w.rep.warn("%s: attachment %q skipped: %v", firstNonEmpty(is.Key, is.ExternalID), at.Filename, err)
				w.rep.count("attachments").Skipped++
				continue
			}
			if err := w.setMap(w.svc.DB, "attachment", ext, id); err != nil {
				return err
			}
			w.attachments[ext] = localAttachment{id, strings.HasPrefix(mt, "image/")}
			w.rep.count("attachments").Created++
			if done%25 == 0 {
				w.logf("  %d/%d attachments", done, total)
			}
		}
	}
	return nil
}

// knownAttachment reports whether the attachment was stored by an earlier run on this very issue
// (the import map is per source, so a mapped id may belong to an import into another project)
// and remembers it for the reference rewriting.
func (w *importWriter) knownAttachment(issueID int64, ext string) bool {
	id, ok := w.mapped("attachment", ext)
	if !ok || issueID == 0 {
		return false
	}
	var q store.Querier = w.svc.DB
	if w.dryTx != nil {
		q = w.dryTx // never the DB handle while the dry-run transaction is open
	}
	var mt string
	if q.QueryRow(`SELECT mime FROM attachments WHERE id = ? AND issue_id = ?`, id, issueID).Scan(&mt) != nil {
		return false
	}
	w.attachments[ext] = localAttachment{id, strings.HasPrefix(mt, "image/")}
	return true
}

func (w *importWriter) storeAttachment(issueID int64, at importer.Attachment, maxBytes int64) (int64, string, error) {
	if at.Size > maxBytes {
		return 0, "", fmt.Errorf("larger than %d MB (upload limit)", maxBytes>>20)
	}
	var rc io.ReadCloser
	var err error
	switch {
	case at.Fetch != nil:
		rc, err = at.Fetch(w.ctx)
	case at.Path != "":
		rc, err = os.Open(at.Path)
	default:
		return 0, "", errors.New("no source for the content")
	}
	if err != nil {
		return 0, "", err
	}
	defer rc.Close()

	filename := sanitizeFilename(at.Filename)
	stored := tokenutil.RandomHex(16)
	head := make([]byte, 512)
	n, _ := io.ReadFull(rc, head)
	head = head[:n]
	written, err := w.svc.Attachments.Create(stored, io.MultiReader(bytes.NewReader(head), rc), maxBytes)
	if errors.Is(err, blob.ErrTooLarge) {
		return 0, "", fmt.Errorf("larger than %d MB (upload limit)", maxBytes>>20)
	}
	if err != nil {
		return 0, "", err
	}
	mt := strings.TrimSpace(at.Mime)
	if mt == "" || mt == "application/octet-stream" {
		if byExt := mime.TypeByExtension(filepath.Ext(filename)); byExt != "" {
			mt = byExt
		} else {
			mt = http.DetectContentType(head)
		}
	}
	if base, _, err := mime.ParseMediaType(mt); err == nil {
		mt = base
	} else {
		mt = "application/octet-stream"
	}
	author := w.actor.ID
	if id := w.users[at.AuthorID]; id != 0 {
		author = id
	}
	res, err := w.svc.DB.Exec(`INSERT INTO attachments (issue_id, user_id, filename, mime, size, stored_name, created_at, external) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		issueID, author, filename, mt, written, stored, importTime(at.CreatedAt, store.Now()), at.External)
	if err != nil {
		_ = w.svc.Attachments.Remove(stored)
		return 0, "", err
	}
	id, _ := res.LastInsertId()
	return id, mt, nil
}
