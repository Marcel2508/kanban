package jira

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Atlassian Document Format (Jira Cloud REST v3) → Markdown.

type adfNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []adfMark      `json:"marks"`
	Content []adfNode      `json:"content"`
}

type adfMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs"`
}

func adfToMarkdown(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return strings.TrimSpace(str)
	}
	var doc adfNode
	if json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	if doc.Type != "doc" {
		return strings.TrimSpace(adfBlock(doc))
	}
	return strings.TrimSpace(adfBlocks(doc.Content, false))
}

func adfAttrStr(a map[string]any, k string) string {
	switch v := a[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func adfAttrInt(a map[string]any, k string, def int) int {
	if v, ok := a[k].(float64); ok {
		return int(v)
	}
	if v, err := strconv.Atoi(adfAttrStr(a, k)); err == nil {
		return v
	}
	return def
}

func adfBlocks(nodes []adfNode, tight bool) string {
	var parts []string
	for _, n := range nodes {
		if b := adfBlock(n); strings.TrimSpace(b) != "" {
			parts = append(parts, b)
		}
	}
	sep := "\n\n"
	if tight {
		sep = "\n"
	}
	return strings.Join(parts, sep)
}

func adfBlock(n adfNode) string {
	switch n.Type {
	case "paragraph":
		return adfInline(n.Content)
	case "heading":
		lvl := min(max(adfAttrInt(n.Attrs, "level", 1), 1), 6)
		return strings.Repeat("#", lvl) + " " + adfInline(n.Content)
	case "bulletList":
		return adfList(n.Content, false, 1)
	case "orderedList":
		return adfList(n.Content, true, adfAttrInt(n.Attrs, "order", 1))
	case "taskList", "decisionList":
		return adfTaskList(n)
	case "codeBlock":
		return "```" + adfAttrStr(n.Attrs, "language") + "\n" + adfPlain(n.Content) + "\n```"
	case "blockquote", "panel":
		return mdQuote(adfBlocks(n.Content, false))
	case "rule":
		return "---"
	case "table":
		return adfTable(n)
	case "mediaSingle", "mediaGroup":
		var lines []string
		for _, c := range n.Content {
			if c.Type == "media" {
				lines = append(lines, adfMediaRef(c))
			}
		}
		return strings.Join(lines, "\n")
	case "media":
		return adfMediaRef(n)
	case "expand", "nestedExpand":
		body := adfBlocks(n.Content, false)
		if t := adfAttrStr(n.Attrs, "title"); t != "" {
			return "**" + t + "**\n\n" + body
		}
		return body
	case "blockCard", "embedCard":
		if u := adfAttrStr(n.Attrs, "url"); safeURL(u) {
			return "[" + u + "](" + u + ")"
		}
		return ""
	case "text", "hardBreak", "mention", "emoji", "inlineCard", "date", "status", "mediaInline":
		return adfInline([]adfNode{n})
	}
	if len(n.Content) > 0 {
		return adfBlocks(n.Content, false)
	}
	return n.Text
}

func adfMediaRef(n adfNode) string {
	name := adfAttrStr(n.Attrs, "alt")
	if name == "" {
		name = adfAttrStr(n.Attrs, "filename")
	}
	if name == "" {
		name = "attachment"
	}
	return "📎 " + name
}

func adfList(items []adfNode, ordered bool, start int) string {
	var out []string
	for i, it := range items {
		marker := "- "
		if ordered {
			marker = fmt.Sprintf("%d. ", start+i)
		}
		out = append(out, indentItem(marker, adfBlocks(it.Content, true)))
	}
	return strings.Join(out, "\n")
}

func adfTaskList(n adfNode) string {
	var out []string
	for _, it := range n.Content {
		switch it.Type {
		case "taskItem":
			box := "- [ ] "
			if strings.EqualFold(adfAttrStr(it.Attrs, "state"), "DONE") {
				box = "- [x] "
			}
			out = append(out, indentItem(box, adfInline(it.Content)))
		case "decisionItem":
			out = append(out, indentItem("- ", adfInline(it.Content)))
		case "taskList", "decisionList":
			out = append(out, indentItem("  ", adfTaskList(it)))
		default:
			out = append(out, adfBlock(it))
		}
	}
	return strings.Join(out, "\n")
}

func adfTable(n adfNode) string {
	var rows [][]string
	cols := 0
	for _, r := range n.Content {
		if r.Type != "tableRow" {
			continue
		}
		var cells []string
		for _, c := range r.Content {
			txt := strings.ReplaceAll(adfBlocks(c.Content, true), "\n", " ")
			txt = strings.ReplaceAll(strings.ReplaceAll(txt, "  ", " "), "|", `\|`)
			cells = append(cells, strings.TrimSpace(txt))
		}
		cols = max(cols, len(cells))
		rows = append(rows, cells)
	}
	return mdTable(rows, cols)
}

func adfPlain(nodes []adfNode) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			b.WriteString(n.Text)
		case "hardBreak":
			b.WriteString("\n")
		default:
			b.WriteString(adfPlain(n.Content))
		}
	}
	return b.String()
}

func adfSameMarks(a, b []adfMark) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type || adfAttrStr(a[i].Attrs, "href") != adfAttrStr(b[i].Attrs, "href") {
			return false
		}
	}
	return true
}

func adfInline(nodes []adfNode) string {
	// merge adjacent text nodes with identical marks ("**a****b**" → "**ab**")
	var merged []adfNode
	for _, n := range nodes {
		if l := len(merged); l > 0 && n.Type == "text" && merged[l-1].Type == "text" && adfSameMarks(merged[l-1].Marks, n.Marks) {
			merged[l-1].Text += n.Text
			continue
		}
		merged = append(merged, n)
	}
	var b strings.Builder
	for _, n := range merged {
		switch n.Type {
		case "text":
			b.WriteString(adfMarks(n.Text, n.Marks))
		case "hardBreak":
			b.WriteString("  \n")
		case "mention":
			t := adfAttrStr(n.Attrs, "text")
			if t == "" {
				t = "user"
			}
			if !strings.HasPrefix(t, "@") {
				t = "@" + t
			}
			b.WriteString(t)
		case "emoji":
			if t := adfAttrStr(n.Attrs, "text"); t != "" {
				b.WriteString(t)
			} else {
				b.WriteString(adfAttrStr(n.Attrs, "shortName"))
			}
		case "inlineCard":
			if u := adfAttrStr(n.Attrs, "url"); safeURL(u) {
				b.WriteString("[" + u + "](" + u + ")")
			}
		case "date":
			if ms, err := strconv.ParseInt(adfAttrStr(n.Attrs, "timestamp"), 10, 64); err == nil {
				b.WriteString(time.UnixMilli(ms).UTC().Format("2006-01-02"))
			}
		case "status":
			if t := adfAttrStr(n.Attrs, "text"); t != "" {
				b.WriteString("`" + t + "`")
			}
		case "mediaInline", "media":
			b.WriteString(adfMediaRef(n))
		default:
			if len(n.Content) > 0 {
				b.WriteString(adfInline(n.Content))
			} else {
				b.WriteString(n.Text)
			}
		}
	}
	return b.String()
}

func adfMarks(text string, marks []adfMark) string {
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
			link = adfAttrStr(m.Attrs, "href")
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
	if link != "" && safeURL(link) {
		s = "[" + s + "](" + link + ")"
	}
	return lead + s + trail
}
