package issues

import (
	"testing"
	"time"
)

func TestOneTimeLinksExpireAndWorkOnce(t *testing.T) {
	var l OneTimeLinks
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	a := l.create(oneTimeLink{kind: linkUpload, userID: 1, key: "WEB-1"}, now)
	if _, ok := l.take(a, linkDownload, now); ok {
		t.Fatal("upload link accepted as download link")
	}
	if v, ok := l.take(a, linkUpload, now.Add(LinkTTL-time.Second)); !ok || v.userID != 1 || v.key != "WEB-1" {
		t.Fatalf("fresh link: %+v %v", v, ok)
	}
	if _, ok := l.take(a, linkUpload, now); ok {
		t.Fatal("link worked twice")
	}
	b := l.create(oneTimeLink{kind: linkDownload, userID: 1, attachmentID: 7}, now)
	if _, ok := l.take(b, linkDownload, now.Add(LinkTTL)); ok {
		t.Fatal("expired link accepted")
	}
	// expired links are pruned, and the map stays bounded
	l.create(oneTimeLink{kind: linkUpload, userID: 1}, now)
	for i := 0; i < maxLinks+10; i++ {
		l.create(oneTimeLink{kind: linkUpload, userID: 2}, now.Add(LinkTTL+time.Minute))
	}
	if n := len(l.m); n > maxLinks {
		t.Fatalf("%d links kept", n)
	}
}
