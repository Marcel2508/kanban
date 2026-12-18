import { describe, expect, it } from 'vitest'
import { issue, sprint } from '../../test/fixtures'
import { BACKLOG, buildSections, flatRows, moveSiblings, resolveDrop, sectionSprintId, sprintSectionId, subtasksByParent, type Row } from './sections'

describe('backlog sections', () => {
  const s1 = sprint({ id: 1, state: 'active' })
  const s2 = sprint({ id: 2 })
  const doneLanes = new Set([9])
  const inS1 = issue({ id: 1, sprint_id: 1, rank: 2 })
  const inS1b = issue({ id: 2, sprint_id: 1, rank: 1 })
  const inClosed = issue({ id: 3, sprint_id: 7 })
  const open = issue({ id: 4 })
  const done = issue({ id: 5, lane_id: 9 })
  const all = [inS1, inS1b, inClosed, open, done]

  it('maps section ids to sprint ids and back', () => {
    expect(sectionSprintId(sprintSectionId(42))).toBe(42)
    expect(sectionSprintId(BACKLOG)).toBeNull()
  })
  it('with sprints: one ranked section per open sprint plus the backlog', () => {
    const m = buildSections(all, [s1, s2], doneLanes, true)
    expect([...m.keys()]).toEqual(['sprint-1', 'sprint-2', BACKLOG])
    expect(m.get('sprint-1')?.map((i) => i.id)).toEqual([2, 1])
    expect(m.get('sprint-2')).toEqual([])
    // issues of closed sprints fall back to the backlog; done issues are hidden
    expect(m.get(BACKLOG)?.map((i) => i.id)).toEqual([3, 4])
  })
  it('without sprints: only the backlog of open issues', () => {
    const m = buildSections(all, [s1], doneLanes, false)
    expect([...m.keys()]).toEqual([BACKLOG])
    expect(m.get(BACKLOG)?.map((i) => i.id)).toEqual([2, 1, 3, 4])
  })
  it('includes done issues after the open ones (newest first) when asked to', () => {
    const doneOld = issue({ id: 6, lane_id: 9, updated_at: '2026-01-01T00:00:00Z' })
    const doneNew = issue({ id: 7, lane_id: 9, updated_at: '2026-06-01T00:00:00Z' })
    const m = buildSections([...all, doneOld, doneNew], [s1], doneLanes, true, true)
    // open ones by rank, then done ones most recently changed first (ties: newer id first)
    expect(m.get(BACKLOG)?.map((i) => i.id)).toEqual([3, 4, 7, 6, 5])
    // sprint sections are unchanged
    expect(m.get('sprint-1')?.map((i) => i.id)).toEqual([2, 1])
  })
})

describe('backlog rows with subtasks', () => {
  const a = issue({ id: 10, rank: 1 })
  const b = issue({ id: 20, rank: 2 })
  const a1 = issue({ id: 11, parent_id: 10, rank: 5 })
  const a2 = issue({ id: 12, parent_id: 10, rank: 3 })
  const b1 = issue({ id: 21, parent_id: 20 })
  const subs = subtasksByParent([a, b, a1, a2, b1])
  const ids = (rows: Row[]) => rows.map((r) => (r.sub ? `  ${r.issue.id}` : String(r.issue.id)))

  it('lists ranked subtasks under expanded parents only', () => {
    expect(ids(flatRows([a, b], subs, new Set([10])))).toEqual(['10', '  12', '  11', '20'])
    expect(ids(flatRows([a, b], subs, new Set([10, 20]), 10))).toEqual(['10', '20', '  21'])
  })
  it('shows filter hits even under collapsed parents', () => {
    expect(ids(flatRows([a, b], subs, new Set(), null, new Set([11, 21])))).toEqual(['10', '  11', '20', '  21'])
    // an expanded parent still shows all of its subtasks
    expect(ids(flatRows([a], subs, new Set([10]), null, new Set([11])))).toEqual(['10', '  12', '  11'])
  })

  const rows = flatRows([a, b], subs, new Set([10, 20]))
  const without = (id: number) => rows.filter((r) => r.issue.id !== id)

  it('top-level issues land between top-level neighbours', () => {
    // b dropped right below a (into a's subtask block) → after a
    expect(resolveDrop(without(20), 1, b, true)).toEqual({ kind: 'top', prev: a, next: null })
    expect(resolveDrop(without(10), 0, a, true)).toEqual({ kind: 'top', prev: null, next: b })
  })
  it('a subtask reorders inside its own block', () => {
    const r = without(11) // 10, 12, 20, 21
    expect(resolveDrop(r, 1, a1, true)).toEqual({ kind: 'reorder', prev: null, next: a2 })
    expect(resolveDrop(r, 2, a1, true)).toEqual({ kind: 'reorder', prev: a2, next: null })
  })
  it('a subtask dropped elsewhere is detached', () => {
    const r = without(11)
    expect(resolveDrop(r, 0, a1, true)).toEqual({ kind: 'detach', prev: null, next: a })
    // below b's subtasks → after b
    expect(resolveDrop(r, 4, a1, true)).toEqual({ kind: 'detach', prev: b, next: null })
    // into b's block → after b
    expect(resolveDrop(r, 3, a1, true)).toEqual({ kind: 'detach', prev: b, next: null })
    // another section, even right below its own parent's spot
    expect(resolveDrop(r, 1, a1, false)).toEqual({ kind: 'detach', prev: a, next: b })
  })
})

describe('moveSiblings (right-click: move to top/bottom)', () => {
  const done = new Set([9])
  const open1 = issue({ id: 1 }), open2 = issue({ id: 2 }), fin = issue({ id: 3, lane_id: 9 })
  const s1 = issue({ id: 11, parent_id: 1 }), s2 = issue({ id: 12, parent_id: 1, lane_id: 9 }), other = issue({ id: 21, parent_id: 2 })
  const rows: Row[] = [{ issue: open1, sub: false }, { issue: s1, sub: true }, { issue: s2, sub: true }, { issue: open2, sub: false }, { issue: other, sub: true }, { issue: fin, sub: false }]
  const list = [open1, open2, fin]

  it('moves an issue within its section, done ones included where they are ranked', () => {
    expect(moveSiblings({ issue: open2, sub: false }, rows, list, done, false)).toEqual(list)
    expect(moveSiblings({ issue: fin, sub: false }, rows, list, done, false)).toEqual(list)
  })
  it('in the backlog with done issues shown (sorted by date): open ones among open ones, done ones not at all', () => {
    expect(moveSiblings({ issue: open2, sub: false }, rows, list, done, true)).toEqual([open1, open2])
    expect(moveSiblings({ issue: fin, sub: false }, rows, list, done, true)).toBeUndefined()
  })
  it("moves a subtask among its parent's subtasks, done or not", () => {
    expect(moveSiblings({ issue: s2, sub: true }, rows, list, done, true)).toEqual([s1, s2])
  })
})
