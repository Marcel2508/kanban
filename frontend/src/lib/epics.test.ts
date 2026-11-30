import { describe, expect, it } from 'vitest'
import type { IssueType } from '../api'
import { issue, lane, version } from '../test/fixtures'
import { effectiveTarget, epicCandidates, epicIdOf, epicProgress, epicsOf, epicType, isEpic, toneCounts } from './epics'

const type = (p: Partial<IssueType>): IssueType => ({ id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: false, is_epic: false, ...p })
const TYPES = [type({ id: 1, is_default: true }), type({ id: 7, name: 'Epic', icon: 'epic', color: 'purple', is_epic: true })]

describe('epics', () => {
  it('finds the epic type and its issues', () => {
    expect(epicType(TYPES)?.id).toBe(7)
    expect(epicType([TYPES[0]])).toBeUndefined()
    expect(isEpic(issue({ type_id: 7 }), TYPES)).toBe(true)
    expect(isEpic(issue({ type_id: 1 }), TYPES)).toBe(false)
    expect(isEpic(issue({ type_id: null }), [TYPES[0]])).toBe(false)
    const b = issue({ id: 1, type_id: 7, title: 'B' })
    const a = issue({ id: 2, type_id: 7, title: 'a' })
    expect(epicsOf([b, issue({ id: 3 }), a], TYPES).map((i) => i.id)).toEqual([2, 1])
  })

  it('takes the target date, else the version release date', () => {
    const versions = [version({ id: 1, release_date: '2027-01-31' }), version({ id: 2, release_date: null })]
    expect(effectiveTarget({ target_date: '2027-03-01', version_id: 1 }, versions)).toBe('2027-03-01')
    expect(effectiveTarget({ target_date: null, version_id: 1 }, versions)).toBe('2027-01-31')
    expect(effectiveTarget({ target_date: null, version_id: 2 }, versions)).toBeNull()
    expect(effectiveTarget({ target_date: null, version_id: null }, versions)).toBeNull()
    expect(effectiveTarget({ target_date: null, version_id: 9 }, versions)).toBeNull()
  })

  it('computes progress', () => {
    expect(epicProgress({ child_done: 3, child_count: 4 })).toEqual({ done: 3, total: 4, ratio: 0.75 })
    expect(epicProgress({ child_done: 0, child_count: 0 })).toEqual({ done: 0, total: 0, ratio: 0 })
  })

  it('counts issues by lane tone', () => {
    const lanes = [lane({ id: 1, position: 0 }), lane({ id: 2, position: 1 }), lane({ id: 3, position: 2, is_done: true })]
    expect(toneCounts([issue({ lane_id: 1 }), issue({ lane_id: 2 }), issue({ lane_id: 3 }), issue({ lane_id: 3 }), issue({ lane_id: 99 })], lanes))
      .toEqual({ todo: 2, active: 1, done: 2 })
  })

  it('offers top-level non-epics outside the epic, newest first', () => {
    const list = [
      issue({ id: 1, number: 1 }),
      issue({ id: 2, number: 2, epic_id: 50 }), // in this epic
      issue({ id: 3, number: 3, epic_id: 60 }), // in another epic: can move
      issue({ id: 4, number: 4, parent_id: 1 }), // subtask
      issue({ id: 5, number: 5, type_id: 7 }), // an epic
    ]
    expect(epicCandidates(list, TYPES, 50).map((i) => i.id)).toEqual([3, 1])
  })

  it('gives subtasks their parent’s epic', () => {
    const byId = new Map([[1, { epic_id: 50 }]])
    expect(epicIdOf({ epic_id: null, parent_id: 1 }, byId)).toBe(50)
    expect(epicIdOf({ epic_id: 60, parent_id: null }, byId)).toBe(60)
    expect(epicIdOf({ epic_id: null, parent_id: 9 }, byId)).toBeNull()
  })
})
