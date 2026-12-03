package app

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"kanban/internal/domain"
	"kanban/internal/importer/jsonfile"
	"kanban/internal/importer/writer"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exportZip downloads a project's export as the given client.
func exportZip(t *testing.T, c *client, key string) (int, []byte, string) {
	t.Helper()
	res := c.raw("GET", "/api/projects/"+key+"/export", nil, "")
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data, res.Header.Get("Content-Disposition")
}

// importForm posts a project file with form fields to the web import, as the frontend does.
func importForm(t *testing.T, c *client, file []byte, fields map[string]string) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "project.kanban.zip")
	fw.Write(file)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	mw.Close()
	res := c.raw("POST", "/api/admin/import", &buf, mw.FormDataContentType())
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data
}

// secondInstance is another Kanban with only its admin "root".
func secondInstance(t *testing.T) (*tenv, *client) {
	t.Helper()
	e2 := newEnv(t)
	root := e2.client()
	root.must("POST", "/api/setup", map[string]any{"email": "root@example.com", "username": "root", "name": "Root", "password": testPassword, "lang": "en"}, 201, nil)
	return e2, root
}

func zipWith(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(content))
	}
	zw.Close()
	return buf.Bytes()
}

// The web export writes one ZIP (attachments + project.json); the web import of another instance
// reads it back: dry run first, deactivated accounts for people it does not know, attachments included.
func TestProjectArchiveExportImport(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "Hero section", "description": "Before WEB-2"})
	b := f.createIssue(f.member, map[string]any{"title": "Footer"})
	f.member.must("POST", "/api/issues/"+a.Key+"/comments", map[string]any{"body": "first comment"}, 201, nil)
	f.member.must("POST", "/api/issues/"+a.Key+"/links", map[string]any{"target_key": b.Key, "type": "blocks"}, 201, nil)
	pic := []byte("\x89PNG fake image bytes")
	if st, body := f.member.upload("/api/issues/"+a.Key+"/attachments", map[string][]byte{"hero.png": pic}); st != 201 {
		t.Fatalf("upload: %d %s", st, body)
	}

	// owners and admins export (an admin also without membership); members, viewers and outsiders do not
	for name, c := range map[string]*client{"member": f.member, "viewer": f.viewer} {
		if st, _, _ := exportZip(t, c, "WEB"); st != 403 {
			t.Errorf("%s export: %d, want 403", name, st)
		}
	}
	if st, _, _ := exportZip(t, f.outsider, "WEB"); st != 404 {
		t.Errorf("outsider export: %d, want 404", st)
	}
	if _, err := f.app.db.Exec(`DELETE FROM project_members WHERE user_id = ?`, f.uid["admin"]); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := exportZip(t, f.admin, "WEB"); st != 200 {
		t.Errorf("admin export: %d", st)
	}
	res := f.owner.raw("GET", "/api/projects/WEB/export", nil, "")
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	disp := res.Header.Get("Content-Disposition")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/zip" || res.Header.Get("Cache-Control") != "no-store" ||
		!strings.Contains(disp, `filename="WEB-`) || !strings.Contains(disp, `.kanban.zip"`) {
		t.Fatalf("export: %d %v", res.StatusCode, res.Header)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, zf := range zr.File {
		names = append(names, zf.Name)
	}
	if len(names) != 2 || !strings.HasPrefix(names[0], "attachments/") || !strings.HasSuffix(names[0], "_hero.png") || names[1] != "project.json" {
		t.Fatalf("archive files = %v", names)
	}

	e2, root := secondInstance(t)
	// someone else is called "mia" there: people are matched by e-mail only
	root.must("POST", "/api/users", map[string]any{"email": "mia@other.example", "username": "mia", "name": "Other Mia", "password": testPassword, "lang": "en"}, 201, nil)
	imp := func(fields map[string]string) (int, writer.ImportResult, []byte) {
		t.Helper()
		st, body := importForm(t, root, data, fields)
		var res writer.ImportResult
		if st == 200 {
			mustJSON(t, body, &res)
		}
		return st, res, body
	}

	// dry run: a report, nothing stored
	st, ir, body := imp(map[string]string{"dry_run": "1"})
	if st != 200 || !ir.DryRun || ir.ProjectKey != "WEB" || !ir.ProjectCreated || ir.FileProject.Key != "WEB" || ir.Counts["issues"].Created != 2 {
		t.Fatalf("dry run: %d %s", st, body)
	}
	var projects []domain.Project
	root.must("GET", "/api/projects", nil, 200, &projects)
	if len(projects) != 0 {
		t.Fatalf("dry run stored projects: %+v", projects)
	}

	// the real import
	st, ir, body = imp(nil)
	if st != 200 || ir.DryRun || ir.Counts["attachments"].Created != 1 || ir.Counts["comments"].Created != 1 || ir.Counts["links"].Created != 1 {
		t.Fatalf("import: %d %s", st, body)
	}
	var got domain.IssueDetail
	root.must("GET", "/api/issues/"+a.Key, nil, 200, &got)
	if got.Title != "Hero section" || len(got.Comments) != 1 || len(got.Attachments) != 1 {
		t.Fatalf("imported issue = %+v", got)
	}
	resp := root.raw("GET", "/api/attachments/"+itoa(got.Attachments[0].ID), nil, "")
	content, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(content, pic) {
		t.Fatalf("attachment content = %q", content)
	}
	// people unknown here are created deactivated (also the other mia's namesake), viewers stay viewers
	var users []domain.User
	root.must("GET", "/api/users", nil, 200, &users)
	byEmail := map[string]domain.User{}
	for _, u := range users {
		byEmail[u.Email] = u
	}
	if m := byEmail["mia@example.com"]; m.ID == 0 || m.IsActive || m.Username == "mia" {
		t.Fatalf("imported mia = %+v", m)
	}
	if !byEmail["mia@other.example"].IsActive {
		t.Fatal("the existing mia was touched")
	}
	var pd projectData
	root.must("GET", "/api/projects/WEB", nil, 200, &pd)
	roles := map[int64]string{}
	for _, m := range pd.Members {
		roles[m.UserID] = m.Role
	}
	if roles[byEmail["vic@example.com"].ID] != "viewer" || roles[byEmail["mia@example.com"].ID] != "member" || roles[byEmail["mia@other.example"].ID] != "" {
		t.Fatalf("members = %+v", pd.Members)
	}

	// "new project" never continues the earlier import: the file's key is taken now
	if st, body := importForm(t, root, data, map[string]string{"dry_run": "1"}); st != 409 || errCode(body) != "project_exists" {
		t.Fatalf("new again: %d %s", st, body)
	}
	// updating the earlier import: no duplicates
	st, ir, body = imp(map[string]string{"into": "WEB"})
	if st != 200 || ir.ProjectCreated || ir.Counts["issues"].Created != 0 || ir.Counts["issues"].Updated != 2 {
		t.Fatalf("update: %d %s", st, body)
	}
	// a copy under another key, with the references in texts rewritten
	st, ir, body = imp(map[string]string{"key": "COPY"})
	if st != 200 || ir.ProjectKey != "COPY" || ir.Counts["issues"].Created != 2 || len(ir.KeyChanges) != 2 {
		t.Fatalf("copy: %d %s", st, body)
	}
	root.must("GET", "/api/issues/COPY-1", nil, 200, &got)
	if got.Description != "Before COPY-2" {
		t.Fatalf("rewritten description = %q", got.Description)
	}
	// the copy leaves WEB linked to the file: it can still be updated, the copy cannot
	if st, _, body := imp(map[string]string{"into": "WEB", "dry_run": "1"}); st != 200 {
		t.Fatalf("update after copy: %d %s", st, body)
	}
	if st, body := importForm(t, root, data, map[string]string{"into": "COPY", "dry_run": "1"}); st != 409 || errCode(body) != "not_imported" {
		t.Fatalf("update the copy: %d %s", st, body)
	}
	// a project that does not hold an import of this file cannot be "updated" (it would duplicate everything)
	root.must("POST", "/api/projects", map[string]any{"key": "OTHER", "name": "Other"}, 201, nil)
	root.must("POST", "/api/projects/OTHER/issues", map[string]any{"title": "native"}, 201, nil)
	if st, body := importForm(t, root, data, map[string]string{"into": "OTHER", "dry_run": "1"}); st != 409 || errCode(body) != "not_imported" {
		t.Fatalf("update foreign project: %d %s", st, body)
	}
	if st, body := importForm(t, root, data, map[string]string{"into": "NOPE"}); st != 400 || errCode(body) != "import_failed" {
		t.Fatalf("unknown project: %d %s", st, body)
	}

	// a bare JSON bundle works too (without attachment files)
	zf, _ := zr.Open("project.json")
	bare, _ := io.ReadAll(zf)
	zf.Close()
	if st, body := importForm(t, root, bare, map[string]string{"key": "BARE"}); st != 200 || strings.Contains(string(body), `"attachments":{"created":1`) {
		t.Fatalf("bare json: %d %s", st, body)
	}
	// broken files, missing project.json, too big, no file
	for name, file := range map[string][]byte{
		"broken zip":   []byte("PK\x03\x04 broken"),
		"no bundle":    zipWith(t, map[string]string{"other.json": "{}"}),
		"not a bundle": []byte("hello"),
	} {
		if st, body := importForm(t, root, file, nil); st != 400 || errCode(body) != "import_file" {
			t.Errorf("%s: %d %s", name, st, body)
		}
	}
	e2.app.imports.MaxImportBytes = 64
	if st, body := importForm(t, root, data, nil); st != 413 || errCode(body) != "too_large" {
		t.Fatalf("too large: %d %s", st, body)
	}
	e2.app.imports.MaxImportBytes = 0
	var empty bytes.Buffer
	mw := multipart.NewWriter(&empty)
	mw.WriteField("dry_run", "1")
	mw.Close()
	if res := root.raw("POST", "/api/admin/import", &empty, mw.FormDataContentType()); res.StatusCode != 400 {
		t.Fatalf("no file: %d", res.StatusCode)
	}

	// the command line reads the same ZIP
	zipPath := filepath.Join(t.TempDir(), "web.kanban.zip")
	if err := os.WriteFile(zipPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	bundle, err := jsonfile.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := e2.app.imports.Apply(context.Background(), bundle, writer.Options{Key: "CLI", CreateUsers: true}, nil)
	if err != nil || rep.Counts["attachments"].Created != 1 {
		t.Fatalf("cli zip import: %v %+v", err, rep)
	}
}

// A ZIP packed again from an unpacked export (project.json in one folder) is read; an attachment
// whose file is missing in the store is exported without file.
func TestProjectArchiveFolderAndMissingFile(t *testing.T) {
	f := newFixture(t)
	a := f.createIssue(f.member, map[string]any{"title": "A"})
	if st, body := f.member.upload("/api/issues/"+a.Key+"/attachments", map[string][]byte{"gone.txt": []byte("x")}); st != 201 {
		t.Fatalf("upload: %d %s", st, body)
	}
	var stored string
	f.app.db.QueryRow(`SELECT stored_name FROM attachments`).Scan(&stored)
	if err := f.app.imports.Attachments.Remove(stored); err != nil {
		t.Fatal(err)
	}
	st, data, _ := exportZip(t, f.owner, "WEB")
	if st != 200 {
		t.Fatalf("export: %d", st)
	}
	zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if len(zr.File) != 1 {
		t.Fatalf("entries = %d", len(zr.File))
	}
	zf, _ := zr.Open("project.json")
	doc, _ := io.ReadAll(zf)
	zf.Close()

	_, root := secondInstance(t)
	nested := zipWith(t, map[string]string{"web-export/project.json": string(doc)})
	st, body := importForm(t, root, nested, map[string]string{"dry_run": "1"})
	if st != 200 || !strings.Contains(string(body), `"issues":{"created":1`) {
		t.Fatalf("nested: %d %s", st, body)
	}
}
