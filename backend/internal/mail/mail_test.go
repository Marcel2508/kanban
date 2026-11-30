package mail

import (
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
)

func TestMailBuild(t *testing.T) {
	m := New(func() Settings { return Settings{AppName: "Kanban", From: "k@example.com"} })
	from, _ := mail.ParseAddress("k@example.com")
	raw := m.Build(from, Message{To: "u@example.com", Subject: "[WEB-1] Größe – ✓ done", Body: "Zeile 1 äöü\nZeile 2 " + strings.Repeat("x", 120)})

	if !strings.Contains(string(raw), "\r\n\r\n") {
		t.Fatal("no CRLF header/body separator")
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	subj, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subj != "[WEB-1] Größe – ✓ done" {
		t.Fatalf("subject = %q (%v), raw %q", subj, err, msg.Header.Get("Subject"))
	}
	fromHdr, err := mail.ParseAddress(msg.Header.Get("From"))
	if err != nil || fromHdr.Name != "Kanban" || fromHdr.Address != "k@example.com" {
		t.Fatalf("from = %+v (%v)", fromHdr, err)
	}
	for k, v := range map[string]string{
		"To": "u@example.com", "MIME-Version": "1.0", "Content-Type": "text/plain; charset=utf-8",
		"Content-Transfer-Encoding": "quoted-printable", "Auto-Submitted": "auto-generated",
	} {
		if got := msg.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if id := msg.Header.Get("Message-Id"); !strings.HasSuffix(id, "@example.com>") {
		t.Errorf("Message-ID = %q", id)
	}
	body, _ := io.ReadAll(quotedprintable.NewReader(msg.Body))
	want := "Zeile 1 äöü\r\nZeile 2 " + strings.Repeat("x", 120)
	if string(body) != want {
		t.Fatalf("body = %q", body)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Fatal("line exceeds SMTP limit")
		}
	}
}

func TestMailBuildMultipart(t *testing.T) {
	m := New(func() Settings { return Settings{AppName: "Kanban", From: "k@example.com"} })
	from, _ := mail.ParseAddress("k@example.com")
	raw := m.Build(from, Message{To: "u@example.com", Subject: "s", Body: "Text äö", HTML: `<p style="color:#123456">HTML äö</p>`})
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	mt, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/alternative" || params["boundary"] == "" {
		t.Fatalf("content-type %q (%v)", msg.Header.Get("Content-Type"), err)
	}
	r := multipart.NewReader(msg.Body, params["boundary"])
	var got []string
	for {
		p, err := r.NextPart() // decodes quoted-printable
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		got = append(got, p.Header.Get("Content-Type")+"|"+string(b))
	}
	want := []string{"text/plain; charset=utf-8|Text äö", `text/html; charset=utf-8|<p style="color:#123456">HTML äö</p>`}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("parts %q", got)
	}
}
