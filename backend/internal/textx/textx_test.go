package textx

import (
	"errors"
	"strings"
	"testing"

	"kanban/internal/httpx"
)

func TestCleaning(t *testing.T) {
	cases := []struct {
		fn       func(string) string
		in, want string
	}{
		{CleanName, "  Anna\n\tMüller\x00 ", "Anna Müller"},
		{CleanName, strings.Repeat("ä", 150), strings.Repeat("ä", 100)},
		{CleanTitle, "Fix\r\nthe   bug", "Fix the bug"},
		{CleanTitle, strings.Repeat("x", 400), strings.Repeat("x", 300)},
		{CleanLine, "a\x07b", "a b"},
	}
	for _, c := range cases {
		if got := c.fn(c.in); got != c.want {
			t.Errorf("%q → %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTruncation(t *testing.T) {
	if got := Truncate("  hello world  ", 5); got != "hello…" {
		t.Errorf("Truncate: %q", got)
	}
	if got := Truncate("short", 5); got != "short" {
		t.Errorf("Truncate keeps short strings: %q", got)
	}
	if got := CutRunes("äöü xyz", 4); got != "äöü" {
		t.Errorf("CutRunes trims trailing space: %q", got)
	}
	if RuneLen("äöü") != 3 {
		t.Error("RuneLen counts runes")
	}
}

func TestTooLong(t *testing.T) {
	if TooLong("äöü", 3, "name") != nil {
		t.Fatal("3 runes fit into 3")
	}
	err := TooLong("äöüx", 3, "name")
	var ae *httpx.Error
	if !errors.As(err, &ae) || ae.Status != 400 || ae.Code != "too_long" {
		t.Fatalf("got %v", err)
	}
}

func TestLikePatterns(t *testing.T) {
	if got := LikeContains(`50%_a\b`); got != `%50\%\_a\\b%` {
		t.Errorf("LikeContains: %s", got)
	}
	if got := LikePrefix("sso_"); got != `sso\_%` {
		t.Errorf("LikePrefix: %s", got)
	}
}

func TestValidEmail(t *testing.T) {
	for _, ok := range []string{"a@b.de", "first.last+tag@example.co.uk"} {
		if !ValidEmail(ok) {
			t.Errorf("%s rejected", ok)
		}
	}
	for _, bad := range []string{"", "a@b", "x,y@z.de", "Anna <a@b.de>", "a b@c.de"} {
		if ValidEmail(bad) {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestSplitList(t *testing.T) {
	got := SplitList(" openid, email\nprofile ,, ")
	if strings.Join(got, "|") != "openid|email|profile" {
		t.Fatalf("got %v", got)
	}
}
