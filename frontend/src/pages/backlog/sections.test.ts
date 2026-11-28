import { describe, expect, it } from 'vitest'
import { issue, sprint } from '../../test/fixtures'
import { BACKLOG, buildSections, sectionSprintId, sprintSectionId } from './sections'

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
