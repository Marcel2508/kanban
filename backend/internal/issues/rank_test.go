package issues

import (
	"errors"
	"kanban/internal/httpx"
	"kanban/internal/store"
	"kanban/internal/store/storetest"
	"testing"
)

func ranks(t *testing.T, db *store.DB, pid int64) map[int64]float64 {
	t.Helper()
	rows, err := db.Query(`SELECT id, rank FROM issues WHERE project_id = ?`, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var id int64
		var r float64
		if err := rows.Scan(&id, &r); err != nil {
			t.Fatal(err)
		}
		out[id] = r
	}
	return out
}

func TestRebalanceKeepsOrder(t *testing.T) {
	db := storetest.Open(t)
	pid, lane := storetest.Project(t, db, "WEB")
	other, otherLane := storetest.Project(t, db, "OPS")
	c := storetest.Issue(t, db, pid, lane, 3, "c", 5)
	a := storetest.Issue(t, db, pid, lane, 1, "a", 1)
	b := storetest.Issue(t, db, pid, lane, 2, "b", 1) // same rank as a: id breaks the tie
	foreign := storetest.Issue(t, db, other, otherLane, 1, "x", 1)

	if err := rebalance(db, pid); err != nil {
		t.Fatal(err)
	}
	r := ranks(t, db, pid)
	if r[a] != RankStep || r[b] != 2*RankStep || r[c] != 3*RankStep {
		t.Fatalf("ranks after rebalance: %v", r)
	}
	if got := ranks(t, db, other)[foreign]; got != 1 {
		t.Fatalf("other project touched: %v", got)
	}
}

func TestRankBetween(t *testing.T) {
	db := storetest.Open(t)
	pid, lane := storetest.Project(t, db, "WEB")
	a := storetest.Issue(t, db, pid, lane, 1, "a", 1000)
	b := storetest.Issue(t, db, pid, lane, 2, "b", 2000)
	other, otherLane := storetest.Project(t, db, "OPS")
	foreign := storetest.Issue(t, db, other, otherLane, 1, "x", 1500)

	cases := []struct {
		name       string
		prev, next *int64
		want       float64
	}{
		{"between", &a, &b, 1500},
		{"after prev, before its successor", &a, nil, 1500},
		{"after the last issue", &b, nil, 2000 + RankStep},
		{"before next, after its predecessor", nil, &b, 1500},
		{"before the first issue", nil, &a, 1000 - RankStep},
		{"no neighbours keeps the rank", nil, nil, 42},
	}
	for _, tc := range cases {
		got, err := rankBetween(db, pid, tc.prev, tc.next, 42)
		if err != nil || got != tc.want {
			t.Errorf("%s: %v, %v; want %v", tc.name, got, err, tc.want)
		}
	}

	// A neighbour from another project is rejected (no cross-project probing).
	_, err := rankBetween(db, pid, &foreign, nil, 0)
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != 400 {
		t.Fatalf("foreign neighbour: %v", err)
	}
}

func TestRankBetweenRebalancesCollisions(t *testing.T) {
	db := storetest.Open(t)
	pid, lane := storetest.Project(t, db, "WEB")
	a := storetest.Issue(t, db, pid, lane, 1, "a", 1)
	b := storetest.Issue(t, db, pid, lane, 2, "b", 1+1e-9) // gap too small for a midpoint

	got, err := rankBetween(db, pid, &a, &b, 0)
	if err != nil {
		t.Fatal(err)
	}
	r := ranks(t, db, pid)
	if r[a] != RankStep || r[b] != 2*RankStep {
		t.Fatalf("not rebalanced: %v", r)
	}
	if got != 1.5*RankStep {
		t.Fatalf("rank after rebalance: %v, want %v", got, 1.5*RankStep)
	}
}
