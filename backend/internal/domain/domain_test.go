package domain

import "testing"

func TestValidProjectKey(t *testing.T) {
	for _, ok := range []string{"AB", "WEB", "A1", "ABCDEFGHIJ"} {
		if !ValidProjectKey(ok) {
			t.Errorf("%s rejected", ok)
		}
	}
	for _, bad := range []string{"", "A", "web", "1AB", "AB-1", "ABCDEFGHIJK", "ÄB"} {
		if ValidProjectKey(bad) {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestInverseLinkType(t *testing.T) {
	cases := map[string]string{"blocks": "blocked_by", "duplicates": "duplicated_by", "relates": "relates"}
	for in, want := range cases {
		if got := InverseLinkType(in); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
}
