import { describe, expect, it } from 'vitest'
import type { IssueType } from '../../api'
import { issue, issueDetail } from '../../test/fixtures'
import { takesEpicIssue, takesLink, takesSubtask } from './rules'

const type = (p: Partial<IssueType>): IssueType => ({ id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: false, is_epic: false, ...p })
const TYPES = [type({ id: 1, is_default: true }), type({ id: 7, name: 'Epic', icon: 'epic', color: 'purple', is_epic: true })]

describe('takesSubtask', () => {
  const open = issueDetail({ id: 1, type_id: 1 })
  it('takes top-level issues and subtasks of other issues of the same project', () => {
    expect(takesSubtask(open, issue({ id: 2 }), TYPES)).toBe(true)
    expect(takesSubtask(open, issue({ id: 3, parent_id: 9, parent_key: 'WEB-9' }), TYPES)).toBe(true)
  })
  it('refuses itself, its own subtasks, epics, issues with subtasks and other projects', () => {
    expect(takesSubtask(open, issue({ id: 1 }), TYPES)).toBe(false)
    expect(takesSubtask(open, issue({ id: 2, parent_id: 1 }), TYPES)).toBe(false)
    expect(takesSubtask(open, issue({ id: 2, type_id: 7 }), TYPES)).toBe(false)
    expect(takesSubtask(open, issue({ id: 2, subtask_count: 1 }), TYPES)).toBe(false)
    expect(takesSubtask(open, issue({ id: 2, project_id: 2 }), TYPES)).toBe(false)
  })
  it('only for a top-level non-epic', () => {
    expect(takesSubtask(issueDetail({ id: 1, parent_id: 5 }), issue({ id: 2 }), TYPES)).toBe(false)
    expect(takesSubtask(issueDetail({ id: 1, type_id: 7 }), issue({ id: 2 }), TYPES)).toBe(false)
  })
})

describe('takesEpicIssue', () => {
  const epic = issueDetail({ id: 1, type_id: 7 })
  it('takes top-level non-epics of its project, also from another epic', () => {
    expect(takesEpicIssue(epic, issue({ id: 2 }), TYPES)).toBe(true)
    expect(takesEpicIssue(epic, issue({ id: 2, epic_id: 8 }), TYPES)).toBe(true)
  })
  it('refuses its own issues, subtasks, epics, other projects, and non-epics as target', () => {
    expect(takesEpicIssue(epic, issue({ id: 2, epic_id: 1 }), TYPES)).toBe(false)
    expect(takesEpicIssue(epic, issue({ id: 2, parent_id: 4 }), TYPES)).toBe(false)
    expect(takesEpicIssue(epic, issue({ id: 2, type_id: 7 }), TYPES)).toBe(false)
    expect(takesEpicIssue(epic, issue({ id: 2, project_id: 2 }), TYPES)).toBe(false)
    expect(takesEpicIssue(issueDetail({ id: 1, type_id: 1 }), issue({ id: 2 }), TYPES)).toBe(false)
  })
})

describe('takesLink', () => {
  const open = issueDetail({ id: 1 })
  it('takes any other issue that is not linked yet, from any project', () => {
    expect(takesLink(open, issue({ id: 2, project_id: 2 }), [])).toBe(true)
    expect(takesLink(open, issue({ id: 2 }), [2])).toBe(false)
    expect(takesLink(open, issue({ id: 1 }), [])).toBe(false)
  })
})
