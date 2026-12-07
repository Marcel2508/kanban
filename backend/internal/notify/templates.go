package notify

// mailTexts are the notification e-mail texts per user language (user-facing, so they stay
// German and English like the UI).
//
//   - assigned, status, comment, mention: "<actor> did X to <issue key>" (fmt: actor, key;
//     status also gets "old → new"); the first line of a single-event e-mail.
//   - do.<kind>: the same event without the issue key, shown under the issue (fmt: actor).
//   - digestOne / digestMany / digestIntro: bundled e-mails.
var mailTexts = map[string]map[string]string{
	"de": {
		"assigned":           "%s hat dir %s zugewiesen",
		"status":             "%s hat den Status von %s geändert: %s",
		"comment":            "%s hat %s kommentiert",
		"mention":            "%s hat dich in %s erwähnt",
		"customer_ticket":    "%s hat die Kundenanfrage %s erstellt",
		"do.customer_ticket": "%s hat die Kundenanfrage erstellt",
		"do.assigned":        "%s hat dir das Ticket zugewiesen",
		"do.status":          "%s hat den Status geändert",
		"do.comment":         "%s hat kommentiert",
		"do.mention":         "%s hat dich erwähnt",
		"open":               "Ticket öffnen",
		"openIn":             "In %s öffnen",
		"digestOne":          "%d Änderungen",
		"digestMany":         "%d Benachrichtigungen zu %d Tickets",
		"digestIntro":        "Seit der letzten E-Mail gab es %d Benachrichtigungen.",
		"more":               "… weiter im Ticket",
		"footer":             "Du erhältst diese E-Mail, weil du an Tickets in %s beteiligt bist.",
		"manage":             "Benachrichtigungen verwalten",
		"test":               "Test-E-Mail",
		"testbody":           "Wenn du diese E-Mail liest, funktioniert der SMTP-Versand.",
	},
	"en": {
		"assigned":           "%s assigned %s to you",
		"status":             "%s changed the status of %s: %s",
		"comment":            "%s commented on %s",
		"mention":            "%s mentioned you in %s",
		"customer_ticket":    "%s opened the customer request %s",
		"do.customer_ticket": "%s opened the customer request",
		"do.assigned":        "%s assigned the issue to you",
		"do.status":          "%s changed the status",
		"do.comment":         "%s commented",
		"do.mention":         "%s mentioned you",
		"open":               "Open issue",
		"openIn":             "Open in %s",
		"digestOne":          "%d updates",
		"digestMany":         "%d notifications on %d issues",
		"digestIntro":        "There were %d notifications since the last email.",
		"more":               "… continued in the issue",
		"footer":             "You receive this email because you are involved in issues in %s.",
		"manage":             "Manage notifications",
		"test":               "Test email",
		"testbody":           "If you can read this, SMTP delivery works.",
	},
}

// mailTemplates returns the templates for lang, falling back to German.
func mailTemplates(lang string) map[string]string {
	if t, ok := mailTexts[lang]; ok {
		return t
	}
	return mailTexts["de"]
}
