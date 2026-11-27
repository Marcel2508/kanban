import { describe, expect, it } from 'vitest'
import { daysUntil, localDatePlus, startOfDay } from './dates'

describe('dates', () => {
  it('localDatePlus uses the local calendar day, also shortly before midnight', () => {
    // 23:30 local time: toISOString() would already report the next (UTC) day in UTC+ zones
    const lateEvening = new Date(2026, 2, 31, 23, 30)
    expect(localDatePlus(0, lateEvening)).toBe('2026-03-31')
    expect(localDatePlus(1, lateEvening)).toBe('2026-04-01')
    expect(localDatePlus(14, new Date(2026, 11, 25, 0, 5))).toBe('2027-01-08')
  })
  it('daysUntil counts calendar days (0 = today, negative = past)', () => {
    const now = new Date(2026, 4, 10, 12, 0).getTime()
    expect(daysUntil('2026-05-10', now)).toBe(0)
    expect(daysUntil('2026-05-11', now)).toBe(1)
    expect(daysUntil('2026-05-12', new Date(2026, 4, 10, 23, 59).getTime())).toBe(2)
    expect(daysUntil('2026-05-09', now)).toBe(-1)
    expect(daysUntil('2026-04-30', now)).toBe(-10)
    // across the DST change at the end of March (Europe)
    expect(daysUntil('2026-04-02', new Date(2026, 2, 27, 8, 0).getTime())).toBe(6)
  })
  it('startOfDay resets the time', () => {
    const d = startOfDay(new Date(2026, 4, 10, 15, 42, 7))
    expect([d.getHours(), d.getMinutes(), d.getSeconds(), d.getDate()]).toEqual([0, 0, 0, 10])
  })
})
