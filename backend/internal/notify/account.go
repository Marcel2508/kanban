package notify

// Account e-mails: invitations (team and customer accounts) and password reset links, sent with
// the same look as the notification e-mails: a card with a short text, one button, and the link
// written out for clients that show no button.

import (
	"fmt"
	"kanban/internal/domain"
	"kanban/internal/mail"
	"log"
	"strings"
	"unicode"
	"unicode/utf8"
)

// accountTexts per language. German addresses the team with "du" and customers with "Sie": a key
// with ".team" or ".customer" wins over the plain one (see accountText).
//
//   - invite.*: lead fmt: inviter, app name, " for <customer>" (inviteFor; customers only);
//     note fmt (team): username.
//   - reset.*: asked for by the user (lead fmt: app name); resetBy.*: sent by an admin (lead fmt:
//     admin, app name).
var accountTexts = map[string]map[string]string{
	"de": {
		"hello":             "Hallo %s,",
		"helloAny":          "Hallo,",
		"fallback":          "Falls der Button nicht funktioniert, öffne diesen Link im Browser:",
		"fallback.customer": "Falls der Button nicht funktioniert, öffnen Sie diesen Link im Browser:",
		"footer":            "Diese E-Mail wurde automatisch von %s verschickt.",

		"invite.subject.team":     "Dein Zugang zu %s",
		"invite.subject.customer": "Ihr Zugang zum Kundenportal von %s",
		"invite.lead.team":        "%[1]s hat dich zu %[2]s eingeladen. Wähle ein Passwort, um loszulegen.",
		"invite.lead.customer":    "%[1]s hat Sie%[3]s zum Kundenportal von %[2]s eingeladen. Dort können Sie Tickets anlegen und ihren Stand verfolgen.",
		"invite.for":              " für %s",
		"invite.button":           "Passwort wählen",
		"invite.note.team":        "Der Link ist 14 Tage gültig. Du meldest dich mit deiner E-Mail-Adresse oder deinem Benutzernamen (%s) an.",
		"invite.note.customer":    "Der Link ist 14 Tage gültig. Sie melden sich mit Ihrer E-Mail-Adresse an.",

		"reset.subject":       "Passwort für %s zurücksetzen",
		"reset.lead.team":     "für dein Konto bei %s wurde ein neues Passwort angefordert.",
		"reset.lead.customer": "für Ihr Konto bei %s wurde ein neues Passwort angefordert.",
		"reset.button":        "Neues Passwort wählen",
		"reset.note.team":     "Der Link ist zwei Stunden gültig und kann nur einmal verwendet werden. Wenn du nichts angefordert hast, ignoriere diese E-Mail einfach: Dein Passwort bleibt, wie es ist.",
		"reset.note.customer": "Der Link ist zwei Stunden gültig und kann nur einmal verwendet werden. Wenn Sie nichts angefordert haben, ignorieren Sie diese E-Mail einfach: Ihr Passwort bleibt, wie es ist.",

		"resetBy.lead.team":     "%s hat dir einen Link geschickt, mit dem du ein neues Passwort für dein Konto bei %s wählst.",
		"resetBy.lead.customer": "%s hat Ihnen einen Link geschickt, mit dem Sie ein neues Passwort für Ihr Konto bei %s wählen.",
		"resetBy.note.team":     "Der Link ist zwei Stunden gültig und kann nur einmal verwendet werden. Bis dahin gilt dein bisheriges Passwort.",
		"resetBy.note.customer": "Der Link ist zwei Stunden gültig und kann nur einmal verwendet werden. Bis dahin gilt Ihr bisheriges Passwort.",
	},
	"en": {
		"hello":    "Hello %s,",
		"helloAny": "Hello,",
		"fallback": "If the button doesn't work, open this link in your browser:",
		"footer":   "This email was sent automatically by %s.",

		"invite.subject.team":     "Your access to %s",
		"invite.subject.customer": "Your access to the %s customer portal",
		"invite.lead.team":        "%[1]s invited you to %[2]s. Choose a password to get started.",
		"invite.lead.customer":    "%[1]s invited you to the %[2]s customer portal%[3]s. There you can open tickets and follow their progress.",
		"invite.for":              " for %s",
		"invite.button":           "Choose password",
		"invite.note.team":        "The link is valid for 14 days. You sign in with your email address or your username (%s).",
		"invite.note.customer":    "The link is valid for 14 days. You sign in with your email address.",

		"reset.subject": "Reset your %s password",
		"reset.lead":    "A new password was requested for your account at %s.",
		"reset.button":  "Choose new password",
		"reset.note":    "The link is valid for two hours and can only be used once. If you didn't ask for it, just ignore this email: your password stays as it is.",

		"resetBy.lead": "%s sent you a link to choose a new password for your account at %s.",
		"resetBy.note": "The link is valid for two hours and can only be used once. Until then your current password keeps working.",
	},
}

// accountText returns the text key for u: the team's or the customers' version, else the plain one.
func accountText(u *domain.User, key string) string {
	t, ok := accountTexts[u.Lang]
	if !ok {
		t = accountTexts["de"]
	}
	aud := ".team"
	if u.IsCustomer() {
		aud = ".customer"
	}
	if s, ok := t[key+aud]; ok {
		return s
	}
	return t[key]
}

// Invite e-mails an invitation link to a new account (auth.AccountMail).
func (svc *Service) Invite(to *domain.User, inviter, customer, link string) {
	app := svc.Site.AppName()
	var lead, note string
	if to.IsCustomer() {
		forCustomer := ""
		if customer != "" {
			forCustomer = fmt.Sprintf(accountText(to, "invite.for"), customer)
		}
		lead = fmt.Sprintf(accountText(to, "invite.lead"), inviter, app, forCustomer)
		note = accountText(to, "invite.note")
	} else {
		lead = fmt.Sprintf(accountText(to, "invite.lead"), inviter, app)
		note = fmt.Sprintf(accountText(to, "invite.note"), to.Username)
	}
	svc.accountMail(to, fmt.Sprintf(accountText(to, "invite.subject"), app), lead, accountText(to, "invite.button"), link, note)
}

// PasswordReset e-mails a password reset link (auth.AccountMail); by is the admin who sent it, ""
// when the user asked for it.
func (svc *Service) PasswordReset(to *domain.User, by, link string) {
	app := svc.Site.AppName()
	lead := fmt.Sprintf(accountText(to, "reset.lead"), app)
	note := accountText(to, "reset.note")
	if by != "" {
		lead = fmt.Sprintf(accountText(to, "resetBy.lead"), by, app)
		note = accountText(to, "resetBy.note")
	}
	svc.accountMail(to, fmt.Sprintf(accountText(to, "reset.subject"), app), lead, accountText(to, "reset.button"), link, note)
}

// accountMail queues an account e-mail to u: greeting, lead, a button to link and a note.
func (svc *Service) accountMail(u *domain.User, subject, lead, button, link, note string) {
	v := svc.baseView(u.Lang)
	greeting := accountText(u, "helloAny")
	if name := strings.TrimSpace(u.Name); name != "" {
		greeting = fmt.Sprintf(accountText(u, "hello"), name)
	}
	v.Subject = subject
	v.Preheader = upperFirst(lead)
	v.Footer = fmt.Sprintf(accountText(u, "footer"), v.AppName)
	v.Action = &actionView{Title: subject, Greeting: greeting, Lead: []string{lead}, Button: button, URL: link,
		Notes: []string{note}, Fallback: accountText(u, "fallback")}
	svc.Outbox.Enqueue(v.message(u.Email, ""))
}

// message builds the e-mail from v: the plain text (first: see renderText), and the HTML version
// when it renders.
func (v *mailView) message(to, first string) mail.Message {
	msg := mail.Message{To: to, Subject: v.Subject, Body: v.renderText(first)}
	html, err := v.renderHTML()
	if err != nil {
		log.Printf("render e-mail %q: %v", v.Subject, err) // plain text still goes out
		return msg
	}
	msg.HTML = html
	return msg
}

// upperFirst capitalizes the first letter ("für dein Konto …" follows the greeting in German,
// but starts the preview line).
func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
