package jira

import (
	"regexp"
	"strconv"
	"strings"
)

// Jira wiki markup (Server / Data Center, REST v2) → Markdown, for the common subset.
// Unknown markup is kept as plain text rather than dropped.

var (
	wikiCodeStartRe  = regexp.MustCompile(`^\s*\{(code|noformat)(?::([^}]*))?\}(.*)$`)
	wikiQuoteRe      = regexp.MustCompile(`^\s*\{(quote|panel)(?::[^}]*)?\}(.*)$`)
	wikiHeadingRe    = regexp.MustCompile(`^\s*h([1-6])\.\s+(.*)$`)
	wikiBqRe         = regexp.MustCompile(`^\s*bq\.\s+(.*)$`)
	wikiListRe       = regexp.MustCompile(`^\s*([*#-]+)\s+(.*)$`)
	wikiRuleRe       = regexp.MustCompile(`^\s*-{4,}\s*$`)
	wikiMonoRe       = regexp.MustCompile(`\{\{(.+?)\}\}`)
	wikiLinkRe       = regexp.MustCompile(`\[([^\]|]*?)\|([^\]]+)\]`)
	wikiUserRe       = regexp.MustCompile(`\[~([^\]]+)\]`)
	wikiAttachLinkRe = regexp.MustCompile(`\[\^([^\]]+)\]`)
	wikiBareLinkRe   = regexp.MustCompile(`\[((?:https?|mailto):[^\]\s]+)\]`)
	wikiImageRe      = regexp.MustCompile(`!([^!\s|][^!|]*?)(?:\|[^!]*)?!`)
	wikiColorRe      = regexp.MustCompile(`\{color(?::[^}]*)?\}`)
	wikiBoldRe       = regexp.MustCompile(`(^|[\s(\[>"'/])\*([^*\s](?:[^*]*?[^*\s])?)\*($|[\s).,;:!?\]"'/])`)
	wikiItalicRe     = regexp.MustCompile(`(^|[\s(\[>"'/])_([^_\s](?:[^_]*?[^_\s])?)_($|[\s).,;:!?\]"'/])`)
	wikiStrikeRe     = regexp.MustCompile(`(^|[\s(\[>"'/])-([^-\s](?:[^-]*?[^-\s])?)-($|[\s).,;:!?\]"'/])`)
	wikiUnderlineRe  = regexp.MustCompile(`(^|[\s(\[>"'/])\+([^+\s](?:[^+]*?[^+\s])?)\+($|[\s).,;:!?\]"'/])`)
	wikiCiteRe       = regexp.MustCompile(`\?\?(\S(?:.*?\S)?)\?\?`)
)

// wikiConv converts Jira wiki markup to Markdown. att maps attachment file names to attachment
// ids (images and [^file] links then point to the imported attachment); it may be nil.
type wikiConv struct{ att map[string]string }

func wikiToMarkdown(s string) string { return wikiConv{}.markdown(s) }

func (c wikiConv) markdown(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(s, "\n")
	var out []string
	inCode, quote, inTable := false, false, false
	codeEnd := ""

	emit := func(l string) {
		if quote {
			if l == "" {
				l = ">"
			} else {
				l = "> " + l
			}
		}
		out = append(out, l)
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if inCode {
			if idx := strings.Index(line, codeEnd); idx >= 0 {
				if before := line[:idx]; strings.TrimSpace(before) != "" {
					emit(before)
				}
				emit("```")
				inCode = false
				if rest := strings.TrimSpace(line[idx+len(codeEnd):]); rest != "" {
					lines[i] = rest
					i--
				}
				continue
			}
			emit(line)
			continue
		}
		if m := wikiCodeStartRe.FindStringSubmatch(line); m != nil {
			inTable = false
			codeEnd = "{" + m[1] + "}"
			lang := ""
			if m[1] == "code" {
				lang = wikiCodeLang(m[2])
			}
			emit("```" + lang)
			rest := m[3]
			if idx := strings.Index(rest, codeEnd); idx >= 0 { // single-line block
				if body := rest[:idx]; body != "" {
					emit(body)
				}
				emit("```")
				if after := strings.TrimSpace(rest[idx+len(codeEnd):]); after != "" {
					lines[i] = after
					i--
				}
				continue
			}
			inCode = true
			if strings.TrimSpace(rest) != "" {
				emit(rest)
			}
			continue
		}
		if m := wikiQuoteRe.FindStringSubmatch(line); m != nil {
			inTable = false
			tag := "{" + m[1] + "}"
			rest := m[2]
			if idx := strings.Index(rest, tag); idx >= 0 { // {quote}text{quote}
				q := quote
				quote = true
				emit(c.inline(rest[:idx]))
				quote = q
				continue
			}
			if strings.TrimSpace(rest) == "" && quote {
				quote = false
				continue
			}
			quote = !quote
			if strings.TrimSpace(rest) != "" {
				emit(c.inline(rest))
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if quote && (trimmed == "{quote}" || trimmed == "{panel}") {
			quote = false
			continue
		}

		switch {
		case strings.HasPrefix(trimmed, "||") || (strings.HasPrefix(trimmed, "|") && len(trimmed) > 1):
			header := strings.HasPrefix(trimmed, "||")
			cells := wikiCells(trimmed)
			for k := range cells {
				cells[k] = strings.ReplaceAll(c.inline(cells[k]), "|", `\|`)
			}
			emit("| " + strings.Join(cells, " | ") + " |")
			if !inTable {
				emit("|" + strings.Repeat(" --- |", max(len(cells), 1)))
			}
			_ = header
			inTable = true
			continue
		default:
			inTable = false
		}

		switch {
		case wikiRuleRe.MatchString(line):
			emit("---")
		case wikiHeadingRe.MatchString(line):
			m := wikiHeadingRe.FindStringSubmatch(line)
			n, _ := strconv.Atoi(m[1])
			emit(strings.Repeat("#", n) + " " + c.inline(m[2]))
		case wikiBqRe.MatchString(line):
			emit("> " + c.inline(wikiBqRe.FindStringSubmatch(line)[1]))
		case wikiListRe.MatchString(line):
			m := wikiListRe.FindStringSubmatch(line)
			emit(wikiListPrefix(m[1]) + c.inline(m[2]))
		default:
			emit(c.inline(line))
		}
	}
	if inCode {
		out = append(out, "```")
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func wikiCodeLang(opts string) string {
	for _, p := range strings.Split(opts, "|") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if k, v, ok := strings.Cut(p, "="); ok {
			if strings.EqualFold(k, "language") || strings.EqualFold(k, "lang") {
				return strings.TrimSpace(v)
			}
			continue
		}
		return p
	}
	return ""
}

// wikiListPrefix turns "*", "#", "**", "#*" … into an indented Markdown list marker.
func wikiListPrefix(markers string) string {
	indent := 0
	for i := 0; i < len(markers)-1; i++ {
		if markers[i] == '#' {
			indent += 3
		} else {
			indent += 2
		}
	}
	m := "- "
	if markers[len(markers)-1] == '#' {
		m = "1. "
	}
	return strings.Repeat(" ", indent) + m
}

// wikiCells splits a table row on | / || while ignoring pipes inside [...] and {...}.
func wikiCells(row string) []string {
	row = strings.TrimSpace(row)
	var cells []string
	var cur strings.Builder
	depth := 0
	for i := 0; i < len(row); i++ {
		c := row[i]
		switch {
		case c == '[' || c == '{':
			depth++
		case (c == ']' || c == '}') && depth > 0:
			depth--
		case c == '|' && depth == 0:
			cells = append(cells, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	cells = append(cells, cur.String())
	var out []string
	for i, c := range cells {
		c = strings.TrimSpace(c)
		// drop the empty pieces created by leading/trailing and doubled separators (||)
		if c == "" && (i == 0 || i == len(cells)-1 || strings.HasPrefix(row, "||")) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (c wikiConv) inline(s string) string {
	var holds []string
	hold := func(v string) string {
		holds = append(holds, v)
		return "\x00" + strconv.Itoa(len(holds)-1) + "\x00"
	}
	s = wikiMonoRe.ReplaceAllStringFunc(s, func(m string) string {
		inner := wikiMonoRe.FindStringSubmatch(m)[1]
		if strings.Contains(inner, "`") {
			return hold("`` " + inner + " ``")
		}
		return hold("`" + inner + "`")
	})
	s = wikiUserRe.ReplaceAllStringFunc(s, func(m string) string {
		return hold("@" + wikiUserRe.FindStringSubmatch(m)[1])
	})
	s = wikiAttachLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		name := strings.TrimSpace(wikiAttachLinkRe.FindStringSubmatch(m)[1])
		if id, ok := c.att[name]; ok {
			return hold("[📎 " + mdLinkText(name) + "](attachment:" + id + ")")
		}
		return hold("📎 " + name)
	})
	s = wikiLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		p := wikiLinkRe.FindStringSubmatch(m)
		text, target := strings.TrimSpace(p[1]), strings.TrimSpace(p[2])
		if !safeURL(target) {
			if text != "" {
				return text
			}
			return target
		}
		if text == "" {
			text = target
		}
		return hold("[" + text + "](" + target + ")")
	})
	s = wikiBareLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		u := wikiBareLinkRe.FindStringSubmatch(m)[1]
		return hold("[" + u + "](" + u + ")")
	})
	s = wikiImageRe.ReplaceAllStringFunc(s, func(m string) string {
		name := strings.TrimSpace(wikiImageRe.FindStringSubmatch(m)[1])
		if id, ok := c.att[name]; ok {
			return hold("![" + mdLinkText(name) + "](attachment:" + id + ")")
		}
		if safeURL(name) && (strings.HasPrefix(name, "http://") || strings.HasPrefix(name, "https://")) {
			return hold("[🖼 " + mdLinkText(name) + "](" + mdLinkURL(name) + ")")
		}
		return hold("📎 " + name)
	})
	s = wikiColorRe.ReplaceAllString(s, "")
	// Each emphasis kind in its own loop (adjacent matches share boundary characters, so a few passes
	// are needed) — and bold strictly before italic, whose "*" output must not be read as wiki bold.
	for _, r := range []struct {
		re   *regexp.Regexp
		repl string
	}{
		{wikiBoldRe, "$1**$2**$3"},
		{wikiItalicRe, "$1*$2*$3"},
		{wikiStrikeRe, "$1~~$2~~$3"},
		{wikiUnderlineRe, "$1$2$3"},
	} {
		for i := 0; i < 3; i++ {
			s = r.re.ReplaceAllString(s, r.repl)
		}
	}
	s = wikiCiteRe.ReplaceAllString(s, "*$1*")
	s = strings.ReplaceAll(s, `\\`, "  \n")
	for i := len(holds) - 1; i >= 0; i-- {
		s = strings.ReplaceAll(s, "\x00"+strconv.Itoa(i)+"\x00", holds[i])
	}
	return s
}
