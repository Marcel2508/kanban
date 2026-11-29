package issues

import (
	"testing"
	"time"
)

func TestUploadLinksExpireAndWorkOnce(t *testing.T) {
	var l UploadLinks
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	a := l.create(1, "WEB-1", now)
	if v, ok := l.take(a, now.Add(UploadLinkTTL-time.Second)); !ok || v.userID != 1 || v.key != "WEB-1" {
		t.Fatalf("fresh link: %+v %v", v, ok)
	}
	if _, ok := l.take(a, now); ok {
		t.Fatal("link worked twice")
	}
	b := l.create(1, "WEB-1", now)
	if _, ok := l.take(b, now.Add(UploadLinkTTL)); ok {
		t.Fatal("expired link accepted")
	}
	// expired links are pruned, and the map stays bounded
	l.create(1, "WEB-1", now)
	for i := 0; i < maxUploadLinks+10; i++ {
		l.create(2, "WEB-2", now.Add(UploadLinkTTL+time.Minute))
	}
	if n := len(l.m); n > maxUploadLinks {
		t.Fatalf("%d links kept", n)
	}
}
