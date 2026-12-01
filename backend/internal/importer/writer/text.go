package writer

// Text rewriting of imported descriptions and comments: renumbered issue keys, @mentions and
// attachment references (never inside code).

import (
	"kanban/internal/importer"
	"regexp"
	"strconv"
	"strings"
)

// mentionRe matches @username mentions; not e-mail addresses (word character before the @) nor
// paths in URLs such as https://example.com/@anna.
var mentionRe = regexp.MustCompile(`(^|[^\w@./])@([A-Za-z0-9][A-Za-z0-9._-]*[A-Za-z0-9]|[A-Za-z0-9])`)

// rewriteText adapts imported text: renumbered issue keys and @mentions of people whose
// Kanban username differs from the source. Mentions inside code are left alone (`@Override`).
func (w *importWriter) rewriteText(s string) string {
	s = w.rewriteKeys(s)
	if len(w.mentions) == 0 || !strings.Contains(s, "@") {
		return s
	}
	return outsideCode(s, func(text string) string {
		return mentionRe.ReplaceAllStringFunc(text, func(m string) string {
			p := mentionRe.FindStringSubmatch(m)
			if local, ok := w.mentions[strings.ToLower(p[2])]; ok {
				return p[1] + "@" + local
			}
			return m
		})
	})
}

// outsideCode applies fn to the parts of Markdown text s outside fenced code blocks (``` / ~~~)
// and inline code spans; code is kept verbatim. Every part handed to fn starts at a line start
// or right after a backtick, both of which are word boundaries for fn's patterns.
func outsideCode(s string, fn func(string) string) string {
	var out, prose strings.Builder
	flush := func() {
		out.WriteString(outsideCodeSpans(prose.String(), fn))
		prose.Reset()
	}
	fence := ""
	for _, line := range strings.SplitAfter(s, "\n") {
		t := strings.TrimLeft(line, " \t")
		switch {
		case fence != "":
			out.WriteString(line)
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			flush()
			fence = t[:3]
			out.WriteString(line)
		default:
			prose.WriteString(line)
		}
	}
	flush()
	return out.String()
}

// outsideCodeSpans applies fn outside `inline code` spans (a run of n backticks up to the next
// run of exactly n backticks); unmatched backticks are ordinary text.
func outsideCodeSpans(s string, fn func(string) string) string {
	var out strings.Builder
	for {
		start := strings.IndexByte(s, '`')
		if start < 0 {
			break
		}
		n := start
		for n < len(s) && s[n] == '`' {
			n++
		}
		end := closingBackticks(s[n:], n-start)
		if end < 0 {
			break
		}
		out.WriteString(fn(s[:start]))
		out.WriteString(s[start : n+end])
		s = s[n+end:]
	}
	out.WriteString(fn(s))
	return out.String()
}

// closingBackticks returns the end offset in s of the first run of exactly n backticks (-1: none).
func closingBackticks(s string, n int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		if j-i == n {
			return j
		}
		i = j
	}
	return -1
}

var issueRefRe = regexp.MustCompile(`\b[A-Za-z][A-Za-z0-9]{1,9}-\d+\b`)

func (w *importWriter) oldKey(is *importer.Issue) string {
	if is.Key != "" {
		return strings.ToUpper(is.Key)
	}
	if w.srcKey != "" && is.Number > 0 {
		return w.srcKey + "-" + strconv.FormatInt(is.Number, 10)
	}
	return ""
}

// rewriteKeys replaces references to renumbered/re-keyed issues of this import.
func (w *importWriter) rewriteKeys(s string) string {
	if len(w.keyChanges) == 0 || s == "" {
		return s
	}
	return issueRefRe.ReplaceAllStringFunc(s, func(m string) string {
		if nk, ok := w.keyChanges[strings.ToUpper(m)]; ok {
			return nk
		}
		return m
	})
}

// attachmentRefRe matches the adapter convention `attachment:<importer.Attachment.ExternalID>` in Markdown.
var attachmentRefRe = regexp.MustCompile(`attachment:([^\s)\]"'<>]+)`)

// attachmentLinkRe matches a whole Markdown link or image to an attachment reference:
// [text](attachment:x) / ![text](attachment:x); link texts may contain escaped brackets.
var attachmentLinkRe = regexp.MustCompile(`(!?)\[((?:\\.|[^\]\\])*)\]\(attachment:([^\s)\]"'<>]+)\)`)

// rewriteAttachmentRefs points `attachment:<id>` references to the stored attachments. Links and
// images to attachments that were not imported (--no-attachments, too large, failed download,
// unknown id) degrade to a plain "📎 name" so no dead link remains.
func (w *importWriter) rewriteAttachmentRefs(s string) string {
	if !strings.Contains(s, "attachment:") {
		return s
	}
	s = attachmentLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		p := attachmentLinkRe.FindStringSubmatch(m)
		if _, ok := w.attachments[p[3]]; ok {
			return m // rewritten below
		}
		name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p[2]), "📎"))
		if name == "" {
			name = p[3]
		}
		return "📎 " + name // the link text stays Markdown-escaped, which renders as plain text
	})
	return attachmentRefRe.ReplaceAllStringFunc(s, func(m string) string {
		at, ok := w.attachments[strings.TrimPrefix(m, "attachment:")]
		if !ok {
			return m
		}
		u := "/api/attachments/" + strconv.FormatInt(at.id, 10)
		if at.image {
			u += "?inline=1"
		}
		return u
	})
}
