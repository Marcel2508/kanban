package issues

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/planning"
	"kanban/internal/store"
)

// Epics: issues of the project's epic type. An epic collects top-level issues (epic_id), never runs
// in a sprint, is never a subtask, has no subtasks and belongs to no epic. Only epics carry a start
// and target date (the roadmap). Subtasks belong to their parent's epic implicitly.

var (
	errEpicSprint  = httpx.NewError(400, "epic_sprint", "epics cannot be in a sprint")
	errEpicParent  = httpx.NewError(400, "epic_parent", "epics cannot be subtasks or have subtasks")
	errEpicNested  = httpx.NewError(400, "epic_nested", "an epic cannot belong to an epic")
	errSubtaskEpic = httpx.NewError(400, "subtask_epic", "subtasks belong to their parent's epic")
	errEpicDates   = httpx.NewError(400, "epic_dates", "start and target dates are for epics only")
	errDateOrder   = httpx.NewError(400, "date_order", "the start date must not be after the target date")
	errInvalidEpic = httpx.NewError(400, "invalid_epic", "invalid epic")
)

// checkEpic verifies that epicID is an epic of project pid.
func checkEpic(q store.Querier, pid, epicID int64) error {
	var ppid int64
	var tid sql.NullInt64
	err := q.QueryRow(`SELECT project_id, type_id FROM issues WHERE id = ?`, epicID).Scan(&ppid, &tid)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && ppid != pid) {
		return errInvalidEpic
	}
	if err != nil {
		return err
	}
	epic, err := planning.IsEpicType(q, store.NullInt(tid))
	if err != nil {
		return err
	}
	if !epic {
		return errInvalidEpic
	}
	return nil
}

// normalizeDate validates an optional YYYY-MM-DD date.
func normalizeDate(v *string) (*string, error) {
	if v == nil {
		return nil, nil
	}
	t, err := time.Parse(time.DateOnly, *v)
	if err != nil {
		return nil, httpx.BadRequest("dates must be YYYY-MM-DD or null")
	}
	s := t.Format(time.DateOnly)
	return &s, nil
}

// parseDate reads a nullable YYYY-MM-DD date from a JSON value.
func parseDate(raw json.RawMessage) (*string, error) {
	var v *string
	if json.Unmarshal(raw, &v) != nil {
		return nil, httpx.BadRequest("dates must be YYYY-MM-DD or null")
	}
	return normalizeDate(v)
}

func checkDateOrder(start, target *string) error {
	if start != nil && target != nil && *start > *target {
		return errDateOrder
	}
	return nil
}

func eqStrPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func strOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// releaseChildren takes every issue out of epic id (the issue stops being an epic) and records it.
func releaseChildren(q store.Querier, epicID, userID int64, epicKey string) error {
	rows, err := q.Query(`SELECT id FROM issues WHERE epic_id = ?`, epicID)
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
	for _, id := range ids {
		if err := AddActivity(q, id, userID, "updated", "epic", epicKey, ""); err != nil {
			return err
		}
	}
	_, err = q.Exec(`UPDATE issues SET epic_id = NULL WHERE epic_id = ?`, epicID)
	return err
}

// applyEpicFields handles the epic side of an update (in the transaction, before parent and sprint):
// becoming or ceasing to be an epic, epic membership and the roadmap dates. It removes the keys of
// raw that an epic must not change (parent, sprint, epic), so the generic code leaves them alone.
func (svc *Service) applyEpicFields(tx store.Querier, s *domain.IssueSummary, userID int64, raw map[string]json.RawMessage, newType *int64, set func(string, any)) error {
	wasEpic, err := planning.IsEpicType(tx, s.TypeID)
	if err != nil {
		return err
	}
	nowEpic, err := planning.IsEpicType(tx, newType)
	if err != nil {
		return err
	}

	if !nowEpic {
		if wasEpic { // no longer an epic: its issues leave, its dates go
			if err := releaseChildren(tx, s.ID, userID, s.Key); err != nil {
				return err
			}
			if s.StartDate != nil {
				set("start_date", nil)
				if err := AddActivity(tx, s.ID, userID, "updated", "start_date", *s.StartDate, ""); err != nil {
					return err
				}
			}
			if s.TargetDate != nil {
				set("target_date", nil)
				if err := AddActivity(tx, s.ID, userID, "updated", "target_date", *s.TargetDate, ""); err != nil {
					return err
				}
			}
		}
		for _, k := range []string{"start_date", "target_date"} {
			if v, ok := raw[k]; ok {
				d, err := parseDate(v)
				if err != nil {
					return err
				}
				if d != nil {
					return errEpicDates
				}
			}
		}
		v, ok := raw["epic_id"]
		if !ok {
			return nil
		}
		eid, err := httpx.NullableInt(v)
		if err != nil {
			return err
		}
		parent := s.ParentID
		if pv, ok := raw["parent_id"]; ok {
			if parent, err = httpx.NullableInt(pv); err != nil {
				return err
			}
		}
		// Checked before "unchanged": an issue of an epic that becomes a subtask in the same request
		// cannot keep the epic.
		if eid != nil && parent != nil {
			return errSubtaskEpic
		}
		if eqPtr(eid, s.EpicID) {
			return nil
		}
		if eid != nil {
			if *eid == s.ID {
				return errInvalidEpic
			}
			if err := checkEpic(tx, s.ProjectID, *eid); err != nil {
				return err
			}
		}
		set("epic_id", eid)
		return AddActivity(tx, s.ID, userID, "updated", "epic", issueKeyOf(tx, s.EpicID), issueKeyOf(tx, eid))
	}

	// An epic: no parent, no sprint, no epic.
	for k, e := range map[string]error{"parent_id": errEpicParent, "sprint_id": errEpicSprint, "epic_id": errEpicNested} {
		if v, ok := raw[k]; ok {
			id, err := httpx.NullableInt(v)
			if err != nil {
				return err
			}
			if id != nil {
				return e
			}
			delete(raw, k)
		}
	}
	if !wasEpic { // becoming one
		if s.SubtaskCount > 0 {
			return errEpicParent
		}
		if s.ParentID != nil {
			set("parent_id", nil)
			if err := AddActivity(tx, s.ID, userID, "updated", "parent", issueKeyOf(tx, s.ParentID), ""); err != nil {
				return err
			}
		}
		if s.SprintID != nil && !sprintClosed(tx, *s.SprintID) { // a closed sprint is history and stays
			set("sprint_id", nil)
			if err := AddActivity(tx, s.ID, userID, "updated", "sprint", sprintName(tx, s.SprintID), ""); err != nil {
				return err
			}
		}
		if s.EpicID != nil {
			set("epic_id", nil)
			if err := AddActivity(tx, s.ID, userID, "updated", "epic", issueKeyOf(tx, s.EpicID), ""); err != nil {
				return err
			}
		}
	}
	start, target := s.StartDate, s.TargetDate
	if !wasEpic {
		start, target = nil, nil
	}
	newStart, newTarget := start, target
	if v, ok := raw["start_date"]; ok {
		if newStart, err = parseDate(v); err != nil {
			return err
		}
	}
	if v, ok := raw["target_date"]; ok {
		if newTarget, err = parseDate(v); err != nil {
			return err
		}
	}
	if err := checkDateOrder(newStart, newTarget); err != nil {
		return err
	}
	if !eqStrPtr(newStart, start) {
		set("start_date", newStart)
		if err := AddActivity(tx, s.ID, userID, "updated", "start_date", strOrEmpty(start), strOrEmpty(newStart)); err != nil {
			return err
		}
	}
	if !eqStrPtr(newTarget, target) {
		set("target_date", newTarget)
		if err := AddActivity(tx, s.ID, userID, "updated", "target_date", strOrEmpty(target), strOrEmpty(newTarget)); err != nil {
			return err
		}
	}
	return nil
}

func sprintClosed(q store.Querier, id int64) bool {
	return store.ScalarString(q, `SELECT state FROM sprints WHERE id = ?`, &id) == "closed"
}
