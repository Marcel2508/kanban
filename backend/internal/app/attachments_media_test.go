package app

import (
	"io"
	"kanban/internal/domain"
	"net/http"
	"strings"
	"testing"
)

// Video and audio attachments are served inline (sandboxed, with range requests for seeking),
// so the attachment viewer can play them; without ?inline=1 they stay downloads.
func TestAttachmentMediaInline(t *testing.T) {
	f := newFixture(t)
	is := f.createIssue(f.member, map[string]any{"title": "media"})
	mp4 := append([]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), make([]byte, 4000)...)
	code, data := f.member.upload("/api/issues/"+is.Key+"/attachments", map[string][]byte{"clip.mp4": mp4, "voice.mp3": []byte("ID3\x03\x00\x00\x00\x00\x00\x00audio")})
	if code != 201 {
		t.Fatalf("upload: %d %s", code, data)
	}
	var ats []domain.Attachment
	mustJSON(t, data, &ats)
	for _, a := range ats {
		want := map[string]string{"clip.mp4": "video/mp4", "voice.mp3": "audio/mpeg"}[a.Filename]
		if a.Mime != want {
			t.Fatalf("%s: mime %q, want %q", a.Filename, a.Mime, want)
		}
		res := f.viewer.raw("GET", "/api/attachments/"+itoa(a.ID)+"?inline=1", nil, "")
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != want || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "inline") ||
			!strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("%s inline: %d %v", a.Filename, res.StatusCode, res.Header)
		}
		res = f.viewer.raw("GET", "/api/attachments/"+itoa(a.ID), nil, "")
		res.Body.Close()
		if !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
			t.Fatalf("%s download: %v", a.Filename, res.Header)
		}
	}
	// Seeking in a video needs range requests.
	var clip domain.Attachment
	for _, a := range ats {
		if a.Filename == "clip.mp4" {
			clip = a
		}
	}
	req, _ := http.NewRequest("GET", f.srv.URL+"/api/attachments/"+itoa(clip.ID)+"?inline=1", nil)
	req.Header.Set("Range", "bytes=100-199")
	res, err := f.viewer.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 206 || len(b) != 100 {
		t.Fatalf("range: %d, %d bytes", res.StatusCode, len(b))
	}
}
