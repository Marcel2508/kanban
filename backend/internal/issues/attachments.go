package issues

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"kanban/internal/access"
	"kanban/internal/blob"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store"
	"kanban/internal/tokenutil"
	"log"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
)

// uploadErr maps body read errors: only an exceeded size limit is "too large".
func (svc *Service) uploadErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return httpx.NewError(413, "too_large", fmt.Sprintf("upload exceeds %d MB", svc.Limits.MaxUploadMB()))
	}
	return httpx.BadRequest("invalid upload: " + err.Error())
}

// UploadAttachment stores multipart "file" parts (within the upload limit) as attachments.
func (svc *Service) UploadAttachment(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	return svc.StoreUploads(w, r, u, s, false)
}

// StoreUploads reads the multipart body and stores every "file" part on issue s as u (external:
// shown in the customer portal). The caller has checked that u may add files to s.
func (svc *Service) StoreUploads(w http.ResponseWriter, r *http.Request, u *domain.User, s *domain.IssueSummary, external bool) error {
	limit := svc.Limits.MaxUploadMB() << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return httpx.BadRequest("multipart body expected")
	}
	var created []domain.Attachment
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return svc.uploadErr(err)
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
		stored := tokenutil.RandomHex(16)
		head := make([]byte, 512)
		n, _ := io.ReadFull(part, head)
		head = head[:n]
		written, err := svc.Attachments.Create(stored, io.MultiReader(bytes.NewReader(head), part), limit)
		part.Close()
		if errors.Is(err, blob.ErrTooLarge) {
			return httpx.NewError(413, "too_large", fmt.Sprintf("upload exceeds %d MB", svc.Limits.MaxUploadMB()))
		}
		if err != nil {
			return svc.uploadErr(err)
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
		res, err := svc.DB.Exec(`INSERT INTO attachments (issue_id, user_id, filename, mime, size, stored_name, created_at, external) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, u.ID, filename, mt, written, stored, now, external)
		if err != nil {
			svc.removeFiles([]string{stored})
			return err
		}
		id, _ := res.LastInsertId()
		_ = AddActivity(svc.DB, s.ID, u.ID, "attached", "", "", filename)
		created = append(created, domain.Attachment{ID: id, UserID: &u.ID, UserName: u.Name, Filename: filename, Mime: mt, Size: written, CreatedAt: now, External: external})
	}
	if len(created) == 0 {
		return httpx.BadRequest("no file uploaded")
	}
	_, _ = svc.DB.Exec(`UPDATE issues SET updated_at = ? WHERE id = ?`, store.Now(), s.ID)
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 201, created)
	return nil
}

func (svc *Service) attachmentForUser(u *domain.User, id int64) (*domain.Attachment, string, *domain.IssueSummary, string, error) {
	var at domain.Attachment
	var issueID int64
	var uid sql.NullInt64
	var stored string
	err := svc.DB.QueryRow(`SELECT id, issue_id, user_id, filename, mime, size, stored_name, created_at FROM attachments WHERE id = ?`, id).
		Scan(&at.ID, &issueID, &uid, &at.Filename, &at.Mime, &at.Size, &stored, &at.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil, "", httpx.ErrNotFound
	}
	if err != nil {
		return nil, "", nil, "", err
	}
	at.UserID = store.NullInt(uid)
	s, err := IssueByID(svc.DB, issueID)
	if err != nil {
		return nil, "", nil, "", err
	}
	role, err := svc.Auth.Role(u, s.ProjectID)
	if err != nil {
		return nil, "", nil, "", err
	}
	if role == "" {
		return nil, "", nil, "", httpx.ErrNotFound
	}
	return &at, stored, s, role, nil
}

// Keep in sync with viewerKind in frontend/src/features/attachments/viewer.ts.
var inlineSafe = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/avif": true,
	"application/pdf": true, "text/plain": true,
	"video/mp4": true, "video/webm": true, "video/quicktime": true,
	"audio/mpeg": true, "audio/mp4": true, "audio/ogg": true, "audio/wav": true, "audio/webm": true, "audio/aac": true,
}

// DownloadAttachment streams an attachment; ?inline=1 renders safe types inline, everything is sandboxed.
func (svc *Service) DownloadAttachment(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	at, stored, _, _, err := svc.attachmentForUser(u, id)
	if err != nil {
		return err
	}
	return svc.ServeAttachment(w, r, at, stored, r.URL.Query().Get("inline") == "1")
}

// ServeAttachment streams a stored file; inline renders safe types inline, everything is sandboxed.
func (svc *Service) ServeAttachment(w http.ResponseWriter, r *http.Request, at *domain.Attachment, stored string, inline bool) error {
	f, err := svc.Attachments.Open(stored)
	if err != nil {
		return httpx.ErrNotFound
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	disp := "attachment"
	ct := "application/octet-stream"
	if inline && inlineSafe[at.Mime] {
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

// DeleteAttachment removes an attachment (uploader or owner).
func (svc *Service) DeleteAttachment(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	id, err := httpx.PathInt(r, "id")
	if err != nil {
		return err
	}
	at, stored, s, role, err := svc.attachmentForUser(u, id)
	if err != nil {
		return err
	}
	isOwner := at.UserID != nil && *at.UserID == u.ID && access.CanEdit(role)
	if !isOwner && !access.CanManage(role) {
		return httpx.ErrForbidden
	}
	if _, err := svc.DB.Exec(`DELETE FROM attachments WHERE id = ?`, id); err != nil {
		return err
	}
	svc.removeFiles([]string{stored})
	_ = AddActivity(svc.DB, s.ID, u.ID, "detached", "", at.Filename, "")
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 200, map[string]any{"ok": true})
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

// storedNames runs a query returning stored attachment names.
func storedNames(q store.Querier, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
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

// removeFiles deletes attachment blobs; failures are logged (the rows are already gone).
func (svc *Service) removeFiles(names []string) {
	for _, n := range names {
		if err := svc.Attachments.Remove(n); err != nil {
			log.Printf("remove attachment %s: %v", n, err)
		}
	}
}
