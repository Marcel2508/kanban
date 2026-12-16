package notify

// A small Markdown subset for comments quoted in e-mails: paragraphs and line breaks, lists,
// code blocks, headings (bold), quoted lines, and inline bold, italic, strikethrough, code and
// links. Everything else stays as written. The input is never trusted: all text goes through
// template.HTMLEscapeString, the only tags are the ones written here, and only http/https links
// become links (others keep their text).

import (
	"html/template"
	"net/url"
	"regexp"
	"strings"
)

type mdBlock struct {
	kind  string // p, quote, ul, ol, pre, h
	lines []string
}

var (
	mdListItem = regexp.MustCompile(`^\s{0,3}(?:([-*+])|(\d{1,9})[.)])\s+(.*)$`)
	mdHeading  = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.*?)\s*#*\s*$`)
	mdQuote    = regexp.MustCompile(`^\s{0,3}>\s?(.*)$`)
	mdInline   = regexp.MustCompile("`([^`\n]+)`" +
		`|\[([^\]\n]+)\]\(([^)\s]+)\)` +
		`|\*\*([^\s*](?:[^\n]*?[^\s*])?)\*\*` +
		`|\b__([^\s_](?:[^\n]*?[^\s_])?)__\b` +
		`|~~([^\s~](?:[^\n]*?[^\s~])?)~~` +
		`|\*([^\s*](?:[^*\n]*?[^\s*])?)\*` +
		`|\b_([^\s_](?:[^_\n]*?[^\s_])?)_\b`)
)

// mdParse splits s into blocks. A blank line ends a block; list items are one line each
// (indented lines continue the item before).
func mdParse(s string) []mdBlock {
	var out []mdBlock
	open := false // the last block takes more lines
	add := func(kind, line string) {
		if n := len(out); open && out[n-1].kind == kind {
			out[n-1].lines = append(out[n-1].lines, line)
			return
		}
		out = append(out, mdBlock{kind: kind, lines: []string{line}})
		open = true
	}
	fence := false
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			if fence {
				fence, open = false, false
			} else {
				fence, open = true, false
				out = append(out, mdBlock{kind: "pre"})
			}
			continue
		}
		if fence {
			out[len(out)-1].lines = append(out[len(out)-1].lines, line)
			continue
		}
		if trimmed == "" {
			open = false
			continue
		}
		last := ""
		if n := len(out); open && n > 0 {
			last = out[n-1].kind
		}
		if m := mdListItem.FindStringSubmatch(line); m != nil {
			kind := "ul"
			if m[1] == "" {
				kind = "ol"
			}
			if last != kind {
				open = false
			}
			add(kind, m[3])
			continue
		}
		if (last == "ul" || last == "ol") && line != strings.TrimLeft(line, " \t") {
			l := &out[len(out)-1].lines
			(*l)[len(*l)-1] += " " + trimmed
			continue
		}
		if m := mdHeading.FindStringSubmatch(line); m != nil {
			out = append(out, mdBlock{kind: "h", lines: []string{m[1]}})
			open = false
			continue
		}
		if m := mdQuote.FindStringSubmatch(line); m != nil {
			add("quote", m[1])
			continue
		}
		add("p", line)
	}
	return out
}

const (
	mdCode = "font-family:SFMono-Regular,Menlo,Consolas,monospace;font-size:13px;background:#ebebf0;border-radius:4px;"
)

// mdHTML renders the Markdown subset of s as HTML; linkColor is a validated CSS color.
func mdHTML(s, linkColor string) template.HTML {
	var b strings.Builder
	for i, bl := range mdParse(s) {
		margin := "margin:10px 0 0;"
		if i == 0 {
			margin = "margin:0;"
		}
		inline := func(sep string) string {
			parts := make([]string, len(bl.lines))
			for j, l := range bl.lines {
				parts[j] = mdInlineHTML(strings.TrimSpace(l), linkColor)
			}
			return strings.Join(parts, sep)
		}
		switch bl.kind {
		case "p":
			b.WriteString(`<div style="` + margin + `">` + inline("<br>") + `</div>`)
		case "h":
			b.WriteString(`<div style="` + margin + `font-weight:600;">` + inline("") + `</div>`)
		case "quote":
			b.WriteString(`<div style="` + margin + `padding-left:10px;border-left:2px solid #d4d4dc;color:#5c5c66;">` + inline("<br>") + `</div>`)
		case "ul", "ol":
			b.WriteString(`<` + bl.kind + ` style="` + margin + `padding-left:22px;">`)
			for _, l := range bl.lines {
				b.WriteString(`<li style="margin:2px 0;">` + mdInlineHTML(l, linkColor) + `</li>`)
			}
			b.WriteString(`</` + bl.kind + `>`)
		case "pre":
			b.WriteString(`<pre style="` + margin + mdCode + `padding:8px 10px;line-height:19px;white-space:pre-wrap;word-wrap:break-word;overflow-wrap:anywhere;">` +
				template.HTMLEscapeString(strings.Join(bl.lines, "\n")) + `</pre>`)
		}
	}
	return template.HTML(b.String()) // every piece of input above is escaped
}

// mdInlineHTML renders the inline Markdown of one line.
func mdInlineHTML(s, linkColor string) string {
	var b strings.Builder
	mdInlineWalk(s, func(text string) { b.WriteString(template.HTMLEscapeString(text)) },
		func(kind, inner, href string) {
			switch kind {
			case "code":
				b.WriteString(`<code style="` + mdCode + `padding:1px 4px;">` + template.HTMLEscapeString(inner) + `</code>`)
			case "link":
				if href == "" {
					b.WriteString(mdInlineHTML(inner, linkColor))
					return
				}
				b.WriteString(`<a href="` + template.HTMLEscapeString(href) + `" style="color:` + linkColor + `;text-decoration:underline;">` + mdInlineHTML(inner, linkColor) + `</a>`)
			case "strong", "em", "del":
				b.WriteString(`<` + kind + `>` + mdInlineHTML(inner, linkColor) + `</` + kind + `>`)
			}
		})
	return b.String()
}

// mdPlain drops the inline markers (for the preview line of an e-mail); link targets go.
func mdPlain(s string) string {
	var b strings.Builder
	mdInlineWalk(s, func(text string) { b.WriteString(text) }, func(kind, inner, _ string) {
		if kind == "code" {
			b.WriteString(inner)
		} else {
			b.WriteString(mdPlain(inner))
		}
	})
	return b.String()
}

// mdInlineWalk calls text for plain text and span for every inline element of s (kind: code,
// link, strong, em, del); href is the link target when it is an http(s) URL, else "".
func mdInlineWalk(s string, text func(string), span func(kind, inner, href string)) {
	for s != "" {
		m := mdInline.FindStringSubmatchIndex(s)
		if m == nil {
			text(s)
			return
		}
		text(s[:m[0]])
		g := func(i int) (string, bool) {
			if m[2*i] < 0 {
				return "", false
			}
			return s[m[2*i]:m[2*i+1]], true
		}
		if v, ok := g(1); ok {
			span("code", v, "")
		} else if v, ok := g(2); ok {
			target, _ := g(3)
			span("link", v, safeURL(target))
		} else {
			for i, kind := range []string{4: "strong", 5: "strong", 6: "del", 7: "em", 8: "em"} {
				if v, ok := g(i); ok && kind != "" {
					span(kind, v, "")
					break
				}
			}
		}
		s = s[m[1]:]
	}
}

// safeURL returns raw if it is an absolute http(s) URL, else "".
func safeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return raw
}
