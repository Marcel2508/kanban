package main

// Text converters for the Jira importer:
//   jiraADFToMarkdown   — Atlassian Document Format (Jira Cloud REST v3) → Markdown
//   jiraWikiToMarkdown  — Jira wiki markup (Server/Data Center, Cloud REST v2) → Markdown
// Unknown content is kept as plain text instead of being dropped.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ---------- ADF ----------

type jiraADFNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []jiraADFMark  `json:"marks"`
	Content []jiraADFNode  `json:"content"`
}

type jiraADFMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs"`
}

func jiraADFToMarkdown(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return strings.TrimSpace(str)
	}
	var doc jiraADFNode
	if json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	if doc.Type != "doc" {
		return strings.TrimSpace(jiraADFBlock(doc))
	}
	return strings.TrimSpace(jiraADFBlocks(doc.Content, false))
}

func jiraADFAttrStr(a map[string]any, k string) string {
	switch v := a[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func jiraADFAttrInt(a map[string]any, k string, def int) int {
	if v, ok := a[k].(float64); ok {
		return int(v)
	}
	if v, err := strconv.Atoi(jiraADFAttrStr(a, k)); err == nil {
		return v
	}
	return def
}

func jiraADFBlocks(nodes []jiraADFNode, tight bool) string {
	var parts []string
	for _, n := range nodes {
		if b := jiraADFBlock(n); strings.TrimSpace(b) != "" {
			parts = append(parts, b)
		}
	}
	sep := "\n\n"
	if tight {
		sep = "\n"
	}
	return strings.Join(parts, sep)
}

func jiraADFBlock(n jiraADFNode) string {
	switch n.Type {
	case "paragraph":
		return jiraADFInline(n.Content)
	case "heading":
		lvl := min(max(jiraADFAttrInt(n.Attrs, "level", 1), 1), 6)
		return strings.Repeat("#", lvl) + " " + jiraADFInline(n.Content)
	case "bulletList":
		return jiraADFList(n.Content, false, 1)
	case "orderedList":
		return jiraADFList(n.Content, true, jiraADFAttrInt(n.Attrs, "order", 1))
	case "taskList", "decisionList":
		return jiraADFTaskList(n)
	case "codeBlock":
		return "```" + jiraADFAttrStr(n.Attrs, "language") + "\n" + jiraADFPlain(n.Content) + "\n```"
	case "blockquote", "panel":
		return jiraMdQuote(jiraADFBlocks(n.Content, false))
	case "rule":
		return "---"
	case "table":
		return jiraADFTable(n)
	case "mediaSingle", "mediaGroup":
		var lines []string
		for _, c := range n.Content {
			if c.Type == "media" {
				lines = append(lines, jiraADFMediaRef(c))
			}
		}
		return strings.Join(lines, "\n")
	case "media":
		return jiraADFMediaRef(n)
	case "expand", "nestedExpand":
		body := jiraADFBlocks(n.Content, false)
		if t := jiraADFAttrStr(n.Attrs, "title"); t != "" {
			return "**" + t + "**\n\n" + body
		}
		return body
	case "blockCard", "embedCard":
		if u := jiraADFAttrStr(n.Attrs, "url"); jiraSafeURL(u) {
			return "[" + u + "](" + u + ")"
		}
		return ""
	case "text", "hardBreak", "mention", "emoji", "inlineCard", "date", "status", "mediaInline":
		return jiraADFInline([]jiraADFNode{n})
	}
	if len(n.Content) > 0 {
		return jiraADFBlocks(n.Content, false)
	}
	return n.Text
}

func jiraADFMediaRef(n jiraADFNode) string {
	name := jiraADFAttrStr(n.Attrs, "alt")
	if name == "" {
		name = jiraADFAttrStr(n.Attrs, "filename")
	}
	if name == "" {
		name = "attachment"
	}
	return "📎 " + name
}

// jiraIndentItem prefixes the first line with marker and indents continuation lines.
func jiraIndentItem(marker, body string) string {
	lines := strings.Split(body, "\n")
	pad := strings.Repeat(" ", len(marker))
	for i := range lines {
		if i == 0 {
			lines[i] = marker + lines[i]
		} else if lines[i] != "" {
			lines[i] = pad + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func jiraADFList(items []jiraADFNode, ordered bool, start int) string {
	var out []string
	for i, it := range items {
		marker := "- "
		if ordered {
			marker = fmt.Sprintf("%d. ", start+i)
		}
		out = append(out, jiraIndentItem(marker, jiraADFBlocks(it.Content, true)))
	}
	return strings.Join(out, "\n")
}

func jiraADFTaskList(n jiraADFNode) string {
	var out []string
	for _, it := range n.Content {
		switch it.Type {
		case "taskItem":
			box := "- [ ] "
			if strings.EqualFold(jiraADFAttrStr(it.Attrs, "state"), "DONE") {
				box = "- [x] "
			}
			out = append(out, jiraIndentItem(box, jiraADFInline(it.Content)))
		case "decisionItem":
			out = append(out, jiraIndentItem("- ", jiraADFInline(it.Content)))
		case "taskList", "decisionList":
			out = append(out, jiraIndentItem("  ", jiraADFTaskList(it)))
		default:
			out = append(out, jiraADFBlock(it))
		}
	}
	return strings.Join(out, "\n")
}

func jiraADFTable(n jiraADFNode) string {
	var rows [][]string
	cols := 0
	for _, r := range n.Content {
		if r.Type != "tableRow" {
			continue
		}
		var cells []string
		for _, c := range r.Content {
			txt := strings.ReplaceAll(jiraADFBlocks(c.Content, true), "\n", " ")
			txt = strings.ReplaceAll(strings.ReplaceAll(txt, "  ", " "), "|", `\|`)
			cells = append(cells, strings.TrimSpace(txt))
		}
		cols = max(cols, len(cells))
		rows = append(rows, cells)
	}
	return jiraMdTable(rows, cols)
}

func jiraMdTable(rows [][]string, cols int) string {
	if len(rows) == 0 || cols == 0 {
		return ""
	}
	var b strings.Builder
	for i, r := range rows {
		for len(r) < cols {
			r = append(r, "")
		}
		b.WriteString("| " + strings.Join(r, " | ") + " |\n")
		if i == 0 {
			b.WriteString("|" + strings.Repeat(" --- |", cols) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func jiraMdQuote(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l == "" {
			lines[i] = ">"
		} else {
			lines[i] = "> " + l
		}
	}
	return strings.Join(lines, "\n")
}

func jiraADFPlain(nodes []jiraADFNode) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			b.WriteString(n.Text)
		case "hardBreak":
			b.WriteString("\n")
		default:
			b.WriteString(jiraADFPlain(n.Content))
		}
	}
	return b.String()
}

func jiraADFSameMarks(a, b []jiraADFMark) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type || jiraADFAttrStr(a[i].Attrs, "href") != jiraADFAttrStr(b[i].Attrs, "href") {
			return false
		}
	}
	return true
}

func jiraADFInline(nodes []jiraADFNode) string {
	// merge adjacent text nodes with identical marks ("**a****b**" → "**ab**")
	var merged []jiraADFNode
	for _, n := range nodes {
		if l := len(merged); l > 0 && n.Type == "text" && merged[l-1].Type == "text" && jiraADFSameMarks(merged[l-1].Marks, n.Marks) {
			merged[l-1].Text += n.Text
			continue
		}
		merged = append(merged, n)
	}
	var b strings.Builder
	for _, n := range merged {
		switch n.Type {
		case "text":
			b.WriteString(jiraADFMarks(n.Text, n.Marks))
		case "hardBreak":
			b.WriteString("  \n")
		case "mention":
			t := jiraADFAttrStr(n.Attrs, "text")
			if t == "" {
				t = "user"
			}
			if !strings.HasPrefix(t, "@") {
				t = "@" + t
			}
			b.WriteString(t)
		case "emoji":
			if t := jiraADFAttrStr(n.Attrs, "text"); t != "" {
				b.WriteString(t)
			} else {
				b.WriteString(jiraADFAttrStr(n.Attrs, "shortName"))
			}
		case "inlineCard":
			if u := jiraADFAttrStr(n.Attrs, "url"); jiraSafeURL(u) {
				b.WriteString("[" + u + "](" + u + ")")
			}
		case "date":
			if ms, err := strconv.ParseInt(jiraADFAttrStr(n.Attrs, "timestamp"), 10, 64); err == nil {
				b.WriteString(time.UnixMilli(ms).UTC().Format("2006-01-02"))
			}
		case "status":
			if t := jiraADFAttrStr(n.Attrs, "text"); t != "" {
				b.WriteString("`" + t + "`")
			}
		case "mediaInline", "media":
			b.WriteString(jiraADFMediaRef(n))
		default:
			if len(n.Content) > 0 {
				b.WriteString(jiraADFInline(n.Content))
			} else {
				b.WriteString(n.Text)
			}
		}
	}
	return b.String()
}

func jiraADFMarks(text string, marks []jiraADFMark) string {
	if text == "" {
		return ""
	}
	core := strings.TrimSpace(text)
	if core == "" || len(marks) == 0 {
		return text
	}
	lead := text[:strings.Index(text, core)]
	trail := text[len(lead)+len(core):]
	var code, strong, em, strike bool
	link := ""
	for _, m := range marks {
		switch m.Type {
		case "code":
			code = true
		case "strong":
			strong = true
		case "em":
			em = true
		case "strike":
			strike = true
		case "link":
			link = jiraADFAttrStr(m.Attrs, "href")
		}
	}
	s := core
	if code {
		if strings.Contains(s, "`") {
			s = "`` " + s + " ``"
		} else {
			s = "`" + s + "`"
		}
	}
	if strike {
		s = "~~" + s + "~~"
	}
	if em {
		s = "*" + s + "*"
	}
	if strong {
		s = "**" + s + "**"
	}
	if link != "" && jiraSafeURL(link) {
		s = "[" + s + "](" + link + ")"
	}
	return lead + s + trail
}

func jiraSafeURL(u string) bool {
	l := strings.ToLower(strings.TrimSpace(u))
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "mailto:")
}

// ---------- Jira wiki markup ----------

var (
	jiraWikiCodeStartRe  = regexp.MustCompile(`^\s*\{(code|noformat)(?::([^}]*))?\}(.*)$`)
	jiraWikiQuoteRe      = regexp.MustCompile(`^\s*\{(quote|panel)(?::[^}]*)?\}(.*)$`)
	jiraWikiHeadingRe    = regexp.MustCompile(`^\s*h([1-6])\.\s+(.*)$`)
	jiraWikiBqRe         = regexp.MustCompile(`^\s*bq\.\s+(.*)$`)
	jiraWikiListRe       = regexp.MustCompile(`^\s*([*#-]+)\s+(.*)$`)
	jiraWikiRuleRe       = regexp.MustCompile(`^\s*-{4,}\s*$`)
	jiraWikiMonoRe       = regexp.MustCompile(`\{\{(.+?)\}\}`)
	jiraWikiLinkRe       = regexp.MustCompile(`\[([^\]|]*?)\|([^\]]+)\]`)
	jiraWikiUserRe       = regexp.MustCompile(`\[~([^\]]+)\]`)
	jiraWikiAttachLinkRe = regexp.MustCompile(`\[\^([^\]]+)\]`)
	jiraWikiBareLinkRe   = regexp.MustCompile(`\[((?:https?|mailto):[^\]\s]+)\]`)
	jiraWikiImageRe      = regexp.MustCompile(`!([^!\s|][^!|]*?)(?:\|[^!]*)?!`)
	jiraWikiColorRe      = regexp.MustCompile(`\{color(?::[^}]*)?\}`)
	jiraWikiBoldRe       = regexp.MustCompile(`(^|[\s(\[>"'/])\*([^*\s](?:[^*]*?[^*\s])?)\*($|[\s).,;:!?\]"'/])`)
	jiraWikiItalicRe     = regexp.MustCompile(`(^|[\s(\[>"'/])_([^_\s](?:[^_]*?[^_\s])?)_($|[\s).,;:!?\]"'/])`)
	jiraWikiStrikeRe     = regexp.MustCompile(`(^|[\s(\[>"'/])-([^-\s](?:[^-]*?[^-\s])?)-($|[\s).,;:!?\]"'/])`)
	jiraWikiUnderlineRe  = regexp.MustCompile(`(^|[\s(\[>"'/])\+([^+\s](?:[^+]*?[^+\s])?)\+($|[\s).,;:!?\]"'/])`)
	jiraWikiCiteRe       = regexp.MustCompile(`\?\?(\S(?:.*?\S)?)\?\?`)
)

func jiraWikiToMarkdown(s string) string {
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
		if m := jiraWikiCodeStartRe.FindStringSubmatch(line); m != nil {
			inTable = false
			codeEnd = "{" + m[1] + "}"
			lang := ""
			if m[1] == "code" {
				lang = jiraWikiCodeLang(m[2])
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
		if m := jiraWikiQuoteRe.FindStringSubmatch(line); m != nil {
			inTable = false
			tag := "{" + m[1] + "}"
			rest := m[2]
			if idx := strings.Index(rest, tag); idx >= 0 { // {quote}text{quote}
				q := quote
				quote = true
				emit(jiraWikiInline(rest[:idx]))
				quote = q
				continue
			}
			if strings.TrimSpace(rest) == "" && quote {
				quote = false
				continue
			}
			quote = !quote
			if strings.TrimSpace(rest) != "" {
				emit(jiraWikiInline(rest))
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
			cells := jiraWikiCells(trimmed)
			for k := range cells {
				cells[k] = strings.ReplaceAll(jiraWikiInline(cells[k]), "|", `\|`)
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
		case jiraWikiRuleRe.MatchString(line):
			emit("---")
		case jiraWikiHeadingRe.MatchString(line):
			m := jiraWikiHeadingRe.FindStringSubmatch(line)
			n, _ := strconv.Atoi(m[1])
			emit(strings.Repeat("#", n) + " " + jiraWikiInline(m[2]))
		case jiraWikiBqRe.MatchString(line):
			emit("> " + jiraWikiInline(jiraWikiBqRe.FindStringSubmatch(line)[1]))
		case jiraWikiListRe.MatchString(line):
			m := jiraWikiListRe.FindStringSubmatch(line)
			emit(jiraWikiListPrefix(m[1]) + jiraWikiInline(m[2]))
		default:
			emit(jiraWikiInline(line))
		}
	}
	if inCode {
		out = append(out, "```")
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func jiraWikiCodeLang(opts string) string {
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

// jiraWikiListPrefix turns "*", "#", "**", "#*" … into an indented Markdown list marker.
func jiraWikiListPrefix(markers string) string {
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

// jiraWikiCells splits a table row on | / || while ignoring pipes inside [...] and {...}.
func jiraWikiCells(row string) []string {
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

func jiraWikiInline(s string) string {
	var holds []string
	hold := func(v string) string {
		holds = append(holds, v)
		return "\x00" + strconv.Itoa(len(holds)-1) + "\x00"
	}
	s = jiraWikiMonoRe.ReplaceAllStringFunc(s, func(m string) string {
		inner := jiraWikiMonoRe.FindStringSubmatch(m)[1]
		if strings.Contains(inner, "`") {
			return hold("`` " + inner + " ``")
		}
		return hold("`" + inner + "`")
	})
	s = jiraWikiUserRe.ReplaceAllStringFunc(s, func(m string) string {
		return hold("@" + jiraWikiUserRe.FindStringSubmatch(m)[1])
	})
	s = jiraWikiAttachLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		return hold("📎 " + jiraWikiAttachLinkRe.FindStringSubmatch(m)[1])
	})
	s = jiraWikiLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		p := jiraWikiLinkRe.FindStringSubmatch(m)
		text, target := strings.TrimSpace(p[1]), strings.TrimSpace(p[2])
		if !jiraSafeURL(target) {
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
	s = jiraWikiBareLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		u := jiraWikiBareLinkRe.FindStringSubmatch(m)[1]
		return hold("[" + u + "](" + u + ")")
	})
	s = jiraWikiImageRe.ReplaceAllStringFunc(s, func(m string) string {
		return hold("📎 " + strings.TrimSpace(jiraWikiImageRe.FindStringSubmatch(m)[1]))
	})
	s = jiraWikiColorRe.ReplaceAllString(s, "")
	// Each emphasis kind in its own loop (adjacent matches share boundary characters, so a few passes
	// are needed) — and bold strictly before italic, whose "*" output must not be read as wiki bold.
	for _, r := range []struct {
		re   *regexp.Regexp
		repl string
	}{
		{jiraWikiBoldRe, "$1**$2**$3"},
		{jiraWikiItalicRe, "$1*$2*$3"},
		{jiraWikiStrikeRe, "$1~~$2~~$3"},
		{jiraWikiUnderlineRe, "$1$2$3"},
	} {
		for i := 0; i < 3; i++ {
			s = r.re.ReplaceAllString(s, r.repl)
		}
	}
	s = jiraWikiCiteRe.ReplaceAllString(s, "*$1*")
	s = strings.ReplaceAll(s, `\\`, "  \n")
	for i := len(holds) - 1; i >= 0; i-- {
		s = strings.ReplaceAll(s, "\x00"+strconv.Itoa(i)+"\x00", holds[i])
	}
	return s
}
