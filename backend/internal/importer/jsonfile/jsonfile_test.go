package jsonfile

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"kanban/internal/importer"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readAttachment(t *testing.T, at importer.Attachment) string {
	t.Helper()
	if at.Fetch == nil {
		t.Fatalf("attachment %q has no Fetch", at.Filename)
	}
	rc, err := at.Fetch(context.Background())
	if err != nil {
		t.Fatalf("fetch %q: %v", at.Filename, err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	return string(b)
}

const bundleJSON = `{
  "project": {"key": "WEB", "name": "Website"},
  "statuses": [{"external_id": "todo", "name": "To do"}],
  "issues": [
    {"external_id": "1", "title": "One", "status_id": "todo", "attachments": [
      {"external_id": "a1", "filename": "notes.txt", "path": "files/notes.txt"},
      {"external_id": "a2", "filename": "passwd", "path": "../../etc/passwd"},
      {"external_id": "a3", "filename": "abs", "path": "/etc/hosts"}
    ]},
    {"external_id": "2", "title": "Two", "status_id": "todo", "parent_id": "1"},
    {"external_id": "3", "title": "Orphan", "status_id": "todo", "parent_id": "missing"}
  ],
  "links": [{"type": "relates", "source_id": "1", "target_id": "2"}, {"type": "blocks", "source_id": "1", "target_id": "nope"}]
}`

func TestReadFileResolvesAndConfinesAttachments(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "files", "notes.txt"), "hello")
	file := filepath.Join(dir, "bundle.json")
	write(t, file, bundleJSON)

	b, err := ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if b.Source != "json" || len(b.Issues) != 3 {
		t.Fatalf("bundle: source=%q issues=%d", b.Source, len(b.Issues))
	}
	atts := b.Issues[0].Attachments
	if len(atts) != 1 || atts[0].Filename != "notes.txt" {
		t.Fatalf("attachments kept: %+v", atts)
	}
	if !filepath.IsAbs(atts[0].Path) || !strings.HasPrefix(atts[0].Path, dir) {
		t.Errorf("path not resolved below the bundle dir: %q", atts[0].Path)
	}
	if got := readAttachment(t, atts[0]); got != "hello" {
		t.Errorf("content %q", got)
	}
	joined := strings.Join(b.Warnings, "\n")
	for _, want := range []string{"passwd", "abs", "unknown parent missing", "references an unknown issue"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing warning %q in %v", want, b.Warnings)
		}
	}
}

func TestSymlinkEscapeIsRefused(t *testing.T) {
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.txt"), "top secret")
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "link.txt")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	file := filepath.Join(dir, "bundle.json")
	write(t, file, `{"issues":[{"external_id":"1","title":"x","attachments":[{"filename":"link.txt","path":"link.txt"}]}]}`)
	b, err := ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rc, err := b.Issues[0].Attachments[0].Fetch(context.Background())
	if err == nil {
		data, _ := io.ReadAll(rc)
		rc.Close()
		t.Fatalf("symlink out of the import directory was followed: %q", data)
	}
}

func TestDecodeErrors(t *testing.T) {
	for name, in := range map[string]string{
		"not json":     `{`,
		"missing id":   `{"issues":[{"title":"x"}]}`,
		"duplicate id": `{"issues":[{"external_id":"1"},{"external_id":"1"}]}`,
	} {
		if _, err := Decode(strings.NewReader(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if b, err := Decode(strings.NewReader(`{"source":"trello","issues":[]}`)); err != nil || b.Source != "trello" {
		t.Errorf("explicit source: %v %+v", err, b)
	}
}

func TestDecodeEpics(t *testing.T) {
	b, err := Decode(strings.NewReader(`{
	  "issue_types": [{"name": "Story", "is_default": true}, {"name": "Epic", "icon": "epic", "is_epic": true}],
	  "issues": [
	    {"external_id": "e", "title": "Epic", "type": "Epic", "start_date": "2027-01-01", "target_date": "2027-03-31"},
	    {"external_id": "s", "title": "Story", "type": "Story", "epic_id": "e"},
	    {"external_id": "x", "title": "Lost", "epic_id": "gone"}
	  ]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(b.IssueTypes) != 2 || b.IssueTypes[0].IsEpic || !b.IssueTypes[1].IsEpic {
		t.Errorf("types: %+v", b.IssueTypes)
	}
	if e := b.Issues[0]; e.StartDate != "2027-01-01" || e.TargetDate != "2027-03-31" || e.EpicID != "" {
		t.Errorf("epic: %+v", e)
	}
	if b.Issues[1].EpicID != "e" {
		t.Errorf("member: %+v", b.Issues[1])
	}
	if !strings.Contains(strings.Join(b.Warnings, "\n"), "issue x references unknown epic gone") || len(b.Warnings) != 1 {
		t.Errorf("warnings: %v", b.Warnings)
	}
	// the new fields are optional and left out when empty (older files and tools stay valid)
	out, _ := json.Marshal(importer.Issue{ExternalID: "1"})
	for _, k := range []string{"epic_id", "start_date", "target_date"} {
		if strings.Contains(string(out), k) {
			t.Errorf("%s written for an issue without it: %s", k, out)
		}
	}
	if out, _ := json.Marshal(importer.IssueType{Name: "Task"}); strings.Contains(string(out), "is_epic") {
		t.Errorf("is_epic written for a normal type: %s", out)
	}
}

func TestDecodeSizeLimit(t *testing.T) {
	r := io.MultiReader(strings.NewReader(`{"warnings":["`), strings.NewReader(strings.Repeat("x", MaxFileBytes)), strings.NewReader(`"]}`))
	if _, err := Decode(r); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Errorf("err = %v", err)
	}
}

func TestRegisteredFlags(t *testing.T) {
	f, ok := importer.Lookup("json")
	if !ok {
		t.Fatal("json source not registered")
	}
	fs := flag.NewFlagSet("json", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	mk := f.Flags(fs)
	if err := fs.Parse(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := mk(); err == nil {
		t.Error("--file must be required")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "b.json")
	write(t, file, `{"issues":[{"external_id":"1","title":"x"}]}`)
	fs = flag.NewFlagSet("json", flag.ContinueOnError)
	mk = f.Flags(fs)
	if err := fs.Parse([]string{"--file", file}); err != nil {
		t.Fatal(err)
	}
	src, err := mk()
	if err != nil {
		t.Fatal(err)
	}
	b, err := src.Fetch(context.Background(), nil)
	if err != nil || len(b.Issues) != 1 {
		t.Errorf("Fetch: %v %+v", err, b)
	}
}

// ReadFS (project archives): attachment paths stay inside the archive, each file is used once.
func TestReadFSKeepsAttachmentsInside(t *testing.T) {
	doc := `{"project":{"key":"WEB","name":"Web"},"issues":[{"external_id":"1","title":"A","attachments":[
		{"external_id":"a","filename":"ok.png","path":"attachments/a_ok.png"},
		{"external_id":"b","filename":"up.png","path":"../secret"},
		{"external_id":"c","filename":"abs.png","path":"/etc/passwd"},
		{"external_id":"d","filename":"again.png","path":"./attachments/a_ok.png"}]}]}`
	fsys := fstest.MapFS{
		"project.json":         {Data: []byte(doc)},
		"attachments/a_ok.png": {Data: []byte("png")},
	}
	b, err := ReadFS(fsys, "project.json")
	if err != nil {
		t.Fatal(err)
	}
	ats := b.Issues[0].Attachments
	// "again.png" names the same file: each file backs one attachment only
	if len(ats) != 1 || ats[0].Filename != "ok.png" || len(b.Warnings) != 3 || !strings.Contains(b.Warnings[2], "used by another attachment") {
		t.Fatalf("attachments %+v warnings %v", ats, b.Warnings)
	}
	rc, err := ats[0].Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if string(data) != "png" {
		t.Fatalf("content %q", data)
	}
}
