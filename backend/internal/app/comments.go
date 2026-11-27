package app

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ---------- comments ----------

var mentionRe = regexp.MustCompile(`(?:^|[^\w@])@([a-zA-Z0-9_.-]{2,32})`)

// mentionedUsers returns ids of active project members mentioned via @username.
func (a *App) mentionedUsers(pid int64, body string) []int64 {
	seen := map[string]bool{}
	var ids []int64
	for _, m := range mentionRe.FindAllStringSubmatch(body, -1) {
		name := strings.ToLower(strings.TrimRight(m[1], ".-"))
		if seen[name] {
			continue
		}
		seen[name] = true
		u, err := scanUser(a.db.QueryRow(`SELECT `+userCols+` FROM users WHERE username = ? AND is_active = 1`, name))
		if err != nil {
			continue
		}
		if role, _ := a.roleForProjectID(u, pid); role != "" {
			ids = append(ids, u.ID)
		}
	}
	return ids
}

func (a *App) createComment(w http.ResponseWriter, r *http.Request, u *User) error {
	s, role, err := a.issueForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canEdit(role) {
		return errForbidden
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return badRequest("comment is empty")
	}
	if err := tooLong(body, maxComment, "comment"); err != nil {
		return err
	}
	mentioned := a.mentionedUsers(s.ProjectID, body)

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := store.Now()
	res, err := tx.Exec(`INSERT INTO comments (issue_id, user_id, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, s.ID, u.ID, body, now, now)
	if err != nil {
		return err
	}
	cid, _ := res.LastInsertId()
	if err := addActivity(tx, s.ID, u.ID, "commented", "", "", ""); err != nil {
		return err
	}
	if err := addWatcher(tx, s.ID, u.ID); err != nil {
		return err
	}
	for _, id := range mentioned {
		if err := addWatcher(tx, s.ID, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id = ?`, now, s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	a.hub.Publish(s.ProjectID, realtime.Event{Type: "issue", IssueKey: s.Key, ActorID: u.ID})
	if len(mentioned) > 0 {
		a.notify(notification{Kind: "mention", IssueID: s.ID, ActorID: u.ID, Recipients: mentioned, Detail: body})
	}
	a.notify(notification{Kind: "comment", IssueID: s.ID, ActorID: u.ID, Detail: body, Exclude: mentioned})

	writeJSON(w, 201, Comment{ID: cid, UserID: &u.ID, UserName: u.Name, Body: body, CreatedAt: now, UpdatedAt: now})
	return nil
}

func (a *App) commentForUser(u *User, id int64) (int64, *int64, *IssueSummary, string, error) {
	var issueID int64
	var author sql.NullInt64
	err := a.db.QueryRow(`SELECT issue_id, user_id FROM comments WHERE id = ?`, id).Scan(&issueID, &author)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil, "", errNotFound
	}
	if err != nil {
		return 0, nil, nil, "", err
	}
	s, err := a.issueByID(a.db, issueID)
	if err != nil {
		return 0, nil, nil, "", err
	}
	role, err := a.roleForProjectID(u, s.ProjectID)
	if err != nil {
		return 0, nil, nil, "", err
	}
	if role == "" {
		return 0, nil, nil, "", errNotFound
	}
	return id, store.NullInt(author), s, role, nil
}

func (a *App) updateComment(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	_, author, s, role, err := a.commentForUser(u, id)
	if err != nil {
		return err
	}
	if author == nil || *author != u.ID || !canEdit(role) {
		return errForbidden
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return badRequest("comment is empty")
	}
	if err := tooLong(body, maxComment, "comment"); err != nil {
		return err
	}
	if _, err := a.db.Exec(`UPDATE comments SET body = ?, updated_at = ? WHERE id = ?`, body, store.Now(), id); err != nil {
		return err
	}
	a.hub.Publish(s.ProjectID, realtime.Event{Type: "issue", IssueKey: s.Key, ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (a *App) deleteComment(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	_, author, s, role, err := a.commentForUser(u, id)
	if err != nil {
		return err
	}
	isAuthor := author != nil && *author == u.ID && canEdit(role)
	if !isAuthor && !canManage(role) {
		return errForbidden
	}
	if _, err := a.db.Exec(`DELETE FROM comments WHERE id = ?`, id); err != nil {
		return err
	}
	a.hub.Publish(s.ProjectID, realtime.Event{Type: "issue", IssueKey: s.Key, ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---------- attachments ----------

func (a *App) attachmentPath(stored string) string {
	return filepath.Join(a.cfg.DataDir, "attachments", stored)
}

func (a *App) attachmentFiles(query string, args ...any) ([]string, error) {
	rows, err := a.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (a *App) attachmentFilesForProject(pid int64) ([]string, error) {
	return a.attachmentFiles(`SELECT a.stored_name FROM attachments a JOIN issues i ON i.id = a.issue_id WHERE i.project_id = ?`, pid)
}

func (a *App) removeAttachmentFiles(names []string) {
	for _, n := range names {
		_ = os.Remove(a.attachmentPath(n))
	}
}

// uploadErr maps body read errors: only an exceeded size limit is "too large".
func (a *App) uploadErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return errStatus(413, "too_large", fmt.Sprintf("upload exceeds %d MB", a.maxUploadMB()))
	}
	return badRequest("invalid upload: " + err.Error())
}

func (a *App) uploadAttachment(w http.ResponseWriter, r *http.Request, u *User) error {
	s, role, err := a.issueForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !canEdit(role) {
		return errForbidden
	}
	limit := a.maxUploadMB() << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("multipart body expected")
	}
	var created []Attachment
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return a.uploadErr(err)
		}
		if part.FormName() != "file" || part.FileName() == "" {
			part.Close()
			continue
		}
		filename := filepath.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))
		filename = strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f {
				return -1
			}
			return r
		}, filename)
		if r := []rune(filename); len(r) > 200 {
			filename = string(r[len(r)-200:])
		}
		if filename == "" || filename == "." || filename == "/" {
			filename = "file"
		}
		stored := randomHex(16)
		path := a.attachmentPath(stored)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(part, head)
		head = head[:n]
		written, err := io.Copy(f, io.MultiReader(strings.NewReader(string(head)), io.LimitReader(part, limit-int64(n)+1)))
		f.Close()
		part.Close()
		if err != nil {
			os.Remove(path)
			return a.uploadErr(err)
		}
		if written > limit {
			os.Remove(path)
			return errStatus(413, "too_large", fmt.Sprintf("upload exceeds %d MB", a.maxUploadMB()))
		}
		mt := part.Header.Get("Content-Type")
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
		now := store.Now()
		res, err := a.db.Exec(`INSERT INTO attachments (issue_id, user_id, filename, mime, size, stored_name, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			s.ID, u.ID, filename, mt, written, stored, now)
		if err != nil {
			os.Remove(path)
			return err
		}
		id, _ := res.LastInsertId()
		_ = addActivity(a.db, s.ID, u.ID, "attached", "", "", filename)
		created = append(created, Attachment{ID: id, UserID: &u.ID, UserName: u.Name, Filename: filename, Mime: mt, Size: written, CreatedAt: now})
	}
	if len(created) == 0 {
		return badRequest("no file uploaded")
	}
	_, _ = a.db.Exec(`UPDATE issues SET updated_at = ? WHERE id = ?`, store.Now(), s.ID)
	a.hub.Publish(s.ProjectID, realtime.Event{Type: "issue", IssueKey: s.Key, ActorID: u.ID})
	writeJSON(w, 201, created)
	return nil
}

func (a *App) attachmentForUser(u *User, id int64) (*Attachment, string, *IssueSummary, string, error) {
	var at Attachment
	var issueID int64
	var uid sql.NullInt64
	var stored string
	err := a.db.QueryRow(`SELECT id, issue_id, user_id, filename, mime, size, stored_name, created_at FROM attachments WHERE id = ?`, id).
		Scan(&at.ID, &issueID, &uid, &at.Filename, &at.Mime, &at.Size, &stored, &at.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil, "", errNotFound
	}
	if err != nil {
		return nil, "", nil, "", err
	}
	at.UserID = store.NullInt(uid)
	s, err := a.issueByID(a.db, issueID)
	if err != nil {
		return nil, "", nil, "", err
	}
	role, err := a.roleForProjectID(u, s.ProjectID)
	if err != nil {
		return nil, "", nil, "", err
	}
	if role == "" {
		return nil, "", nil, "", errNotFound
	}
	return &at, stored, s, role, nil
}

var inlineSafe = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/avif": true,
	"application/pdf": true, "text/plain": true, "video/mp4": true,
}

func (a *App) downloadAttachment(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	at, stored, _, _, err := a.attachmentForUser(u, id)
	if err != nil {
		return err
	}
	f, err := os.Open(a.attachmentPath(stored))
	if err != nil {
		return errNotFound
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	disp := "attachment"
	ct := "application/octet-stream"
	if r.URL.Query().Get("inline") == "1" && inlineSafe[at.Mime] {
		disp = "inline"
		ct = at.Mime
		if ct == "text/plain" {
			ct = "text/plain; charset=utf-8"
		}
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename*=UTF-8''%s`, disp, rfc5987(at.Filename)))
	if ct != "application/pdf" {
		// Sandbox everything we serve. Browsers' PDF viewers refuse to render inside a
		// sandboxed document, so PDFs rely on nosniff + their viewer's own isolation.
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'")
	} else {
		w.Header().Del("Content-Security-Policy")
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}

func (a *App) deleteAttachment(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	at, stored, s, role, err := a.attachmentForUser(u, id)
	if err != nil {
		return err
	}
	isOwner := at.UserID != nil && *at.UserID == u.ID && canEdit(role)
	if !isOwner && !canManage(role) {
		return errForbidden
	}
	if _, err := a.db.Exec(`DELETE FROM attachments WHERE id = ?`, id); err != nil {
		return err
	}
	a.removeAttachmentFiles([]string{stored})
	_ = addActivity(a.db, s.ID, u.ID, "detached", "", at.Filename, "")
	a.hub.Publish(s.ProjectID, realtime.Event{Type: "issue", IssueKey: s.Key, ActorID: u.ID})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// rfc5987 percent-encodes a filename for Content-Disposition's filename*=UTF-8”… form
// (only attr-chars stay literal, RFC 5987 section 3.2.1).
func rfc5987(s string) string {
	const attrChars = "!#$&+-.^_`|~"
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(attrChars, c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
