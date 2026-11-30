package mail

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"time"
)

// Message is an e-mail: a plain-text body and, optionally, an HTML version of it
// (sent as multipart/alternative; clients show the HTML part, plain-text clients the body).
type Message struct {
	To      string
	Subject string
	Body    string
	HTML    string
}

// render builds the RFC 5322 message: encoded subject, quoted-printable UTF-8 body, CRLF
// line endings. appName is used as From display name when the address has none.
// Header values never contain CR/LF (no header injection).
func render(appName string, from *mail.Address, msg Message, now time.Time) []byte {
	if from.Name == "" {
		from = &mail.Address{Name: appName, Address: from.Address}
	}
	domain := "localhost"
	if i := strings.LastIndex(from.Address, "@"); i >= 0 {
		domain = from.Address[i+1:]
	}
	var b bytes.Buffer
	h := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, headerSafe(v)) }
	h("From", from.String())
	h("To", msg.To)
	// Q-encoding also encodes control characters, so a subject cannot inject headers.
	h("Subject", mime.QEncoding.Encode("utf-8", msg.Subject))
	h("Date", now.Format(time.RFC1123Z))
	h("Message-ID", fmt.Sprintf("<%s@%s>", randomHex(12), domain))
	h("MIME-Version", "1.0")
	h("Auto-Submitted", "auto-generated")
	if msg.HTML == "" {
		writePart(&b, "text/plain", msg.Body)
		return b.Bytes()
	}
	boundary := "=_" + randomHex(16) // "=_" never occurs in quoted-printable output
	h("Content-Type", `multipart/alternative; boundary="`+boundary+`"`)
	b.WriteString("\r\n")
	for _, p := range []struct{ ctype, body string }{{"text/plain", msg.Body}, {"text/html", msg.HTML}} {
		b.WriteString("--" + boundary + "\r\n")
		writePart(&b, p.ctype, p.body)
		b.WriteString("\r\n")
	}
	b.WriteString("--" + boundary + "--\r\n")
	return b.Bytes()
}

// writePart writes the content headers, a blank line and the quoted-printable UTF-8 body
// with CRLF line endings.
func writePart(b *bytes.Buffer, ctype, body string) {
	fmt.Fprintf(b, "Content-Type: %s; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", ctype)
	qp := quotedprintable.NewWriter(b)
	qp.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")))
	qp.Close()
}

// headerSafe removes CR and LF (and other control characters except tab) from a header value.
func headerSafe(v string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, v)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
