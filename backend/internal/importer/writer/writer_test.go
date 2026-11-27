package writer

import "testing"

func TestNormalizeProjectKey(t *testing.T) {
	for in, want := range map[string]string{"abc": "ABC", "my-project": "MYPROJECT", "42web": "WEB", "x": "XP", "website-relaunch-2026": "WEBSITEREL"} {
		if got := NormalizeProjectKey(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}
