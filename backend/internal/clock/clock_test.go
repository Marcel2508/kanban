package clock

import (
	"testing"
	"time"
)

func TestFake(t *testing.T) {
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.FixedZone("CET", 3600))
	f := NewFake(start)
	f.Advance(90 * time.Second)
	if got := Stamp(f); got != "2026-03-01T09:01:30Z" {
		t.Fatalf("Stamp: %s", got)
	}
	f.Set(start)
	if !f.Now().Equal(start) {
		t.Fatal("Set")
	}
	if d := time.Since(System{}.Now()); d < 0 || d > time.Second {
		t.Fatal("System clock is off")
	}
}
