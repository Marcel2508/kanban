package issues

import (
	"errors"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/store/storetest"
	"testing"
)

// A link id may be reused after the highest one is deleted: storedLink only accepts the link that still
// joins the two issues it was checked for.
func TestStoredLinkChecksItsIssues(t *testing.T) {
	db := storetest.Open(t)
	pid, lane := storetest.Project(t, db, "WEB")
	x := storetest.Issue(t, db, pid, lane, 1, "X", 1)
	y := storetest.Issue(t, db, pid, lane, 2, "Y", 2)
	p := storetest.Issue(t, db, pid, lane, 3, "P", 3)
	res, err := db.Exec(`INSERT INTO issue_links (source_id, target_id, type, created_at) VALUES (?, ?, 'blocks', '2027-01-01T00:00:00Z')`, y, x)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	ends := func(a, b int64) [2]*domain.IssueSummary {
		return [2]*domain.IssueSummary{{ID: a}, {ID: b}}
	}

	typ, src, created, err := storedLink(db, id, ends(x, y)) // either order of the ends
	if err != nil || typ != "blocks" || src != y || created != "2027-01-01T00:00:00Z" {
		t.Fatalf("storedLink = %q %d %q %v", typ, src, created, err)
	}
	if _, _, _, err := storedLink(db, id, ends(x, p)); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("other issues: %v", err)
	}
	if _, _, _, err := storedLink(db, id+1, ends(x, y)); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("missing link: %v", err)
	}
}
