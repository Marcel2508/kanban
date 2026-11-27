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

// LikeContains returns a SQL LIKE pattern matching s anywhere (use with ESCAPE '\').
func LikeContains(s string) string { return "%" + likeEscaper.Replace(s) + "%" }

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
