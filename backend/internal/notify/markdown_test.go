package notify

import (
	"strings"
	"testing"
)

func TestMarkdownSubset(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain", `<div style="margin:0;">plain</div>`},
		{"**bold** and *it* and _it_ and ~~gone~~", `<strong>bold</strong> and <em>it</em> and <em>it</em> and <del>gone</del>`},
		{"check `z-index` now", `check <code style="` + mdCode + `padding:1px 4px;">z-index</code> now`},
		{"`**not bold**`", `>**not bold**</code>`},
		{"**bold `code` inside**", `<strong>bold <code`},
		{"see [docs](https://example.com/a?b=1&c=2)", `see <a href="https://example.com/a?b=1&amp;c=2" style="color:#123456;text-decoration:underline;">docs</a>`},
		{"line one\nline two", `line one<br>line two`},
		{"one\n\ntwo", `<div style="margin:0;">one</div><div style="margin:10px 0 0;">two</div>`},
		{"- a\n- **b**\n  continued\n\n1. x\n2. y", `<ul style="margin:0;padding-left:22px;"><li style="margin:2px 0;">a</li><li style="margin:2px 0;"><strong>b</strong> continued</li></ul><ol style="margin:10px 0 0;`},
		{"## Steps", `font-weight:600;">Steps</div>`},
		{"> quoted", `border-left:2px solid #d4d4dc;color:#5c5c66;">quoted</div>`},
		{"```\nif a < b {\n  **x**\n}\n```", `white-space:pre-wrap;word-wrap:break-word;overflow-wrap:anywhere;">if a &lt; b {` + "\n" + `  **x**` + "\n}</pre>"},
		// left alone: identifiers, arithmetic, lone markers
		{"snake_case_name and 2 * 3 * 4 and a*", `snake_case_name and 2 * 3 * 4 and a*`},
	}
	for _, c := range cases {
		if got := string(mdHTML(c.in, "#123456")); !strings.Contains(got, c.want) {
			t.Errorf("%q:\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

func TestMarkdownEscapesEverything(t *testing.T) {
	in := "<script>alert(1)</script>\n**<img src=x onerror=alert(1)>**\n[click](javascript:alert(1)) [rel](/api/x) [q](https://e.com/\"onmouseover=x)\n`<b>`\n```\n</pre><script>\n```"
	got := string(mdHTML(in, "#123456"))
	for _, bad := range []string{"<script", "<img", "<b>", "javascript:", `href="/api`, `"onmouseover`, "</pre><"} {
		if strings.Contains(got, bad) {
			t.Errorf("rendered %q:\n%s", bad, got)
		}
	}
	for _, want := range []string{"&lt;script&gt;alert(1)&lt;/script&gt;", "<strong>&lt;img src=x onerror=alert(1)&gt;</strong>", "click)", "rel", "&lt;b&gt;", "&lt;/pre&gt;&lt;script&gt;"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
}

func TestMarkdownPlain(t *testing.T) {
	if got := mdPlain("the **overlay** sits on `z-index`, see [docs](https://e.com) and snake_case"); got != "the overlay sits on z-index, see docs and snake_case" {
		t.Errorf("got %q", got)
	}
}
