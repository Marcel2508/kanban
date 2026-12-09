package issues

import (
	"database/sql"
	"net/http"
	"strconv"

	"kanban/internal/access"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/realtime"
	"kanban/internal/store"
)

// Clone serves POST /api/issues/{key}/clone: a fresh copy of the issue (optionally with its
// subtasks) in the project's first lane. Copied: title, description, type, priority, estimate,
// version, labels, sprint (unless closed), parent, epic and roadmap dates. Not copied: assignee, comments, attachments, links, watchers,
// history. The copy is linked to the original ("relates") and starts with a "cloned" activity.
func (svc *Service) Clone(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	s, role, err := svc.ForUser(u, r.PathValue("key"))
	if err != nil {
		return err
	}
	if !access.CanEdit(role) {
		return httpx.ErrForbidden
	}
	var in struct {
		Subtasks bool `json:"subtasks"`
	}
	if r.ContentLength != 0 {
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
	}

	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var lane int64
	if err := tx.QueryRow(`SELECT id FROM lanes WHERE project_id = ? ORDER BY position, id LIMIT 1`, s.ProjectID).Scan(&lane); err != nil {
		return err
	}
	// A subtask's copy stays under the same parent and, like every subtask, follows the parent's
	// current sprint (read in the transaction; s was loaded before it). A top-level copy keeps
	// the sprint unless that one is already closed.
	sprint := s.SprintID
	if s.ParentID != nil {
		if sprint, err = checkParent(tx, s.ProjectID, 0, *s.ParentID); err != nil {
			return err
		}
	} else if checkSprint(tx, s.ProjectID, sprint) != nil {
		sprint = nil
	}
	var maxRank sql.NullFloat64
	if err := tx.QueryRow(`SELECT MAX(rank) FROM issues WHERE project_id = ?`, s.ProjectID).Scan(&maxRank); err != nil {
		return err
	}
	rank := maxRank.Float64
	prefix := s.Key[:len(s.Key)-len(strconv.FormatInt(s.Number, 10))] // "WEB-"

	copyOne := func(srcID int64, srcKey string, parent *int64) (int64, string, error) {
		var num int64
		if err := tx.QueryRow(`UPDATE projects SET next_number = next_number + 1 WHERE id = ? RETURNING next_number - 1`, s.ProjectID).Scan(&num); err != nil {
			return 0, "", err
		}
		rank += RankStep
		now := store.Now()
		res, err := tx.Exec(`INSERT INTO issues (project_id, number, title, description, lane_id, sprint_id, parent_id, priority, assignee_id, reporter_id, rank, created_at, updated_at, estimate, version_id, type_id, epic_id, start_date, target_date, start_after_release)
			SELECT project_id, ?, title, description, ?, ?, ?, priority, NULL, ?, ?, ?, ?, estimate, version_id, type_id, epic_id, start_date, target_date, start_after_release FROM issues WHERE id = ?`,
			num, lane, sprint, parent, u.ID, rank, now, now, srcID)
		if err != nil {
			return 0, "", err
		}
		id, _ := res.LastInsertId()
		if _, err := tx.Exec(`INSERT INTO issue_labels (issue_id, label_id) SELECT ?, label_id FROM issue_labels WHERE issue_id = ?`, id, srcID); err != nil {
			return 0, "", err
		}
		if err := AddActivity(tx, id, u.ID, "cloned", "", srcKey, ""); err != nil {
			return 0, "", err
		}
		if err := AddWatcher(tx, id, u.ID); err != nil {
			return 0, "", err
		}
		return id, prefix + strconv.FormatInt(num, 10), nil
	}

	id, key, err := copyOne(s.ID, s.Key, s.ParentID)
	if err != nil {
		return err
	}
	if s.ParentID != nil {
		if err := AddActivity(tx, *s.ParentID, u.ID, "subtask_added", "", "", key); err != nil {
			return err
		}
	}
	if in.Subtasks && s.ParentID == nil {
		subs, err := queryIssues(tx, `WHERE i.parent_id = ? ORDER BY i.rank, i.id`, s.ID)
		if err != nil {
			return err
		}
		for _, c := range subs {
			if _, _, err := copyOne(c.ID, c.Key, &id); err != nil {
				return err
			}
		}
	}

	now := store.Now()
	if _, err := tx.Exec(`INSERT INTO issue_links (source_id, target_id, type, created_by, created_at) VALUES (?, ?, 'relates', ?, ?)`, id, s.ID, u.ID, now); err != nil {
		return err
	}
	if err := AddActivity(tx, s.ID, u.ID, "link_added", "relates", "", key); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE issues SET updated_at = ? WHERE id = ?`, now, s.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	issue, err := IssueByID(svc.DB, id)
	if err != nil {
		return err
	}
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: issue.Key, ActorID: u.ID})
	svc.Events.Publish(s.ProjectID, realtime.Event{Type: realtime.TypeIssue, IssueKey: s.Key, ActorID: u.ID})
	httpx.WriteJSON(w, 201, issue)
	return nil
}
