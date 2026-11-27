package issues

import (
	"database/sql"
	"errors"
	"kanban/internal/httpx"
	"kanban/internal/store"
)

// Ranking: issues of a project share one float rank (backlog and board order). A move
// takes the midpoint between its new neighbours; when the gap gets too small, all ranks of
// the project are renumbered (rebalance) while keeping their order.

// RankStep is the gap between neighbouring ranks after a rebalance (and for appended issues).
const RankStep = 1024.0

func rankOf(q store.Querier, pid, id int64) (float64, error) {
	var r float64
	err := q.QueryRow(`SELECT rank FROM issues WHERE id = ? AND project_id = ?`, id, pid).Scan(&r)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, httpx.BadRequest("invalid neighbour issue")
	}
	return r, err
}

// rebalance renumbers all ranks of a project (1024, 2048, …) keeping the current order.
// The order is read completely first, then written; a single correlated UPDATE
// would see partially updated rows and could scramble the order.
func rebalance(q store.Querier, pid int64) error {
	rows, err := q.Query(`SELECT id FROM issues WHERE project_id = ? ORDER BY rank, id`, pid)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := q.Exec(`UPDATE issues SET rank = ? WHERE id = ?`, float64(i+1)*RankStep, id); err != nil {
			return err
		}
	}
	return nil
}

// rankBetween returns a rank that sorts directly after prev and before next.
func rankBetween(q store.Querier, pid int64, prevID, nextID *int64, current float64) (float64, error) {
	for attempt := 0; attempt < 2; attempt++ {
		switch {
		case prevID != nil && nextID != nil:
			pr, err := rankOf(q, pid, *prevID)
			if err != nil {
				return 0, err
			}
			nr, err := rankOf(q, pid, *nextID)
			if err != nil {
				return 0, err
			}
			if nr-pr > 1e-6 {
				return (pr + nr) / 2, nil
			}
			if attempt == 0 {
				if err := rebalance(q, pid); err != nil {
					return 0, err
				}
				continue
			}
			return pr + 1e-7, nil
		case prevID != nil:
			pr, err := rankOf(q, pid, *prevID)
			if err != nil {
				return 0, err
			}
			// Place right after prev; take the midpoint to the following issue if any.
			var nr sql.NullFloat64
			if err := q.QueryRow(`SELECT MIN(rank) FROM issues WHERE project_id = ? AND rank > ?`, pid, pr).Scan(&nr); err != nil {
				return 0, err
			}
			if !nr.Valid {
				return pr + RankStep, nil
			}
			if nr.Float64-pr > 1e-6 {
				return (pr + nr.Float64) / 2, nil
			}
			if attempt == 0 {
				if err := rebalance(q, pid); err != nil {
					return 0, err
				}
				continue
			}
			return pr + 1e-7, nil
		case nextID != nil:
			nr, err := rankOf(q, pid, *nextID)
			if err != nil {
				return 0, err
			}
			var pr sql.NullFloat64
			if err := q.QueryRow(`SELECT MAX(rank) FROM issues WHERE project_id = ? AND rank < ?`, pid, nr).Scan(&pr); err != nil {
				return 0, err
			}
			if !pr.Valid {
				return nr - RankStep, nil
			}
			if nr-pr.Float64 > 1e-6 {
				return (pr.Float64 + nr) / 2, nil
			}
			if attempt == 0 {
				if err := rebalance(q, pid); err != nil {
					return 0, err
				}
				continue
			}
			return nr - 1e-7, nil
		default:
			return current, nil
		}
	}
	return current, nil
}
