package notify

// mailTexts are the notification e-mail templates per user language (user-facing, so they
// stay German and English like the UI). Keys: assigned, status, comment, mention (fmt
// formats with actor and issue key; status also gets "old → new"), open, footer, test, testbody,
// digestOne / digestMany / digestIntro (bundled e-mails).
var mailTexts = map[string]map[string]string{
	"de": {
		"assigned":    "%s hat dir %s zugewiesen",
		"status":      "%s hat den Status von %s geändert: %s",
		"comment":     "%s hat %s kommentiert",
		"mention":     "%s hat dich in %s erwähnt",
		"open":        "Ticket öffnen",
		"digestOne":   "%d Änderungen",
		"digestMany":  "%d Benachrichtigungen zu %d Tickets",
		"digestIntro": "Seit der letzten E-Mail gab es %d Benachrichtigungen:",
		"footer":      "Du erhältst diese E-Mail, weil du an diesem Ticket beteiligt bist. Benachrichtigungen kannst du in deinem Profil abschalten.",
		"test":        "Test-E-Mail",
		"testbody":    "Wenn du diese E-Mail liest, funktioniert der SMTP-Versand.",
	},
	"en": {
		"assigned":    "%s assigned %s to you",
		"status":      "%s changed the status of %s: %s",
		"comment":     "%s commented on %s",
		"mention":     "%s mentioned you in %s",
		"open":        "Open issue",
		"digestOne":   "%d updates",
		"digestMany":  "%d notifications on %d issues",
		"digestIntro": "There were %d notifications since the last email:",
		"footer":      "You receive this email because you are involved in this issue. You can turn off notifications in your profile.",
		"test":        "Test email",
		"testbody":    "If you can read this, SMTP delivery works.",
	},
}

// mailTemplates returns the templates for lang, falling back to German.
func mailTemplates(lang string) map[string]string {
	if t, ok := mailTexts[lang]; ok {
		return t
	}
	return mailTexts["de"]
}
