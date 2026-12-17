package app

import (
	"fmt"
	"html"
	"kanban/internal/mail"
	"kanban/internal/notify"
	"kanban/internal/settings"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMailPreview writes every kind of e-mail the app sends, through the real flows, as HTML files
// into $MAIL_PREVIEW_DIR (one file per mail plus index.html), to look at them in a browser:
//
//	MAIL_PREVIEW_DIR=/tmp/mails go test -run TestMailPreview ./internal/app
//
// Mails without an HTML part are shown as their plain text. Skipped without the variable.
func TestMailPreview(t *testing.T) {
	dir := os.Getenv("MAIL_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set MAIL_PREVIEW_DIR to write the e-mail previews")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var index []string
	n := 0
	write := func(name string, msgs []mail.Message) {
		t.Helper()
		if len(msgs) == 0 {
			t.Fatalf("%s: no mail", name)
		}
		m := msgs[len(msgs)-1]
		n++
		file := fmt.Sprintf("%02d-%s.html", n, name)
		head := fmt.Sprintf(`<div style="font:13px/1.5 -apple-system,sans-serif;background:#f1f1f4;color:#333;padding:10px 16px;border-bottom:1px solid #ddd">`+
			`<b>To:</b> %s<br><b>Subject:</b> %s</div>`, html.EscapeString(m.To), html.EscapeString(m.Subject))
		body := m.HTML
		if body == "" {
			body = `<pre style="font:14px/1.5 ui-monospace,Menlo,monospace;white-space:pre-wrap;padding:16px;margin:0">` + html.EscapeString(m.Body) + `</pre>`
			head = `<!DOCTYPE html><meta charset="utf-8">` + head
		} else if i := strings.Index(strings.ToLower(body), "<body"); i >= 0 {
			if j := strings.Index(body[i:], ">"); j >= 0 {
				body = body[:i+j+1] + head + body[i+j+1:]
				head = ""
			}
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(head+body), 0o644); err != nil {
			t.Fatal(err)
		}
		// the plain-text part too, for comparison
		txt := strings.TrimSuffix(file, ".html") + ".txt"
		if err := os.WriteFile(filepath.Join(dir, txt), []byte("Subject: "+m.Subject+"\n\n"+m.Body), 0o644); err != nil {
			t.Fatal(err)
		}
		index = append(index, fmt.Sprintf(`<li><a href="%s">%s</a> (<a href="%s">text</a>) – %s</li>`, file, name, txt, html.EscapeString(m.Subject)))
	}

	s := newSupportFixture(t)
	// account e-mails: customer invitations
	drain(s.outbox)
	s.owner.must("POST", "/api/customers/"+itoa(s.acme)+"/accounts", map[string]any{"email": "dana@customer.test", "name": "Dana Doe", "lang": "en", "project": "WEB"}, 201, nil)
	write("account-invite-customer-en", drain(s.outbox))
	s.owner.must("POST", "/api/customers/"+itoa(s.acme)+"/accounts", map[string]any{"email": "dirk@customer.test", "name": "Dirk Dahl", "lang": "de", "project": "WEB"}, 201, nil)
	write("account-invite-customer-de", drain(s.outbox))

	// account e-mails of the team
	s.admin.must("POST", "/api/users", map[string]any{"email": "nina@example.com", "username": "nina", "name": "Nina Neu", "lang": "de", "access": "invite"}, 201, nil)
	write("account-invite-team-de", drain(s.outbox))
	s.admin.must("POST", "/api/users", map[string]any{"email": "noah@example.com", "username": "noah", "name": "Noah New", "lang": "en", "access": "invite"}, 201, nil)
	write("account-invite-team-en", drain(s.outbox))
	s.client().must("POST", "/api/auth/password/forgot", map[string]any{"email": "mia@example.com"}, 200, nil)
	write("account-forgot-password-team-en", drain(s.outbox))
	s.admin.must("POST", "/api/users/"+itoa(s.uid["mia"])+"/password-reset", nil, 200, nil)
	write("account-reset-by-admin-team-en", drain(s.outbox))
	s.member.must("PATCH", "/api/me", map[string]any{"lang": "de"}, 200, nil)
	s.client().must("POST", "/api/auth/password/forgot", map[string]any{"email": "mia@example.com"}, 200, nil)
	write("account-forgot-password-team-de", drain(s.outbox))
	s.client().must("POST", "/api/auth/password/forgot", map[string]any{"email": "carl@customer.test"}, 200, nil)
	write("account-forgot-password-customer-en", drain(s.outbox))
	s.member.must("PATCH", "/api/me", map[string]any{"lang": "en"}, 200, nil)

	// team notifications, sent at once
	is := s.createIssue(s.member, map[string]any{"title": "Checkout button does nothing on Safari"})
	s.owner.must("POST", "/api/issues/"+is.Key+"/watch", map[string]any{}, 200, nil)
	send := func(name string, n notify.Notification) {
		t.Helper()
		n.IssueID = is.ID
		if err := s.app.notify.Send(n); err != nil {
			t.Fatal(err)
		}
		var mine []mail.Message
		for _, m := range drain(s.outbox) {
			if m.To == "ollie@example.com" {
				mine = append(mine, m)
			}
		}
		write(name, mine)
	}
	send("team-assigned-en", notify.Notification{Kind: "assigned", ActorID: s.uid["mia"], Recipients: []int64{s.uid["ollie"]}})
	send("team-comment-en", notify.Notification{Kind: "comment", ActorID: s.uid["mia"],
		Detail: "I can reproduce it on Safari 18.\n\nThe click handler never fires, it looks like the **overlay** from the cookie banner sits on top. Could you check `z-index` in the checkout CSS?"})
	send("team-mention-en", notify.Notification{Kind: "mention", ActorID: s.uid["mia"], Recipients: []int64{s.uid["ollie"]}, Detail: "@ollie can you take a look before the release?"})
	send("team-status-en", notify.Notification{Kind: "status", ActorID: s.uid["mia"], Detail: "In Progress → Review"})
	s.owner.must("PATCH", "/api/me", map[string]any{"lang": "de"}, 200, nil)
	send("team-comment-de", notify.Notification{Kind: "comment", ActorID: s.uid["mia"], Detail: "Ist erledigt, bitte noch einmal prüfen."})

	// a bundled e-mail: several events on two issues
	if err := settings.Set(s.app.db, "email.digest_minutes", "10"); err != nil {
		t.Fatal(err)
	}
	other := s.createIssue(s.member, map[string]any{"title": "Invoices show the wrong VAT rate"})
	s.owner.must("POST", "/api/issues/"+other.Key+"/watch", map[string]any{}, 200, nil)
	for _, ev := range []notify.Notification{
		{IssueID: is.ID, Kind: "comment", ActorID: s.uid["mia"], Detail: "Pushed a fix, it's on staging."},
		{IssueID: is.ID, Kind: "status", ActorID: s.uid["mia"], Detail: "Review → Done"},
		{IssueID: other.ID, Kind: "assigned", ActorID: s.uid["admin"], Recipients: []int64{s.uid["ollie"]}},
		{IssueID: other.ID, Kind: "comment", ActorID: s.uid["admin"], Detail: "Customers in Austria are affected, see the attached invoice."},
	} {
		if err := s.app.notify.Send(ev); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.Set(s.app.db, "email.digest_minutes", "0"); err != nil {
		t.Fatal(err)
	}
	if err := s.app.notify.FlushDigests(); err != nil {
		t.Fatal(err)
	}
	var digest []mail.Message
	for _, m := range drain(s.outbox) {
		if m.To == "ollie@example.com" {
			digest = append(digest, m)
		}
	}
	write("team-digest-de", digest)

	// customer portal e-mails
	tk := s.newTicket(s.carl, "Export to Excel fails with large reports")
	write("portal-received-en", s.flushMail())
	s.member.must("POST", "/api/issues/"+tk.Key+"/comments", map[string]any{"body": "Thanks for the report! Could you send us\n\n- one of the reports that fail,\n- the **exact time** of the export?\n\nThen we can reproduce it.", "visibility": "external"}, 201, nil)
	write("portal-reply-en", s.flushMail())
	s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"lane_id": s.waiting.ID}, 200, nil)
	write("portal-waiting-en", s.flushMail())
	s.member.must("PATCH", "/api/issues/"+tk.Key, map[string]any{"lane_id": s.lanes[3].ID}, 200, nil)
	write("portal-done-en", s.flushMail())

	page := `<!DOCTYPE html><meta charset="utf-8"><title>E-mails</title><body style="font:15px/1.6 -apple-system,sans-serif;padding:24px"><h1>E-mails</h1><ul>` +
		strings.Join(index, "\n") + `</ul>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d e-mails in %s", n, dir)
}
