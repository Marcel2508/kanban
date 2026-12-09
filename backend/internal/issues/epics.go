package issues

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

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

func strOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// releaseChildren takes every issue out of epic id (the issue stops being an epic) and records it.
func releaseChildren(q store.Querier, epicID, userID int64, epicKey string) error {
	ids, err := store.IDs(q, `SELECT id FROM issues WHERE epic_id = ?`, epicID)
	if err != nil {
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
func (p *issuePatch) applyEpicFields(raw map[string]json.RawMessage, newType *int64) error {
	tx, s, userID := p.tx, p.issue, p.userID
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
				if err := p.change("start_date", nil, "start_date", *s.StartDate, ""); err != nil {
					return err
				}
			}
			if s.TargetDate != nil {
				if err := p.change("target_date", nil, "target_date", *s.TargetDate, ""); err != nil {
					return err
				}
			}
			if s.StartAfterRelease {
				if err := p.change("start_after_release", false, "start_after_release", "on", ""); err != nil {
					return err
				}
			}
		}
		if v, ok := raw["start_after_release"]; ok {
			on, err := parseFlag(v)
			if err != nil {
				return err
			}
			if on {
				return errEpicDates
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
		return p.change("epic_id", eid, "epic", issueKeyOf(tx, s.EpicID), issueKeyOf(tx, eid))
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
			if err := p.change("parent_id", nil, "parent", issueKeyOf(tx, s.ParentID), ""); err != nil {
				return err
			}
		}
		if s.SprintID != nil && !sprintClosed(tx, *s.SprintID) { // a closed sprint is history and stays
			if err := p.change("sprint_id", nil, "sprint", sprintName(tx, s.SprintID), ""); err != nil {
				return err
			}
		}
		if s.EpicID != nil {
			if err := p.change("epic_id", nil, "epic", issueKeyOf(tx, s.EpicID), ""); err != nil {
				return err
			}
		}
	}
	start, target, after := s.StartDate, s.TargetDate, s.StartAfterRelease
	if !wasEpic {
		start, target, after = nil, nil, false
	}
	newStart, newTarget, newAfter := start, target, after
	if v, ok := raw["start_date"]; ok {
		if newStart, err = parseDate(v); err != nil {
			return err
		}
		// a start date of its own replaces "from the previous release"
		if newStart != nil {
			newAfter = false
		}
	}
	if v, ok := raw["start_after_release"]; ok {
		if newAfter, err = parseFlag(v); err != nil {
			return err
		}
	}
	// "from the previous release" has no stored date: it is computed from the versions
	if newAfter {
		newStart = nil
	}
	if newAfter != after {
		o, n := "", "on"
		if after {
			o, n = "on", ""
		}
		if err := p.change("start_after_release", newAfter, "start_after_release", o, n); err != nil {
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
	if !eqPtr(newStart, start) {
		if err := p.change("start_date", newStart, "start_date", strOrEmpty(start), strOrEmpty(newStart)); err != nil {
			return err
		}
	}
	if !eqPtr(newTarget, target) {
		if err := p.change("target_date", newTarget, "target_date", strOrEmpty(target), strOrEmpty(newTarget)); err != nil {
			return err
		}
	}
	return nil
}

func sprintClosed(q store.Querier, id int64) bool {
	return store.ScalarString(q, `SELECT state FROM sprints WHERE id = ?`, &id) == "closed"
}

// parseFlag reads a JSON boolean (null: false).
func parseFlag(v json.RawMessage) (bool, error) {
	var b *bool
	if err := json.Unmarshal(v, &b); err != nil {
		return false, httpx.BadRequest("start_after_release must be true or false")
	}
	return b != nil && *b, nil
}
