package issues

import (
	"strings"
	"testing"
)

func TestSnippet(t *testing.T) {
	long := strings.Repeat("ä", 100) + " Treffer " + strings.Repeat("ö", 200)
	s := snippet(long, "TREFFER")
	if !strings.HasPrefix(s, "…") || !strings.HasSuffix(s, "…") || !strings.Contains(s, "Treffer") || len([]rune(s)) != 122 {
		t.Fatalf("snippet = %q (%d runes)", s, len([]rune(s)))
	}
	if !strings.HasPrefix(s, "…"+strings.Repeat("ä", 39)+" Treffer") {
		t.Fatalf("window does not start 40 runes before the match: %q", s)
	}
	for _, c := range []struct{ text, query, want string }{
		{"short\n\ntext", "text", "short text"},
		{"no match", "xyz", ""},
		{"see  the\n refund", "the   refund", "see the refund"}, // whitespace in the query is collapsed too
		// Only word starts match: the window goes to "the", not into "whether".
		{"whether " + strings.Repeat("x ", 60) + "the end", "the", "…" + strings.Repeat("x ", 20) + "the end"},
		// Case is ignored for umlauts too: the first "Ärger" is the match.
		{strings.Repeat("x", 200) + " Ärger und ärger", "ärger", "…" + strings.Repeat("x", 39) + " Ärger und ärger"},
		// Folding keeps rune positions, also for letters whose lower case is shorter in bytes (İ → i).
		{strings.Repeat("İ", 60) + " Treffer", "treffer", "…" + strings.Repeat("İ", 39) + " Treffer"},
	} {
		if got := snippet(c.text, c.query); got != c.want {
			t.Fatalf("snippet(%q, %q) = %q, want %q", c.text, c.query, got, c.want)
		}
	}
}

func TestSnippetStripsMarkdown(t *testing.T) {
	desc := "## Acceptance criteria\n\n- [ ] The **refund** button _works_\n" +
		"1. see [the ticket](https://example.com/T-1) and ![shot](a.png)\n> quoted `code`\n\n---\n```go\nfmt.Println()\n```"
	want := "Acceptance criteria The refund button works see the ticket and shot quoted code fmt.Println()"
	if got := snippet(desc, "refund"); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	// snake_case and arithmetic stay as they are.
	if got := snippet("call snake_case_name with 2*3*4", "snake"); got != "call snake_case_name with 2*3*4" {
		t.Fatalf("got %q", got)
	}
	// A query with Markdown syntax still finds its match in the raw text.
	if got := snippet("use **bold** here", "**bold**"); got != "use **bold** here" {
		t.Fatalf("got %q", got)
	}
}
