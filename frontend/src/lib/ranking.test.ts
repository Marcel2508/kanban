import { describe, expect, it } from 'vitest'
import { issue } from '../test/fixtures'
import { byRank, localRank, neighbours } from './ranking'

describe('ranking helpers', () => {
  const a = issue({ id: 101, rank: 1000 })
  const b = issue({ id: 102, rank: 2000 })
  const c = issue({ id: 103, rank: 3000 })
  const all = [c, a, b]

  it('byRank sorts by rank, then id', () => {
    const tie = issue({ id: 100, rank: 2000 })
    expect([...all, tie].sort(byRank).map((i) => i.id)).toEqual([101, 100, 102, 103])
  })
  it('neighbours returns prev/next around a drop index', () => {
    const list = [a, b, c]
    expect(neighbours(list, 0)).toEqual({ prev: null, next: a })
    expect(neighbours(list, 1)).toEqual({ prev: a, next: b })
    expect(neighbours(list, 3)).toEqual({ prev: c, next: null })
    expect(neighbours([], 0)).toEqual({ prev: null, next: null })
  })
  it('localRank mirrors the server: midpoint, after/before, unchanged', () => {
    const moving = issue({ id: 104, rank: 5000 })
    const list = [...all, moving]
    expect(localRank(list, moving, a, b)).toBe(1500)
    // prev only: midpoint to the next issue in global order
    expect(localRank(list, moving, a, null)).toBe(1500)
    // prev is last → +1024
    expect(localRank([a, b, moving], moving, b, null)).toBe(3024)
    // next only: midpoint to the previous issue
    expect(localRank(list, moving, null, b)).toBe(1500)
    // next is first → -1024
    expect(localRank(list, moving, null, a)).toBe(1000 - 1024)
    // no neighbours keeps the rank
    expect(localRank(list, moving, null, null)).toBe(5000)
  })
  it('localRank ignores the moving issue itself', () => {
    const moving = issue({ id: 105, rank: 1500 })
    expect(localRank([a, moving, b], moving, a, null)).toBe(1500)
  })
})
