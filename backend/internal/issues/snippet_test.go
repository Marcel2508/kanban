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
	if s := snippet("short\n\ntext", "text"); s != "short text" {
		t.Fatalf("short = %q", s)
	}
	if s := snippet("no match", "xyz"); s != "" {
		t.Fatalf("no match = %q", s)
	}
}
