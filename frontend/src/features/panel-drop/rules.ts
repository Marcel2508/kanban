// Which dragged issues a section of the open issue's panel takes (the same rules the server applies).
import type { Issue, IssueDetail, IssueType } from '../../api'
import { isEpic, isEpicCandidate } from '../../lib/epics'

/**
 * Subtasks: only a top-level non-epic takes subtasks, from its own project; epics and issues with subtasks
 * of their own can't become one. A subtask of another issue may move here (it changes parent).
 */
export function takesSubtask(open: IssueDetail, d: Issue, types: IssueType[]): boolean {
  return d.id !== open.id && d.project_id === open.project_id && open.parent_id === null && !isEpic(open, types)
    && !isEpic(d, types) && d.subtask_count === 0 && d.parent_id !== open.id
}

/** An epic's issues: the issues of its project that may join it (the same as its "Add issue" list). */
export function takesEpicIssue(epic: IssueDetail, d: Issue, types: IssueType[]): boolean {
  return d.id !== epic.id && d.project_id === epic.project_id && isEpic(epic, types) && isEpicCandidate(d, types, epic.id)
}

/** Links: any other issue not linked to this one yet (other projects too). */
export function takesLink(open: IssueDetail, d: Issue, linkedIds: number[]): boolean {
  return d.id !== open.id && !linkedIds.includes(d.id)
}
