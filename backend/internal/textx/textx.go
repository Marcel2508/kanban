// Package textx contains the input cleaning and length rules shared by the API handlers:
// single-line names and titles, rune-based truncation, LIKE escaping and e-mail checks.
package textx

import (
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"kanban/internal/httpx"
)

// Size limits for free-text fields (runes).
const (
	MaxDescription = 100_000
	MaxComment     = 50_000
	MaxShortText   = 120 // names of projects, lanes, sprints
	MaxMediumText  = 5_000
	maxNameRunes   = 100
	maxTitleRunes  = 300
)

// TooLong returns a 400 "too_long" API error when s exceeds max runes, else nil.
func TooLong(s string, max int, field string) error {
	if utf8.RuneCountInString(s) > max {
		return httpx.NewError(http.StatusBadRequest, "too_long", fmt.Sprintf("%s is too long (max %d characters)", field, max))
	}
	return nil
}

// CleanName makes display names single-line, strips control characters and caps the length
// at 100 runes. Names end up in e-mail subjects, logs and the UI.
func CleanName(s string) string {
	s = strings.Join(strings.Fields(CleanLine(s)), " ")
	return CutRunes(s, maxNameRunes)
}

// CleanTitle makes issue titles single-line and caps them at 300 runes.
func CleanTitle(t string) string {
	return CutRunes(strings.Join(strings.Fields(t), " "), maxTitleRunes)
}

// CleanLine replaces control characters with spaces.
func CleanLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// RuneLen returns the number of runes in s.
func RuneLen(s string) int { return utf8.RuneCountInString(s) }

// CutRunes shortens s to at most n runes (no ellipsis), trimming trailing white space.
func CutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimRightFunc(string([]rune(s)[:n]), unicode.IsSpace)
}

// Truncate trims s and shortens it to n runes, appending "…" when it was cut.
func Truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n])) + "…"
}

// Fold lower-cases every letter, rune by rune (Unicode, so "Ü" → "ü"; the number of runes stays the
// same): the case-insensitive form text search compares. SQLite's own LIKE ignores case only for A–Z.
func Fold(s string) string { return strings.Map(unicode.ToLower, s) }

// WordIndex returns the byte index of the first occurrence of query in text that starts a word (it is
// at the start or follows a character that is neither letter nor digit), or -1. A query that itself
// starts with punctuation ("#12", ".env") may start anywhere. Both are compared as given: fold them
// first for a case-insensitive search. So "the" finds "the" and "theme", but not "whether".
func WordIndex(text, query string) int {
	if query == "" {
		return -1
	}
	first, _ := utf8.DecodeRuneInString(query)
	anywhere := !isWordRune(first)
	for from := 0; from <= len(text); {
		i := strings.Index(text[from:], query)
		if i < 0 {
			return -1
		}
		at := from + i
		if prev, _ := utf8.DecodeLastRuneInString(text[:at]); anywhere || at == 0 || !isWordRune(prev) {
			return at
		}
		_, size := utf8.DecodeRuneInString(text[at:])
		from = at + size
	}
	return -1
}

// ContainsWord reports whether query occurs at the start of a word of text, ignoring case.
func ContainsWord(text, query string) bool { return WordIndex(Fold(text), Fold(query)) >= 0 }

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// LikePrefix returns a SQL LIKE pattern matching values that start with s (ESCAPE '\').
func LikePrefix(s string) string { return likeEscaper.Replace(s) + "%" }

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// ValidEmail reports whether e is a plain address (no display name, no angle brackets).
func ValidEmail(e string) bool {
	if !emailRe.MatchString(e) {
		return false
	}
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && a.Name == ""
}

// SplitList splits a comma/space/newline separated list and drops empty entries.
func SplitList(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}
