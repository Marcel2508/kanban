package ratelimit

import (
	"testing"
	"time"

	"kanban/internal/clock"
)

func TestLimiterWindow(t *testing.T) {
	c := clock.NewFake(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	l := New(10*time.Minute, c)
	for i := 0; i < 3; i++ {
		if l.Blocked("ip", 3) {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail("ip")
		c.Advance(time.Minute)
	}
	if !l.Blocked("ip", 3) {
		t.Fatal("not blocked after 3 failures")
	}
	if l.Blocked("other", 3) {
		t.Fatal("keys must be independent")
	}
	c.Advance(9 * time.Minute) // first failure leaves the window
	if l.Blocked("ip", 3) {
		t.Fatal("still blocked after the window slid")
	}
	c.Advance(time.Hour)
	l.Blocked("ip", 3)
	if l.Len() != 0 {
		t.Fatalf("stale key kept: %d", l.Len())
	}
}

func TestLimiterBoundsMemory(t *testing.T) {
	c := clock.NewFake(time.Unix(0, 0))
	l := New(time.Minute, c)
	for i := 0; i < maxKeys; i++ {
		l.Fail(string(rune('a'+i%26)) + time.Duration(i).String())
	}
	c.Advance(2 * time.Minute)
	l.Fail("fresh")
	if l.Len() != 1 {
		t.Fatalf("expected stale keys to be dropped, have %d", l.Len())
	}
}
