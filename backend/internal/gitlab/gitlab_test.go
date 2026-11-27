package gitlab

import "testing"

func TestGitLabKeyMatching(t *testing.T) {
	re := gitlabKeyRe("WEB")
	cases := map[string][]int64{
		"WEB-1 and web-2":        {1, 2},
		"feature/web-12-login":   {12},
		"XWEB-3 YWEB-4":          nil,
		"WEB-5x WEB-6":           {5, 6},
		"(WEB-7)":                {7},
		"WEB-":                   nil,
		"WEB-8, WEB-8 again":     {8},
		"fix_WEB-9":              {9},
		"WEB-10WEB-11 WEBWEB-12": {10},
		"WEB-1234567890":         nil,
	}
	for in, want := range cases {
		got := gitlabIssueNumbers(re, in)
		if len(got) != len(want) {
			t.Errorf("%q: got %v want %v", in, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%q: got %v want %v", in, got, want)
			}
		}
	}
}
