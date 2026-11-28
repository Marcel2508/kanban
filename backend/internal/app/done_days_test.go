package app

import "testing"

// done_days is a per-user board setting (default 14, 0 = show all done issues).
func TestMeDoneDays(t *testing.T) {
	f := newFixture(t)
	var me Me
	f.member.must("GET", "/api/me", nil, 200, &me)
	if me.User.DoneDays != 14 {
		t.Fatalf("default done_days = %d", me.User.DoneDays)
	}
	for _, v := range []int{7, 0, 365} {
		f.member.must("PATCH", "/api/me", map[string]any{"done_days": v}, 200, nil)
		f.member.must("GET", "/api/me", nil, 200, &me)
		if me.User.DoneDays != v {
			t.Fatalf("done_days = %d, want %d", me.User.DoneDays, v)
		}
	}
	for _, bad := range []int{-1, 366} {
		if st, _ := f.member.do("PATCH", "/api/me", map[string]any{"done_days": bad}); st != 400 {
			t.Fatalf("done_days %d accepted: %d", bad, st)
		}
	}
	// other users are not affected
	f.owner.must("GET", "/api/me", nil, 200, &me)
	if me.User.DoneDays != 14 {
		t.Fatalf("owner done_days changed: %d", me.User.DoneDays)
	}
}
