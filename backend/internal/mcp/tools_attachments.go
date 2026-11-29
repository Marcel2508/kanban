package mcp

// Tools that read, upload and delete attachments. Small files travel inline (text, base64,
// images as MCP image content); files on the agent's disk go through one-time upload and
// download links and curl, so their bytes never pass through the model.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"kanban/internal/domain"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"unicode/utf8"
)

var toolUploadAttachment = tool{
	Name: "upload_attachment", Title: "Upload attachment",
	Description: "Attaches a file to an issue, sent inline: either `text` (plain text such as Markdown, CSV, logs, SVG) " +
		"or `content_base64` (any file, base64-encoded). Meant for small or generated files; for a file on your disk, " +
		"use create_upload_link and upload it with curl instead.",
	Schema: obj([]string{"issue_key", "filename"}, map[string]any{
		"issue_key":      p("string", "Issue key, e.g. WEB-42"),
		"filename":       p("string", "File name including extension, e.g. report.pdf"),
		"text":           p("string", "File content as text (UTF-8)"),
		"content_base64": p("string", "File content, base64-encoded (standard or URL alphabet, padding optional)"),
		"mime":           p("string", "MIME type, e.g. image/png (default: derived from the file name)"),
	}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		name, err := a.req("filename")
		if err != nil {
			return nil, err
		}
		text, hasText := a[`text`].(string)
		b64, _ := a.str("content_base64")
		var data []byte
		switch {
		case hasText && b64 != "":
			return nil, errors.New("send either text or content_base64, not both")
		case hasText:
			data = []byte(text)
		case b64 != "":
			if data, err = decodeBase64(b64); err != nil {
				return nil, errors.New("content_base64 is not valid base64")
			}
		default:
			return nil, errors.New("text or content_base64 is required (for a file on disk use create_upload_link)")
		}
		mt, _ := a.str("mime")
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, quoteEscaper.Replace(name)))
		if mt != "" {
			h.Set("Content-Type", mt)
		}
		fw, err := mw.CreatePart(h)
		if err != nil {
			return nil, err
		}
		fw.Write(data)
		mw.Close()
		var created []domain.Attachment
		if err := c.apiRaw("POST", "/issues/"+url.PathEscape(key)+"/attachments", mw.FormDataContentType(), &buf, &created); err != nil {
			return nil, err
		}
		if len(created) == 0 {
			return nil, errors.New("nothing was stored")
		}
		at := created[0]
		return map[string]any{"issue_key": strings.ToUpper(key), "attachment": attachmentView(c, at)}, nil
	},
}

var toolCreateUploadLink = tool{
	Name: "create_upload_link", Title: "Create upload link",
	Description: "Returns a one-time URL for uploading files from your disk to an issue (valid 15 minutes, works once, " +
		"acts as you). Upload with: curl -sS -F \"file=@/path/to/file\" <upload_url> (repeat -F file=@… for several files " +
		"in the same request). The response lists the stored attachments.",
	Schema: obj([]string{"issue_key"}, map[string]any{"issue_key": p("string", "Issue key, e.g. WEB-42")}),
	Run: func(c *session, a args) (any, error) {
		key, err := a.req("issue_key")
		if err != nil {
			return nil, err
		}
		var out struct {
			Path        string `json:"path"`
			IssueKey    string `json:"issue_key"`
			ExpiresAt   string `json:"expires_at"`
			MaxUploadMB int64  `json:"max_upload_mb"`
		}
		if err := c.api("POST", "/issues/"+url.PathEscape(key)+"/upload-link", nil, &out); err != nil {
			return nil, err
		}
		u := c.b.AppURL() + out.Path
		return map[string]any{
			"issue_key":     out.IssueKey,
			"upload_url":    u,
			"expires_at":    out.ExpiresAt,
			"max_upload_mb": out.MaxUploadMB,
			"example":       fmt.Sprintf(`curl -sS -F "file=@/path/to/file" %s`, u),
		}, nil
	},
}

var toolDeleteAttachment = tool{
	Name: "delete_attachment", Title: "Delete attachment", Destructive: true,
	Description: "Deletes an attachment. Allowed for its uploader and for project owners. Cannot be undone. Attachment ids are listed by get_issue.",
	Schema:      obj([]string{"attachment_id"}, map[string]any{"attachment_id": p("integer", "Attachment id (from get_issue)")}),
	Run: func(c *session, a args) (any, error) {
		id, err := a.id("attachment_id")
		if err != nil {
			return nil, err
		}
		if err := c.api("DELETE", fmt.Sprintf("/attachments/%d", id), nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": id}, nil
	},
}

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", "")

// decodeBase64 accepts standard and URL-safe base64, with or without padding and line breaks.
func decodeBase64(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if i := strings.Index(s, ";base64,"); strings.HasPrefix(s, "data:") && i > 0 {
		s = s[i+len(";base64,"):]
	}
	s = strings.TrimRight(s, "=")
	if strings.ContainsAny(s, "-_") {
		return base64.RawURLEncoding.DecodeString(s)
	}
	return base64.RawStdEncoding.DecodeString(s)
}

// attachmentView is the agent-facing form of an attachment.
func attachmentView(c *session, at domain.Attachment) map[string]any {
	return map[string]any{
		"id":          at.ID,
		"filename":    at.Filename,
		"mime":        at.Mime,
		"size":        at.Size,
		"uploaded_by": at.UserName,
		"created_at":  at.CreatedAt,
		"url":         fmt.Sprintf("%s/api/attachments/%d", c.b.AppURL(), at.ID),
	}
}

// Inline read limits for get_attachment.
const (
	maxInlineText  = 512 << 10
	maxInlineImage = 5 << 20
)

// inlineImages are the image types MCP clients can display.
var inlineImages = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

var toolGetAttachment = tool{
	Name: "get_attachment", Title: "Read attachment", ReadOnly: true,
	Description: "Returns an attachment's content: text files (up to 512 KB) as text, images (PNG, JPEG, GIF, WebP up to 5 MB) " +
		"as an image you can look at. For other or larger files use create_download_link. Attachment ids are listed by get_issue.",
	Schema: obj([]string{"attachment_id"}, map[string]any{"attachment_id": p("integer", "Attachment id (from get_issue)")}),
	Run: func(c *session, a args) (any, error) {
		id, err := a.id("attachment_id")
		if err != nil {
			return nil, err
		}
		data, total, name, err := c.apiFile(id, maxInlineImage)
		if err != nil {
			return nil, err
		}
		meta := map[string]any{"attachment_id": id, "filename": name, "size": total}
		tooLarge := func(kind string, limit int64) error {
			return fmt.Errorf("%s is too large to read inline (%d bytes, limit %d); use create_download_link", kind, total, limit)
		}
		if mt := http.DetectContentType(data); inlineImages[mt] {
			if total > maxInlineImage {
				return nil, tooLarge("image", maxInlineImage)
			}
			meta["mime"] = mt
			text, _ := json.Marshal(meta)
			return toolContent{
				{"type": "text", "text": string(text)},
				{"type": "image", "data": base64.StdEncoding.EncodeToString(data), "mimeType": mt},
			}, nil
		}
		if !utf8.Valid(data[:validPrefix(data)]) || bytes.IndexByte(data, 0) >= 0 {
			return nil, fmt.Errorf("%q is a binary file; use create_download_link to fetch it", name)
		}
		if total > maxInlineText {
			return nil, tooLarge("text file", maxInlineText)
		}
		meta["content"] = string(data)
		return meta, nil
	},
}

// validPrefix cuts a possibly truncated trailing UTF-8 sequence off a partial read.
func validPrefix(b []byte) int {
	n := len(b)
	for i := 0; i < utf8.UTFMax && n > 0; i++ {
		if r, size := utf8.DecodeLastRune(b[:n]); r != utf8.RuneError || size != 1 {
			break
		}
		n--
	}
	return n
}

var toolCreateDownloadLink = tool{
	Name: "create_download_link", Title: "Create download link",
	Description: "Returns a one-time URL for downloading an attachment to your disk (valid 15 minutes, works once, acts as you). " +
		"Download with: curl -sS -o <file> <download_url>. Attachment ids are listed by get_issue.",
	Schema: obj([]string{"attachment_id"}, map[string]any{"attachment_id": p("integer", "Attachment id (from get_issue)")}),
	Run: func(c *session, a args) (any, error) {
		id, err := a.id("attachment_id")
		if err != nil {
			return nil, err
		}
		var out struct {
			Path      string `json:"path"`
			ExpiresAt string `json:"expires_at"`
			Filename  string `json:"filename"`
			Size      int64  `json:"size"`
		}
		if err := c.api("POST", fmt.Sprintf("/attachments/%d/download-link", id), nil, &out); err != nil {
			return nil, err
		}
		u := c.b.AppURL() + out.Path
		return map[string]any{
			"attachment_id": id,
			"filename":      out.Filename,
			"size":          out.Size,
			"download_url":  u,
			"expires_at":    out.ExpiresAt,
			"example":       fmt.Sprintf(`curl -sS -o %q %s`, out.Filename, u),
		}, nil
	},
}
