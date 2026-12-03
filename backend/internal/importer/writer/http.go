package writer

// Project export and import in the web UI: one ZIP file per project (project.json + attachments/),
// the same format as `kanban export json` / `kanban import json` read.

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"kanban/internal/access"
	"kanban/internal/blob"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/importer"
	"kanban/internal/importer/jsonfile"
	"kanban/internal/tokenutil"
	"log"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// Limits of the web import. A project file holds the attachments, so it may be big; project.json
// itself stays far below the CLI's limit (a project with 10 000 issues is some 20 MB), and a ZIP may
// not unpack to much more than it is (exports store attachments uncompressed).
const (
	DefaultMaxImportBytes       = 4 << 30 // Writer.MaxImportBytes when unset
	maxArchiveJSONBytes   int64 = 128 << 20
	maxUnpackFactor             = 10
)

// maxImport is the upload limit of the web import.
func (svc *Writer) maxImport() int64 {
	if svc.MaxImportBytes > 0 {
		return svc.MaxImportBytes
	}
	return DefaultMaxImportBytes
}

// importing allows one web import at a time: an import writes a lot, a dry run holds a transaction.
var importing sync.Mutex

// now is the Clock's time (system time without one).
func (svc *Writer) now() time.Time {
	if svc.Clock != nil {
		return svc.Clock.Now()
	}
	return time.Now()
}

// ExportProject serves GET /api/projects/{key}/export: the project as one ZIP file (owners, admins).
// It holds everything of the project, member e-mail addresses included.
func (svc *Writer) ExportProject(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	p, err := svc.Auth.Project(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanManage(p.Role) {
		return httpx.ErrForbidden
	}
	a, err := svc.PrepareArchive(p.Key)
	if err != nil {
		return err
	}
	name := fmt.Sprintf("%s-%s.kanban.zip", p.Key, svc.now().Format("2006-01-02"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := a.Write(w); err != nil {
		// the download has started: the client gets a broken file, the log says why
		log.Printf("export %s: %v", p.Key, err)
	}
	return nil
}

// FileProject names the project a file contains.
type FileProject struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// ImportResult is the answer of POST /api/admin/import: the report plus what the file contains.
type ImportResult struct {
	*Report
	FileProject FileProject `json:"file_project"`
}

// ImportProject serves POST /api/admin/import (admins), a multipart form with `file` (a project
// ZIP, or a bare JSON bundle without attachment files), `dry_run` ("1": report only) and either
// `into` (key of an existing project holding an earlier import of this file's project: it is
// updated) or `key` (key of the new project; default: the file's). People unknown to this instance
// (by e-mail) are created deactivated.
func (svc *Writer) ImportProject(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	if !importing.TryLock() {
		return httpx.NewError(http.StatusConflict, "import_running", "another import is running")
	}
	defer importing.Unlock()
	// a big file on a slow line takes longer than the server's ReadTimeout for normal uploads
	_ = http.NewResponseController(w).SetReadDeadline(svc.now().Add(time.Hour))

	f, size, fields, err := svc.receiveUpload(r)
	if err != nil {
		return err
	}
	defer f.Close()
	b, bare, err := readProjectFile(f.File, size)
	if err != nil {
		return httpx.NewError(http.StatusBadRequest, "import_file", err.Error())
	}
	into := fields["into"]
	opt := Options{
		Into:          into,
		Key:           fields["key"],
		DryRun:        fields["dry_run"] == "1",
		As:            u.Username,
		CreateUsers:   true,
		InactiveUsers: true,
		EmailOnly:     true,
		FreshProject:  into == "",
		UpdateOnly:    into != "",
		NoAttachments: bare,
	}
	ctx := r.Context()
	if !opt.DryRun {
		ctx = context.WithoutCancel(ctx) // a closed tab must not leave a half-written project
	}
	rep, err := svc.Apply(ctx, b, opt, nil)
	switch {
	case errors.Is(err, ErrProjectExists):
		return httpx.NewError(http.StatusConflict, "project_exists", err.Error())
	case errors.Is(err, ErrNotImported):
		return httpx.NewError(http.StatusConflict, "not_imported", err.Error())
	case err != nil:
		return httpx.NewError(http.StatusBadRequest, "import_failed", err.Error())
	}
	httpx.WriteJSON(w, http.StatusOK, &ImportResult{Report: rep, FileProject: FileProject{b.Project.Key, b.Project.Name}})
	return nil
}

// receiveUpload streams the multipart form: `file` goes into the blob store (the data directory,
// not the container's in-memory /tmp) and is removed again when the returned file is closed; the
// other fields are short values.
func (svc *Writer) receiveUpload(r *http.Request) (*uploadFile, int64, map[string]string, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, 0, nil, httpx.BadRequest("expected a multipart upload")
	}
	fields := map[string]string{}
	var stored string
	var size int64
	cleanup := func() {
		if stored != "" {
			_ = svc.Attachments.Remove(stored)
		}
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			cleanup()
			return nil, 0, nil, httpx.BadRequest("broken multipart upload")
		}
		switch name := part.FormName(); name {
		case "file":
			if stored != "" {
				continue
			}
			stored = "import-" + tokenutil.RandomHex(12) + ".upload"
			size, err = svc.Attachments.Create(stored, part, svc.maxImport())
			if errors.Is(err, blob.ErrTooLarge) {
				cleanup()
				return nil, 0, nil, httpx.NewError(http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("the file exceeds %d MB", svc.maxImport()>>20))
			}
			if err != nil {
				cleanup()
				return nil, 0, nil, fmt.Errorf("store upload: %w", err)
			}
		case "dry_run", "into", "key":
			v, _ := io.ReadAll(io.LimitReader(part, 64))
			fields[name] = strings.TrimSpace(string(v))
		}
	}
	if stored == "" {
		return nil, 0, nil, httpx.BadRequest("file missing")
	}
	f, err := svc.Attachments.Open(stored)
	if err != nil {
		cleanup()
		return nil, 0, nil, err
	}
	return &uploadFile{f, cleanup}, size, fields, nil
}

// uploadFile is the stored upload; Close removes it.
type uploadFile struct {
	blob.File
	remove func()
}

func (f *uploadFile) Close() error {
	err := f.File.Close()
	f.remove()
	return err
}

// readProjectFile reads a project ZIP (project.json + attachments, at the top or in one folder) or
// a bare JSON bundle (bare: its attachment entries have no files).
func readProjectFile(f blob.File, size int64) (b *importer.Bundle, bare bool, err error) {
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, false, errors.New("the file is empty")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, false, err
	}
	if !bytes.Equal(magic[:], []byte("PK\x03\x04")) {
		if size > maxArchiveJSONBytes {
			return nil, false, fmt.Errorf("a JSON file may have at most %d MB", maxArchiveJSONBytes>>20)
		}
		b, err := jsonfile.Decode(f)
		return b, true, err
	}
	ra, ok := f.(io.ReaderAt)
	if !ok {
		return nil, false, errors.New("the upload cannot be read as ZIP")
	}
	zr, err := zip.NewReader(ra, size)
	if err != nil {
		return nil, false, fmt.Errorf("not a valid ZIP file: %w", err)
	}
	name, err := bundleIn(zr, size)
	if err != nil {
		return nil, false, err
	}
	b, err = jsonfile.ReadFS(zr, name)
	return b, false, err
}

// bundleIn checks the archive's sizes and finds project.json: at the top, or in its only folder
// (a ZIP packed again from an unpacked export).
func bundleIn(zr *zip.Reader, size int64) (string, error) {
	var total uint64
	var top, nested []*zip.File
	for _, zf := range zr.File {
		total += zf.UncompressedSize64
		switch {
		case zf.Name == importer.ArchiveBundle:
			top = append(top, zf)
		case path.Base(zf.Name) == importer.ArchiveBundle && strings.Count(zf.Name, "/") == 1:
			nested = append(nested, zf)
		}
	}
	if total > uint64(size)*maxUnpackFactor+uint64(maxArchiveJSONBytes) {
		return "", errors.New("the ZIP unpacks to far more than its size")
	}
	var zf *zip.File
	switch {
	case len(top) == 1:
		zf = top[0]
	case len(top) == 0 && len(nested) == 1:
		zf = nested[0]
	default:
		return "", fmt.Errorf("no %s in the ZIP", importer.ArchiveBundle)
	}
	if zf.UncompressedSize64 > uint64(maxArchiveJSONBytes) {
		return "", fmt.Errorf("%s may have at most %d MB", importer.ArchiveBundle, maxArchiveJSONBytes>>20)
	}
	if !fs.ValidPath(zf.Name) {
		return "", fmt.Errorf("invalid path %q", zf.Name)
	}
	return zf.Name, nil
}
