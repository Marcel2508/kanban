import { describe, expect, it } from 'vitest'
import { issue, lane } from '../../test/fixtures'
import { buildColumns, DONE_DAYS } from './useBoardColumns'

const DAY = 86_400_000

describe('buildColumns', () => {
  const now = new Date('2026-06-30T12:00:00Z').getTime()
  const todo = lane({ id: 1 })
  const done = lane({ id: 2, is_done: true })
  const recent = issue({ id: 1, lane_id: 2, rank: 2, updated_at: new Date(now - DAY).toISOString() })
  const old = issue({ id: 2, lane_id: 2, rank: 1, updated_at: new Date(now - (DONE_DAYS + 1) * DAY).toISOString() })
  const b = issue({ id: 3, lane_id: 1, rank: 20 })
  const a = issue({ id: 4, lane_id: 1, rank: 10 })
  const all = [recent, old, b, a]

  it('groups issues by lane in rank order', () => {
    const cols = buildColumns([todo, done], all, all, false, new Set(), now)
    expect(cols.get(1)?.shown.map((i) => i.id)).toEqual([4, 3])
    expect(cols.get(2)?.shown.map((i) => i.id)).toEqual([2, 1])
    expect(cols.get(2)?.hidden).toBe(0)
  })
  it('hides old done issues unless the lane is expanded', () => {
    const cols = buildColumns([todo, done], all, all, true, new Set(), now)
    expect(cols.get(2)).toEqual({ shown: [recent], hidden: 1, total: 2 })
    expect(cols.get(1)?.hidden).toBe(0)
    const expanded = buildColumns([todo, done], all, all, true, new Set([2]), now)
    expect(expanded.get(2)?.shown).toHaveLength(2)
  })
  it('counts the WIP total over the unfiltered scope', () => {
    const cols = buildColumns([todo, done], [a], all, false, new Set(), now)
    expect(cols.get(1)).toMatchObject({ shown: [a], total: 2 })
    expect(cols.get(2)?.shown).toEqual([])
  })
})
