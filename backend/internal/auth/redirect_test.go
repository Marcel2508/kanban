package auth

import "testing"

func TestSafeRedirect(t *testing.T) {
	if got := safeRedirect("/p/WEB/board?issue=WEB-2"); got != "/p/WEB/board?issue=WEB-2" {
		t.Errorf("valid redirect changed: %q", got)
	}
	for _, bad := range []string{"https://evil.example", "//evil.example/x", "/\\evil.example", "javascript:alert(1)",
		"/\r\nSet-Cookie:x=y", "http:/evil", "/api/auth/logout", "\\\\evil", "/ok\\@evil", ""} {
		if got := safeRedirect(bad); got != "/" {
			t.Errorf("safeRedirect(%q) = %q, want /", bad, got)
		}
	}
}
