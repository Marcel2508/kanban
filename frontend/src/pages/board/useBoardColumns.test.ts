import { describe, expect, it } from 'vitest'
import { issue, lane } from '../../test/fixtures'
import { buildColumns, DEFAULT_DONE_DAYS } from './useBoardColumns'

const DAY = 86_400_000

describe('buildColumns', () => {
  const now = new Date('2026-06-30T12:00:00Z').getTime()
  const todo = lane({ id: 1 })
  const done = lane({ id: 2, is_done: true })
  const recent = issue({ id: 1, lane_id: 2, rank: 2, updated_at: new Date(now - DAY).toISOString() })
  const old = issue({ id: 2, lane_id: 2, rank: 1, updated_at: new Date(now - (DEFAULT_DONE_DAYS + 1) * DAY).toISOString() })
  const b = issue({ id: 3, lane_id: 1, rank: 20 })
  const a = issue({ id: 4, lane_id: 1, rank: 10 })
  const all = [recent, old, b, a]

  it('groups issues by lane in rank order', () => {
    const cols = buildColumns([todo, done], all, all, 0, new Set(), now)
    expect(cols.get(1)?.shown.map((i) => i.id)).toEqual([4, 3])
    expect(cols.get(2)?.shown.map((i) => i.id)).toEqual([2, 1])
    expect(cols.get(2)?.hidden).toBe(0)
  })
  it('hides old done issues unless the lane is expanded', () => {
    const cols = buildColumns([todo, done], all, all, DEFAULT_DONE_DAYS, new Set(), now)
    expect(cols.get(2)).toEqual({ shown: [recent], hidden: 1, total: 2 })
    expect(cols.get(1)?.hidden).toBe(0)
    const expanded = buildColumns([todo, done], all, all, DEFAULT_DONE_DAYS, new Set([2]), now)
    expect(expanded.get(2)?.shown).toHaveLength(2)
  })
  it('uses the per-user window; 0 shows all done issues', () => {
    const twoDaysAgo = issue({ id: 5, lane_id: 2, rank: 3, updated_at: new Date(now - 2 * DAY).toISOString() })
    const list = [recent, old, twoDaysAgo]
    expect(buildColumns([todo, done], list, list, 1, new Set(), now).get(2)).toMatchObject({ hidden: 2 })
    expect(buildColumns([todo, done], list, list, 3, new Set(), now).get(2)).toMatchObject({ hidden: 1 })
    expect(buildColumns([todo, done], list, list, 0, new Set(), now).get(2)).toMatchObject({ hidden: 0 })
  })
  it('counts the WIP total over the unfiltered scope', () => {
    const cols = buildColumns([todo, done], [a], all, 0, new Set(), now)
    expect(cols.get(1)).toMatchObject({ shown: [a], total: 2 })
    expect(cols.get(2)?.shown).toEqual([])
  })
})
