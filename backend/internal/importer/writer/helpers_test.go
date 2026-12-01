package writer

import (
	"strings"
	"testing"

	"kanban/internal/importer"
)

func TestRewriteKeys(t *testing.T) {
	w := &importWriter{keyChanges: map[string]string{"OLD-1": "NEW-7", "OLD-2": "NEW-8"}}
	for in, want := range map[string]string{
		"see OLD-1 and old-2":        "see NEW-7 and NEW-8",
		"OLD-10 stays, OLD-1x too":   "OLD-10 stays, OLD-1x too",
		"(OLD-1), [OLD-2]":           "(NEW-7), [NEW-8]",
		"OTHER-1 is not ours":        "OTHER-1 is not ours",
		"":                           "",
		"in `code` OLD-1 too: OLD-1": "in `code` NEW-7 too: NEW-7",
	} {
		if got := w.rewriteKeys(in); got != want {
			t.Errorf("rewriteKeys(%q) = %q, want %q", in, got, want)
		}
	}
	if got := (&importWriter{}).rewriteKeys("OLD-1"); got != "OLD-1" {
		t.Errorf("without key changes: %q", got)
	}
}

func TestOldKey(t *testing.T) {
	w := &importWriter{srcKey: "SRC"}
	for _, c := range []struct {
		is   importer.Issue
		want string
	}{
		{importer.Issue{Key: "abc-3", Number: 9}, "ABC-3"},
		{importer.Issue{Number: 9}, "SRC-9"},
		{importer.Issue{}, ""},
	} {
		if got := w.oldKey(&c.is); got != c.want {
			t.Errorf("oldKey(%+v) = %q, want %q", c.is, got, c.want)
		}
	}
	if got := (&importWriter{}).oldKey(&importer.Issue{Number: 9}); got != "" {
		t.Errorf("without source key: %q", got)
	}
}

func TestOutsideCode(t *testing.T) {
	upper := func(s string) string { return strings.ToUpper(s) }
	for in, want := range map[string]string{
		"a `b` c":                     "A `b` C",
		"a ``b ` c`` d":               "A ``b ` c`` D",
		"a ` b":                       "A ` B",
		"x\n```\ncode\n```\ny":        "X\n```\ncode\n```\nY",
		"x\n~~~go\ncode\n~~~\ny":      "X\n~~~go\ncode\n~~~\nY",
		"x\n```\nunclosed fence\nend": "X\n```\nunclosed fence\nend",
	} {
		if got := outsideCode(in, upper); got != want {
			t.Errorf("outsideCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUniqueUsername(t *testing.T) {
	w := &importWriter{}
	taken := map[string]int64{"anna": 1, "anna2": 2, "user": 3}
	for in, want := range map[string]string{
		"Anna":                  "Anna3",
		"bob smith":             "bob.smith",
		"--x--":                 "user2",
		"ä":                     "user2",
		strings.Repeat("a", 40): strings.Repeat("a", 28),
		"john.doe@example.com":  "john.doe.example.com",
		"..trimmed..":           "trimmed",
	} {
		if got := w.uniqueUsername(in, taken); got != want {
			t.Errorf("uniqueUsername(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDatesAndTimes(t *testing.T) {
	for in, want := range map[string]any{
		"2026-03-01":            "2026-03-01",
		" 2026-03-01T10:00:00Z": "2026-03-01",
		"2026-02-30":            nil,
		"":                      nil,
	} {
		if got := validDay(in); got != want {
			t.Errorf("validDay(%q) = %v, want %v", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"2026-03-01T10:00:00+02:00":    "2026-03-01T08:00:00Z",
		"2026-03-01T10:00:00.123+0200": "2026-03-01T08:00:00Z",
		"2026-03-01 10:00:00":          "2026-03-01T10:00:00Z",
		"2026-03-01":                   "2026-03-01T00:00:00Z",
		"yesterday":                    "DEF",
	} {
		if got := importTime(in, "DEF"); got != want {
			t.Errorf("importTime(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSanitizeFilename(t *testing.T) {
	for in, want := range map[string]string{
		"report.pdf":             "report.pdf",
		"../../etc/passwd":       "passwd",
		`C:\Users\a\b.txt`:       "b.txt",
		"a\x00b\x1fc\x7f.txt":    "abc.txt",
		"":                       "file",
		"/":                      "file",
		strings.Repeat("ä", 250): strings.Repeat("ä", 200),
	} {
		if got := sanitizeFilename(in); got != want {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFirstNonEmpty(t *testing.T) {
	if got := firstNonEmpty("", "  ", " b ", "c"); got != "b" {
		t.Errorf("got %q", got)
	}
	if got := firstNonEmpty(" ", ""); got != "" {
		t.Errorf("got %q", got)
	}
}
