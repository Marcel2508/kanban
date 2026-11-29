package app

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

// multipartPost uploads files with a plain POST (no cookie, no token, no CSRF header),
// as `curl -F file=@…` does.
func multipartPost(t *testing.T, url string, files map[string]string) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, content := range files {
		fw, _ := mw.CreateFormFile("file", name)
		fw.Write([]byte(content))
	}
	mw.Close()
	res, err := http.Post(url, mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

type mcpAttachment struct {
	ID         int64  `json:"id"`
	Filename   string `json:"filename"`
	Mime       string `json:"mime"`
	Size       int64  `json:"size"`
	UploadedBy string `json:"uploaded_by"`
	URL        string `json:"url"`
}

type mcpIssueFiles struct {
	Comments []struct {
		ID       int64  `json:"id"`
		Author   string `json:"author"`
		Body     string `json:"body"`
		EditedAt string `json:"edited_at"`
	} `json:"comments"`
	Attachments []mcpAttachment `json:"attachments"`
}

func TestMCPAttachmentTools(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "with files"})
	m := f.mcpFor(f.member)

	var up struct{ Attachment mcpAttachment }
	m.ok("upload_attachment", map[string]any{"issue_key": "web-1", "filename": "notes.md", "text": "# Hello"}, &up)
	if up.Attachment.Filename != "notes.md" || up.Attachment.Size != 7 || !strings.HasPrefix(up.Attachment.Mime, "text/") || up.Attachment.UploadedBy != "Mia" {
		t.Fatalf("text upload = %+v", up.Attachment)
	}
	png := []byte("\x89PNG\r\n\x1a\nfake")
	m.ok("upload_attachment", map[string]any{"issue_key": "WEB-1", "filename": "shot.png", "content_base64": base64.StdEncoding.EncodeToString(png)}, &up)
	if up.Attachment.Mime != "image/png" || up.Attachment.Size != int64(len(png)) {
		t.Fatalf("base64 upload = %+v", up.Attachment)
	}
	m.ok("upload_attachment", map[string]any{"issue_key": "WEB-1", "filename": "raw.bin", "mime": "application/x-thing",
		"content_base64": "data:application/octet-stream;base64," + base64.RawURLEncoding.EncodeToString([]byte{0xfb, 0xff, 0x01})}, &up)
	if up.Attachment.Size != 3 || up.Attachment.Mime != "application/x-thing" {
		t.Fatalf("data-URL upload = %+v", up.Attachment)
	}
	m.fails("upload_attachment", map[string]any{"issue_key": "WEB-1", "filename": "x.txt"}, "create_upload_link")
	m.fails("upload_attachment", map[string]any{"issue_key": "WEB-1", "filename": "x.txt", "text": "a", "content_base64": "YQ"}, "not both")
	m.fails("upload_attachment", map[string]any{"issue_key": "WEB-1", "filename": "x.txt", "content_base64": "!!!"}, "base64")

	// one-time upload link: plain multipart POST, works once
	var link struct {
		UploadURL string `json:"upload_url"`
		Example   string `json:"example"`
	}
	m.ok("create_upload_link", map[string]any{"issue_key": "WEB-1"}, &link)
	if !strings.HasPrefix(link.UploadURL, "http://kanban.test/api/uploads/") || !strings.Contains(link.Example, link.UploadURL) {
		t.Fatalf("link = %+v", link)
	}
	local := f.srv.URL + strings.TrimPrefix(link.UploadURL, "http://kanban.test")
	if st, body := multipartPost(t, local, map[string]string{"a.txt": "one", "b.log": "two"}); st != 201 || !strings.Contains(body, "b.log") {
		t.Fatalf("link upload: %d %s", st, body)
	}
	if st, _ := multipartPost(t, local, map[string]string{"c.txt": "again"}); st != 404 {
		t.Fatalf("reused link: %d, want 404", st)
	}
	if st, _ := multipartPost(t, f.srv.URL+"/api/uploads/nope", map[string]string{"c.txt": "x"}); st != 404 {
		t.Fatalf("unknown link: %d, want 404", st)
	}

	var got mcpIssueFiles
	m.ok("get_issue", map[string]any{"issue_key": "WEB-1"}, &got)
	if len(got.Attachments) != 5 || got.Attachments[0].ID == 0 {
		t.Fatalf("attachments = %+v", got.Attachments)
	}
	if d := f.issue("WEB-1"); len(d.Attachments) != 5 {
		t.Fatalf("REST sees %d attachments", len(d.Attachments))
	}

	// deleting: uploader yes, other member no, owner yes
	first := got.Attachments[0].ID
	m.ok("delete_attachment", map[string]any{"attachment_id": first}, nil)
	f.createUser("max", "member")
	other := f.mcpFor(f.login("max", testPassword))
	other.fails("delete_attachment", map[string]any{"attachment_id": got.Attachments[1].ID}, "forbidden")
	f.mcpFor(f.owner).ok("delete_attachment", map[string]any{"attachment_id": got.Attachments[1].ID}, nil)
	m.fails("delete_attachment", map[string]any{"attachment_id": first}, "not found")
	m.fails("delete_attachment", map[string]any{"attachment_id": "abc"}, "positive integer")
	if d := f.issue("WEB-1"); len(d.Attachments) != 3 {
		t.Fatalf("after delete: %d attachments", len(d.Attachments))
	}

	// viewers cannot upload or get a link; outsiders don't see the issue
	viewer := f.mcpFor(f.viewer)
	viewer.fails("upload_attachment", map[string]any{"issue_key": "WEB-1", "filename": "v.txt", "text": "v"}, "forbidden")
	viewer.fails("create_upload_link", map[string]any{"issue_key": "WEB-1"}, "forbidden")
	f.mcpFor(f.outsider).fails("create_upload_link", map[string]any{"issue_key": "WEB-1"}, "not found")
}

func TestMCPUploadLinkRechecksAccess(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "x"})
	var link struct {
		UploadURL string `json:"upload_url"`
	}
	f.mcpFor(f.member).ok("create_upload_link", map[string]any{"issue_key": "WEB-1"}, &link)
	// the member is downgraded to viewer before using the link
	f.owner.must("PUT", "/api/projects/WEB/members/"+itoa(f.uid["mia"]), map[string]any{"role": "viewer"}, 200, nil)
	local := f.srv.URL + strings.TrimPrefix(link.UploadURL, "http://kanban.test")
	if st, body := multipartPost(t, local, map[string]string{"a.txt": "one"}); st != 403 {
		t.Fatalf("link after downgrade: %d %s, want 403", st, body)
	}
}

func TestMCPCommentTools(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "talk"})
	m := f.mcpFor(f.member)
	var c struct {
		CommentID int64 `json:"comment_id"`
	}
	m.ok("add_comment", map[string]any{"issue_key": "WEB-1", "body": "first"}, &c)
	m.ok("update_comment", map[string]any{"comment_id": c.CommentID, "body": "first, *edited*"}, nil)
	var got mcpIssueFiles
	m.ok("get_issue", map[string]any{"issue_key": "WEB-1"}, &got)
	if len(got.Comments) != 1 || got.Comments[0].Body != "first, *edited*" || got.Comments[0].ID != c.CommentID {
		t.Fatalf("comments = %+v", got.Comments)
	}
	m.fails("update_comment", map[string]any{"comment_id": c.CommentID, "body": "  "}, "required")

	// only the author edits; the owner may delete, another member may not
	owner := f.mcpFor(f.owner)
	owner.fails("update_comment", map[string]any{"comment_id": c.CommentID, "body": "hijack"}, "forbidden")
	f.mcpFor(f.viewer).fails("delete_comment", map[string]any{"comment_id": c.CommentID}, "forbidden")
	f.mcpFor(f.outsider).fails("delete_comment", map[string]any{"comment_id": c.CommentID}, "not found")
	m.ok("delete_comment", map[string]any{"comment_id": c.CommentID}, nil)
	m.fails("delete_comment", map[string]any{"comment_id": c.CommentID}, "not found")

	var c2 struct {
		CommentID int64 `json:"comment_id"`
	}
	m.ok("add_comment", map[string]any{"issue_key": "WEB-1", "body": "second"}, &c2)
	owner.ok("delete_comment", map[string]any{"comment_id": c2.CommentID}, nil)
	if d := f.issue("WEB-1"); len(d.Comments) != 0 {
		t.Fatalf("comments left: %d", len(d.Comments))
	}
}

func TestMCPReadAttachments(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "files"})
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 50)...)
	st, data := f.member.upload("/api/issues/WEB-1/attachments", map[string][]byte{
		"notes.md": []byte("# Hällo\nworld"), "shot.png": png, "blob.bin": {0, 1, 2, 3}, "empty.txt": {},
	})
	if st != 201 {
		t.Fatalf("upload %d %s", st, data)
	}
	ids := map[string]int64{}
	for _, at := range f.issue("WEB-1").Attachments {
		ids[at.Filename] = at.ID
	}
	m := f.mcpFor(f.viewer) // reading needs no edit rights

	var txt struct {
		Filename string `json:"filename"`
		Content  string `json:"content"`
		Size     int64  `json:"size"`
	}
	m.ok("get_attachment", map[string]any{"attachment_id": ids["notes.md"]}, &txt)
	if txt.Content != "# Hällo\nworld" || txt.Filename != "notes.md" || txt.Size != int64(len("# Hällo\nworld")) {
		t.Fatalf("text = %+v", txt)
	}
	m.ok("get_attachment", map[string]any{"attachment_id": ids["empty.txt"]}, &txt)
	if txt.Content != "" || txt.Size != 0 {
		t.Fatalf("empty = %+v", txt)
	}
	m.fails("get_attachment", map[string]any{"attachment_id": ids["blob.bin"]}, "create_download_link")
	f.mcpFor(f.outsider).fails("get_attachment", map[string]any{"attachment_id": ids["notes.md"]}, "not found")

	// images come back as MCP image content
	r := m.rpc("tools/call", map[string]any{"name": "get_attachment", "arguments": map[string]any{"attachment_id": ids["shot.png"]}})
	var res struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Data     string `json:"data"`
			MimeType string `json:"mimeType"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	mustJSON(t, r.Result, &res)
	if res.IsError || len(res.Content) != 2 || res.Content[1].Type != "image" || res.Content[1].MimeType != "image/png" ||
		res.Content[1].Data != base64.StdEncoding.EncodeToString(png) || !strings.Contains(res.Content[0].Text, "shot.png") {
		t.Fatalf("image result = %+v", res)
	}

	// download link: plain GET, works once, viewers may use it, outsiders can't get one
	var link struct {
		DownloadURL string `json:"download_url"`
		Filename    string `json:"filename"`
		Example     string `json:"example"`
	}
	m.ok("create_download_link", map[string]any{"attachment_id": ids["blob.bin"]}, &link)
	if link.Filename != "blob.bin" || !strings.HasPrefix(link.DownloadURL, "http://kanban.test/api/downloads/") || !strings.Contains(link.Example, "curl") {
		t.Fatalf("link = %+v", link)
	}
	local := f.srv.URL + strings.TrimPrefix(link.DownloadURL, "http://kanban.test")
	get := func() (int, []byte, http.Header) {
		res, err := http.Get(local)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, b, res.Header
	}
	st, body, hdr := get()
	if st != 200 || !bytes.Equal(body, []byte{0, 1, 2, 3}) || !strings.HasPrefix(hdr.Get("Content-Disposition"), "attachment") ||
		hdr.Get("Content-Type") != "application/octet-stream" || !strings.Contains(hdr.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download: %d %q %v", st, body, hdr)
	}
	if st, _, _ := get(); st != 404 {
		t.Fatalf("reused download link: %d", st)
	}
	f.mcpFor(f.outsider).fails("create_download_link", map[string]any{"attachment_id": ids["blob.bin"]}, "not found")

	// an upload link is not a download link (and vice versa)
	var up struct {
		UploadURL string `json:"upload_url"`
	}
	f.mcpFor(f.member).ok("create_upload_link", map[string]any{"issue_key": "WEB-1"}, &up)
	tok := up.UploadURL[strings.LastIndexByte(up.UploadURL, '/')+1:]
	if res, _ := http.Get(f.srv.URL + "/api/downloads/" + tok); res.StatusCode != 404 {
		t.Fatalf("upload link used for download: %d", res.StatusCode)
	}
}

func TestMCPDownloadLinkRechecksAccess(t *testing.T) {
	f := newFixture(t)
	f.createIssue(f.member, map[string]any{"title": "x"})
	f.member.upload("/api/issues/WEB-1/attachments", map[string][]byte{"a.txt": []byte("secret")})
	id := f.issue("WEB-1").Attachments[0].ID
	var link struct {
		DownloadURL string `json:"download_url"`
	}
	f.mcpFor(f.viewer).ok("create_download_link", map[string]any{"attachment_id": id}, &link)
	f.owner.must("DELETE", "/api/projects/WEB/members/"+itoa(f.uid["vic"]), nil, 200, nil)
	res, err := http.Get(f.srv.URL + strings.TrimPrefix(link.DownloadURL, "http://kanban.test"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 404 || strings.Contains(string(b), "secret") {
		t.Fatalf("link after removal: %d %s", res.StatusCode, b)
	}
}
