package mcp

// Tools that upload and delete attachments. Small files can be sent inline (text or
// base64); files on the agent's disk go through a one-time upload link and curl, so
// their bytes never pass through the model.

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"kanban/internal/domain"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"strings"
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
