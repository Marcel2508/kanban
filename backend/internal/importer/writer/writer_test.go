package writer

import "testing"

func TestNormalizeProjectKey(t *testing.T) {
	for in, want := range map[string]string{"abc": "ABC", "my-project": "MYPROJECT", "42web": "WEB", "x": "XP", "website-relaunch-2026": "WEBSITEREL"} {
		if got := NormalizeProjectKey(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestRewriteTextMentions(t *testing.T) {
	w := &importWriter{mentions: map[string]string{"jdoe": "john", "anna": "anna.schmidt"}}
	for in, want := range map[string]string{
		"@jdoe and @Anna, @unknown":               "@john and @anna.schmidt, @unknown",
		"mail jdoe@example.com or @jdoe.":         "mail jdoe@example.com or @john.",
		"(@jdoe) @jdoe-x @anna.smith":             "(@john) @jdoe-x @anna.smith",
		"see https://example.com/@jdoe":           "see https://example.com/@jdoe",
		"`@jdoe` but @jdoe, ``a ` @jdoe``":        "`@jdoe` but @john, ``a ` @jdoe``",
		"unclosed ` @jdoe":                        "unclosed ` @john",
		"@jdoe\n```java\n@jdoe\n```\nafter @jdoe": "@john\n```java\n@jdoe\n```\nafter @john",
		"~~~\n@anna\n":                            "~~~\n@anna\n",
		"  ```\n  @anna\n  ```\n@anna":            "  ```\n  @anna\n  ```\n@anna.schmidt",
	} {
		if got := w.rewriteText(in); got != want {
			t.Errorf("rewriteText(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestRewriteAttachmentRefs(t *testing.T) {
	w := &importWriter{attachments: map[string]localAttachment{"1": {id: 7, image: true}, "2": {id: 8}}}
	for in, want := range map[string]string{
		"![a.png](attachment:1) [📎 b.txt](attachment:2)":            "![a.png](/api/attachments/7?inline=1) [📎 b.txt](/api/attachments/8)",
		`![c.png](attachment:9) and [📎 d \[1\].txt](attachment:10)`: `📎 c.png and 📎 d \[1\].txt`,
		"[](attachment:11) raw attachment:12":                       "📎 11 raw attachment:12",
		"no refs":                                                   "no refs",
	} {
		if got := w.rewriteAttachmentRefs(in); got != want {
			t.Errorf("rewriteAttachmentRefs(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}
