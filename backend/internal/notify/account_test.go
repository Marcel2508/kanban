package notify

import (
	"kanban/internal/domain"
	"regexp"
	"strings"
	"testing"
)

// Every account e-mail renders completely in both languages: no broken format verbs, no sentence
// glued to the previous one, the right form of address (German: "du" for the team, "Sie" for
// customers), and the link, name and app name in it.
func TestAccountMails(t *testing.T) {
	const link = "https://kanban.test/set-password?token=abc"
	cid := int64(3)
	glued := regexp.MustCompile(`[a-z][.!?]\p{Lu}`)
	duWords := regexp.MustCompile(`\b(du|dich|dir|dein|deinem|Wähle)\b`)
	sieWords := regexp.MustCompile(`\b(Sie|Ihr|Ihnen|Ihrem|Wählen)\b`)
	for _, lang := range []string{"de", "en"} {
		team := &domain.User{Name: "Nina Neu", Username: "nina", Email: "nina@example.com", Lang: lang}
		customer := &domain.User{Name: "Carl Kunde", Username: "carl", Email: "carl@customer.test", Lang: lang, CustomerID: &cid, CustomerName: "Acme"}
		cases := []struct {
			name     string
			to       *domain.User
			send     func(s *Service)
			want     []string
			customer bool
		}{
			{"team invite", team, func(s *Service) { s.Invite(team, "Alex Admin", "", link) }, []string{"Alex Admin", "(nina)"}, false},
			{"customer invite", customer, func(s *Service) { s.Invite(customer, "Alex Admin", "Acme", link) }, []string{"Alex Admin", "Acme"}, true},
			{"customer invite without company", customer, func(s *Service) { s.Invite(customer, "Alex Admin", "", link) }, []string{"Alex Admin"}, true},
			{"team reset requested", team, func(s *Service) { s.PasswordReset(team, "", link) }, nil, false},
			{"customer reset requested", customer, func(s *Service) { s.PasswordReset(customer, "", link) }, nil, true},
			{"team reset by admin", team, func(s *Service) { s.PasswordReset(team, "Alex Admin", link) }, []string{"Alex Admin"}, false},
			{"customer reset by admin", customer, func(s *Service) { s.PasswordReset(customer, "Alex Admin", link) }, []string{"Alex Admin"}, true},
		}
		for _, c := range cases {
			f := newFixture(t)
			c.send(f.svc)
			if len(f.out.msgs) != 1 {
				t.Fatalf("%s/%s: %d mails", lang, c.name, len(f.out.msgs))
			}
			m := f.out.msgs[0]
			text := m.Subject + "\n" + m.Body
			for _, w := range append([]string{link, c.to.Name, "Kanban"}, c.want...) {
				if !strings.Contains(text, w) {
					t.Errorf("%s/%s: %q missing in\n%s", lang, c.name, w, text)
				}
			}
			if strings.Contains(text, "%!") || glued.MatchString(strings.ReplaceAll(m.Body, link, "")) {
				t.Errorf("%s/%s: badly formatted:\n%s", lang, c.name, text)
			}
			// the HTML version: the same text, the link as button and written out, nothing unescaped
			for _, w := range append([]string{`href="` + link + `"`, ">" + link + "</a>", c.to.Name, "Kanban"}, c.want...) {
				if !strings.Contains(m.HTML, w) {
					t.Errorf("%s/%s: %q missing in the HTML", lang, c.name, w)
				}
			}
			if strings.Count(m.HTML, `href="`+link+`"`) != 2 || strings.Contains(m.HTML, "ZgotmplZ") {
				t.Errorf("%s/%s: button and written-out link expected:\n%s", lang, c.name, m.HTML)
			}
			if m.To != c.to.Email {
				t.Errorf("%s/%s: to %q", lang, c.name, m.To)
			}
			if lang == "de" {
				for _, part := range []string{m.Body, m.HTML} {
					if c.customer && duWords.MatchString(part) || !c.customer && sieWords.MatchString(part) {
						t.Errorf("de/%s: wrong form of address:\n%s", c.name, part)
					}
				}
			}
		}
	}
}

// Names in account e-mails are escaped in the HTML version.
func TestAccountMailEscapesHTML(t *testing.T) {
	f := newFixture(t)
	u := &domain.User{Name: `<b>Eve</b>`, Username: "eve", Email: "eve@example.com", Lang: "en"}
	f.svc.Invite(u, `<script>x</script>`, "", "https://kanban.test/set-password?token=abc")
	m := f.out.msgs[0]
	if strings.Contains(m.HTML, "<b>Eve") || strings.Contains(m.HTML, "<script>") || !strings.Contains(m.HTML, "&lt;b&gt;Eve") {
		t.Fatalf("not escaped:\n%s", m.HTML)
	}
}
