package notify

// Rendering of notification e-mails: one view model per e-mail, written out as plain text and
// as HTML (html/template, so every user-supplied string is escaped). The HTML uses tables and
// inline styles only, which is what mail clients reliably support.

import (
	"bytes"
	_ "embed"
	"fmt"
	"hash/fnv"
	"html/template"
	"kanban/internal/textx"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:embed mail.html
var mailHTML string

var mailTmpl = template.Must(template.New("mail").Parse(mailHTML))

// maxQuote caps a quoted comment in the e-mail (in runes); the rest is in the issue.
const maxQuote = 1200

// defaultAccent is the built-in accent of the light theme (frontend styles.css).
const defaultAccent = "#5a57d8"

type mailView struct {
	Lang, Subject, Preheader, AppName string
	Intro                             string
	Issues                            []issueView
	Action                            *actionView // account e-mails: a message with one button instead of issues
	Single                            bool        // one issue: big button instead of a link per issue
	OpenLabel, MoreLabel              string
	Footer, Manage, ManageURL         string // ManageURL "": no settings link
	Accent, AccentText, AccentSoft    template.CSS
	OnAccent                          template.CSS
}

// actionView is an e-mail that asks for one thing (choose a password): a short text, a button
// and the link written out below it for clients that don't show the button.
type actionView struct {
	Title, Greeting string
	Lead            []string // paragraphs above the button
	Button, URL     string
	Notes           []string // small print below the button (validity, how to sign in)
	Fallback        string   // "If the button doesn't work …", above the written-out link
}

type issueView struct {
	Key, Title, Project, URL string
	Events                   []eventView
}

type eventView struct {
	Before, Actor, After string // the sentence around the actor's name ("<Anna> commented")
	Initials             string
	AvatarBg             template.CSS
	Icon                 string // events without a person (customer e-mails): a symbol instead of initials
	Old, New             string // status change
	Quote                string // comment text (Markdown as written; the plain-text version shows it so)
	QuoteHTML            template.HTML
	More                 bool // Quote was shortened
}

// newMailView builds the view for items (in order of occurrence), grouped by issue. Each issue
// links to its project's address; the settings link uses the first item's (customers usually see
// one project, and so stay on their address).
func (svc *Service) newMailView(lang string, items []mailItem) *mailView {
	t := mailTemplates(lang)
	v := svc.baseView(lang)
	bases := map[string]string{} // stored project address → link base (the settings are read once per value)
	base := func(it mailItem) string {
		b, ok := bases[it.BaseURL]
		if !ok {
			b = svc.Site.ProjectURL(it.BaseURL)
			bases[it.BaseURL] = b
		}
		return b
	}
	v.OpenLabel, v.MoreLabel = t["open"], t["more"]
	v.Footer = fmt.Sprintf(t["footer"], v.AppName)
	v.Manage, v.ManageURL = t["manage"], base(items[0])+"/profile"
	idx := map[string]int{}
	for _, it := range items {
		i, ok := idx[it.IssueKey]
		if !ok {
			i = len(v.Issues)
			idx[it.IssueKey] = i
			v.Issues = append(v.Issues, issueView{Key: it.IssueKey, Title: it.IssueTitle, Project: it.Project, URL: base(it) + "/i/" + it.IssueKey})
		}
		v.Issues[i].Events = append(v.Issues[i].Events, v.newEventView(t, it))
	}
	v.Single = len(v.Issues) == 1
	if len(items) > 1 {
		v.Intro = fmt.Sprintf(t["digestIntro"], len(items))
	}
	return v
}

// baseView is the part every e-mail shares: language, app name and the accent colors.
func (svc *Service) baseView(lang string) *mailView {
	accent := validHex(svc.Site.Accent(), defaultAccent)
	v := &mailView{
		Lang:       lang,
		AppName:    svc.Site.AppName(),
		Accent:     template.CSS(accent),
		AccentText: template.CSS(darkenUntil(accent, 4.5)),
		AccentSoft: template.CSS(mixHex("#ffffff", accent, 0.12)),
		OnAccent:   template.CSS(onColor(accent)),
	}
	if v.Lang != "en" {
		v.Lang = "de"
	}
	return v
}

// setQuote puts a comment into e: shortened, as written and rendered.
func (v *mailView) setQuote(e *eventView, comment string) {
	e.Quote, e.More = quoteText(comment)
	e.QuoteHTML = mdHTML(e.Quote, string(v.AccentText))
}

func (v *mailView) newEventView(t map[string]string, it mailItem) eventView {
	format := t["do."+it.Kind]
	if format == "" {
		format = "%s"
	}
	before, after, _ := strings.Cut(format, "%s")
	e := eventView{Before: before, Actor: it.Actor, After: after, Initials: initials(it.Actor), AvatarBg: template.CSS(avatarColor(it.Actor))}
	switch {
	case it.Kind == "status":
		old, nw, ok := strings.Cut(it.Detail, " → ")
		if !ok {
			old, nw = "", it.Detail
		}
		e.Old, e.New = old, nw
	case it.quoted():
		v.setQuote(&e, it.Detail)
	case it.Detail != "":
		e.After += ": " + textx.Truncate(it.Detail, 120)
	}
	return e
}

var mdImage = regexp.MustCompile(`!\[([^\]\n]*)\]\([^)\n]*\)`)

// quoteText prepares a comment for the e-mail: images (relative links the mail client can't
// load) become their name, surrounding blank lines go, long texts are shortened.
func quoteText(s string) (string, bool) {
	s = mdImage.ReplaceAllStringFunc(s, func(m string) string {
		alt := mdImage.FindStringSubmatch(m)[1]
		if alt == "" {
			return "🖼"
		}
		return "🖼 " + alt
	})
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxQuote {
		return s, false
	}
	r := []rune(s)[:maxQuote]
	return strings.TrimRightFunc(string(r), unicode.IsSpace) + " …", true
}

// preview is the inbox preview line of an e-mail about one event: its sentence, and the start of
// the comment without Markdown markers.
func (e eventView) preview() string {
	s := e.line()
	if e.Quote != "" {
		s += ": " + textx.Truncate(strings.Join(strings.Fields(mdPlain(e.Quote)), " "), 140)
	}
	return s
}

// line is the event without the issue key, for plain text under the issue heading.
func (e eventView) line() string {
	s := e.Before + e.Actor + e.After
	if e.New != "" {
		s += ": "
		if e.Old != "" {
			s += e.Old + " → "
		}
		s += e.New
	}
	return s
}

// renderText writes the plain-text version. A single event starts with its full sentence.
func (v *mailView) renderText(first string) string {
	var b strings.Builder
	if a := v.Action; a != nil {
		for _, p := range append([]string{a.Greeting}, a.Lead...) {
			if p != "" {
				b.WriteString(p + "\n\n")
			}
		}
		if a.URL != "" {
			b.WriteString(a.Button + ":\n" + a.URL + "\n\n")
		}
		for _, n := range a.Notes {
			b.WriteString(n + "\n")
		}
	}
	if first != "" {
		b.WriteString(first + "\n\n")
	}
	if v.Intro != "" {
		b.WriteString(v.Intro + "\n\n")
	}
	for n, is := range v.Issues {
		if n > 0 {
			b.WriteString("\n")
		}
		b.WriteString(is.Key + " · " + is.Title + "\n")
		if is.Project != "" {
			b.WriteString(is.Project + "\n")
		}
		for _, e := range is.Events {
			if first == "" {
				b.WriteString("- " + e.line() + "\n")
			}
			if e.Quote != "" {
				indent := "  "
				if first != "" {
					indent = ""
					b.WriteString("\n")
				}
				for _, l := range strings.Split(e.Quote, "\n") {
					b.WriteString(strings.TrimRight(indent+"> "+l, " ") + "\n")
				}
			}
		}
		if first != "" {
			b.WriteString("\n")
		}
		b.WriteString(v.OpenLabel + ": " + is.URL + "\n")
	}
	b.WriteString("\n-- \n" + v.Footer + "\n")
	if v.ManageURL != "" {
		b.WriteString(v.Manage + ": " + v.ManageURL + "\n")
	}
	return b.String()
}

func (v *mailView) renderHTML() (string, error) {
	var b bytes.Buffer
	if err := mailTmpl.Execute(&b, v); err != nil {
		return "", err
	}
	return b.String(), nil
}

// ---------- small helpers ----------

func initials(name string) string {
	var out []rune
	for _, f := range strings.Fields(name) {
		r, _ := utf8.DecodeRuneInString(f)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, unicode.ToUpper(r))
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// avatarColors are dark enough for white initials (≥ 4.5:1).
var avatarColors = []string{"#5a57d8", "#2f7d5b", "#b4472f", "#8a4fb8", "#1f6fa8", "#9a5a12", "#c03a6b", "#4a6670"}

func avatarColor(name string) string {
	h := fnv.New32a()
	h.Write([]byte(name))
	return avatarColors[h.Sum32()%uint32(len(avatarColors))]
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func validHex(c, fallback string) string {
	if hexColor.MatchString(c) {
		return strings.ToLower(c)
	}
	return fallback
}

func parseHex(c string) [3]float64 {
	var rgb [3]float64
	for i := range rgb {
		v, _ := strconv.ParseUint(c[1+2*i:3+2*i], 16, 8)
		rgb[i] = float64(v)
	}
	return rgb
}

func toHex(rgb [3]float64) string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(rgb[0])), int(math.Round(rgb[1])), int(math.Round(rgb[2])))
}

// mixHex mixes amount (0..1) of b into a.
func mixHex(a, b string, amount float64) string {
	x, y := parseHex(a), parseHex(b)
	var out [3]float64
	for i := range out {
		out[i] = x[i] + (y[i]-x[i])*amount
	}
	return toHex(out)
}

func luminance(c string) float64 {
	rgb := parseHex(c)
	var l [3]float64
	for i, v := range rgb {
		v /= 255
		if v <= 0.03928 {
			l[i] = v / 12.92
		} else {
			l[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*l[0] + 0.7152*l[1] + 0.0722*l[2]
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// darkenUntil mixes black into c until it reaches ratio against white (links, labels).
func darkenUntil(c string, ratio float64) string {
	for i := 0; i <= 20; i++ {
		d := mixHex(c, "#000000", float64(i)/20)
		if contrast(d, "#ffffff") >= ratio {
			return d
		}
	}
	return "#000000"
}

// onColor is the text color on a filled accent: white or near-black, whichever reads better.
func onColor(c string) string {
	if contrast(c, "#ffffff") >= contrast(c, "#16161d") {
		return "#ffffff"
	}
	return "#16161d"
}
