package app

import (
	"bytes"
	"io"
	"kanban/internal/domain"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestComments(t *testing.T) {
	f := newFixture(t)
	is := f.createIssue(f.owner, map[string]any{"title": "x"})

	var c domain.Comment
	f.member.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "  hello @vic and @otto and @nobody  "}, 201, &c)
	if c.Body != "hello @vic and @otto and @nobody" || c.UserName != "Mia" {
		t.Fatalf("comment = %+v", c)
	}
	if code, _ := f.member.do("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "  "}); code != 400 {
		t.Fatalf("empty comment: %d", code)
	}

	d := f.issue(is.Key)
	// Commenter and mentioned project member watch; non-members are ignored.
	if !containsID(d.WatcherIDs, f.uid["mia"]) || !containsID(d.WatcherIDs, f.uid["vic"]) || containsID(d.WatcherIDs, f.uid["otto"]) {
		t.Fatalf("watchers = %v", d.WatcherIDs)
	}
	if d.CommentCount != 1 || len(d.Comments) != 1 || d.Activities[0].Action != "commented" {
		t.Fatalf("detail: count %d, activity %+v", d.CommentCount, d.Activities[0])
	}

	// Only the author edits; author or owner deletes.
	if code, _ := f.owner.do("PATCH", "/api/comments/"+itoa(c.ID), map[string]any{"body": "x"}); code != 403 {
		t.Fatalf("owner edits foreign comment: %d", code)
	}
	f.member.must("PATCH", "/api/comments/"+itoa(c.ID), map[string]any{"body": "edited"}, 200, nil)
	if d := f.issue(is.Key); d.Comments[0].Body != "edited" {
		t.Fatalf("body after edit = %q", d.Comments[0].Body)
	}
	if code, _ := f.member.do("PATCH", "/api/comments/"+itoa(c.ID), map[string]any{"body": ""}); code != 400 {
		t.Fatalf("edit to empty: %d", code)
	}
	var c2 domain.Comment
	f.owner.must("POST", "/api/issues/"+is.Key+"/comments", map[string]any{"body": "owner"}, 201, &c2)
	if code, _ := f.member.do("DELETE", "/api/comments/"+itoa(c2.ID), nil); code != 403 {
		t.Fatalf("member deletes owner's comment: %d", code)
	}
	f.owner.must("DELETE", "/api/comments/"+itoa(c.ID), nil, 200, nil)
	f.owner.must("DELETE", "/api/comments/"+itoa(c2.ID), nil, 200, nil)
	if code, _ := f.owner.do("DELETE", "/api/comments/"+itoa(c2.ID), nil); code != 404 {
		t.Fatalf("delete twice: %d", code)
	}
}

func TestMentionParsing(t *testing.T) {
	f := newFixture(t)
	f.admin.must("PATCH", "/api/users/"+itoa(f.uid["ollie"]), map[string]any{"is_active": false}, 200, nil)
	cases := []struct {
		body string
		want []string
	}{
		{"@mia", []string{"mia"}},
		{"hey @MIA.", []string{"mia"}},                // case-insensitive, trailing dot trimmed
		{"(@mia) and @mia again", []string{"mia"}},    // deduplicated
		{"mail mia@example.com", nil},                 // e-mail address is not a mention
		{"@@mia", nil},                                // double @
		{"@otto is not a member", nil},                // non-member
		{"@ollie is deactivated", nil},                // inactive
		{"@admin and @vic", []string{"admin", "vic"}}, // admin and viewer are members
		{"`code` @x", nil},                            // too short / unknown
	}
	for _, tc := range cases {
		ids := f.app.issues.MentionedUsers(f.pid, tc.body)
		var got []string
		for _, id := range ids {
			for name, uid := range f.uid {
				if uid == id {
					got = append(got, name)
				}
			}
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q → %v, want %v", tc.body, got, tc.want)
		}
	}
}

func TestAttachments(t *testing.T) {
	f := newFixture(t) // MaxUploadMB = 1
	is := f.createIssue(f.member, map[string]any{"title": "x"})

	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	code, data := f.member.upload("/api/issues/"+is.Key+"/attachments", map[string][]byte{
		"shot.png":        png,
		`..\..\evil.html`: []byte("<script>alert(1)</script>"),
		"notes.txt":       []byte("plain text"),
	})
	if code != 201 {
		t.Fatalf("upload: %d %s", code, data)
	}
	var ats []domain.Attachment
	mustJSON(t, data, &ats)
	if len(ats) != 3 {
		t.Fatalf("uploaded %d", len(ats))
	}
	byName := map[string]domain.Attachment{}
	for _, a := range ats {
		byName[a.Filename] = a
		if strings.ContainsAny(a.Filename, `/\`) {
			t.Errorf("path not stripped: %q", a.Filename)
		}
	}
	if byName["shot.png"].Mime != "image/png" || byName["notes.txt"].Mime != "text/plain" || byName["shot.png"].Size != int64(len(png)) {
		t.Fatalf("mime/size = %+v", byName)
	}
	if len(attachmentFilesOnDisk(t, f.tenv)) != 3 {
		t.Fatal("files not stored")
	}

	get := func(c *client, id int64, query string) (int, map[string]string, []byte) {
		res := c.raw("GET", "/api/attachments/"+itoa(id)+query, nil, "")
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		h := map[string]string{}
		for _, k := range []string{"Content-Type", "Content-Disposition", "Content-Security-Policy"} {
			h[k] = res.Header.Get(k)
		}
		return res.StatusCode, h, b
	}

	// Inline image: served with its type.
	code, h, body := get(f.viewer, byName["shot.png"].ID, "?inline=1")
	if code != 200 || h["Content-Type"] != "image/png" || !strings.HasPrefix(h["Content-Disposition"], "inline") || !bytes.Equal(body, png) {
		t.Fatalf("inline png: %d %v", code, h)
	}
	if !strings.Contains(h["Content-Security-Policy"], "sandbox") {
		t.Fatalf("no sandbox CSP: %v", h)
	}
	// Default is a download.
	if _, h, _ = get(f.viewer, byName["shot.png"].ID, ""); !strings.HasPrefix(h["Content-Disposition"], "attachment") || h["Content-Type"] != "application/octet-stream" {
		t.Fatalf("download headers: %v", h)
	}
	// Unsafe types are never served inline.
	var htmlID int64
	for _, a := range ats {
		if strings.HasSuffix(a.Filename, ".html") {
			htmlID = a.ID
		}
	}
	if _, h, _ = get(f.viewer, htmlID, "?inline=1"); !strings.HasPrefix(h["Content-Disposition"], "attachment") || h["Content-Type"] != "application/octet-stream" {
		t.Fatalf("html inline headers: %v", h)
	}
	// Outsiders get 404.
	if code, _, _ = get(f.outsider, byName["notes.txt"].ID, ""); code != 404 {
		t.Fatalf("outsider download: %d", code)
	}

	// Size limit (1 MB in tests).
	code, data = f.member.upload("/api/issues/"+is.Key+"/attachments", map[string][]byte{"big.bin": bytes.Repeat([]byte("a"), 1<<20+10)})
	if code != 413 || errCode(data) != "too_large" {
		t.Fatalf("oversized upload: %d %s", code, data)
	}
	if n := len(attachmentFilesOnDisk(t, f.tenv)); n != 3 {
		t.Fatalf("oversized upload left files: %d", n)
	}
	// Non-multipart / no file.
	if code, _ := f.member.do("POST", "/api/issues/"+is.Key+"/attachments", map[string]any{}); code != 400 {
		t.Fatalf("json upload: %d", code)
	}

	// Delete: uploader or owner only; file is removed from disk; activity logged.
	if code, _ := f.viewer.do("DELETE", "/api/attachments/"+itoa(byName["notes.txt"].ID), nil); code != 403 {
		t.Fatalf("viewer delete: %d", code)
	}
	f.member.must("DELETE", "/api/attachments/"+itoa(byName["notes.txt"].ID), nil, 200, nil)
	if n := len(attachmentFilesOnDisk(t, f.tenv)); n != 2 {
		t.Fatalf("files after delete: %d", n)
	}
	d := f.issue(is.Key)
	if d.AttachmentCount != 2 || d.Activities[0].Action != "detached" || d.Activities[0].OldValue != "notes.txt" {
		t.Fatalf("after delete: count %d activity %+v", d.AttachmentCount, d.Activities[0])
	}

	// Deleting the issue removes remaining files.
	f.member.must("DELETE", "/api/issues/"+is.Key, nil, 200, nil)
	if n := len(attachmentFilesOnDisk(t, f.tenv)); n != 0 {
		t.Fatalf("files after issue delete: %d", n)
	}
}

func TestSubtaskAttachmentsRemovedWithParent(t *testing.T) {
	f := newFixture(t)
	p := f.createIssue(f.member, map[string]any{"title": "p"})
	s := f.createIssue(f.member, map[string]any{"title": "s", "parent_id": p.ID})
	if code, _ := f.member.upload("/api/issues/"+s.Key+"/attachments", map[string][]byte{"a.txt": []byte("a")}); code != 201 {
		t.Fatal("upload failed")
	}
	f.member.must("DELETE", "/api/issues/"+p.Key, nil, 200, nil)
	if n := len(attachmentFilesOnDisk(t, f.tenv)); n != 0 {
		t.Fatalf("subtask files left: %d", n)
	}
}
