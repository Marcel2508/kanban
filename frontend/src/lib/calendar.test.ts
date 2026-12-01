import { describe, expect, it } from 'vitest'
import { addDays, addMonths, inRange, isIsoDate, monthGrid, parseTypedDate } from './calendar'

describe('calendar', () => {
  it('builds six Monday-first weeks around the month', () => {
    const g = monthGrid('2026-12-15') // 1 Dec 2026 is a Tuesday
    expect(g).toHaveLength(42)
    expect(g[0]).toBe('2026-11-30')
    expect(g[1]).toBe('2026-12-01')
    expect(g[41]).toBe('2027-01-10')
    // a month starting on Monday starts the grid
    expect(monthGrid('2027-02-10')[0]).toBe('2027-02-01')
  })

  it('adds days and months across month, year and DST borders', () => {
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
    expect(addDays('2027-03-28', 1)).toBe('2027-03-29') // DST change in Europe
    expect(addDays('2027-10-31', -1)).toBe('2027-10-30')
    expect(addMonths('2027-01-31', 1)).toBe('2027-02-28')
    expect(addMonths('2028-01-31', 1)).toBe('2028-02-29')
    expect(addMonths('2027-01-15', -1)).toBe('2026-12-15')
  })

  it('checks dates and ranges', () => {
    expect(isIsoDate('2027-02-28')).toBe(true)
    expect(isIsoDate('2027-02-30')).toBe(false)
    expect(isIsoDate('27-02-01')).toBe(false)
    expect(inRange('2027-01-05', '2027-01-05', null)).toBe(true)
    expect(inRange('2027-01-04', '2027-01-05', null)).toBe(false)
    expect(inRange('2027-01-06', null, '2027-01-05')).toBe(false)
  })

  it('reads typed dates, day first', () => {
    expect(parseTypedDate('2027-1-31')).toBe('2027-01-31')
    expect(parseTypedDate(' 31.1.2027 ')).toBe('2027-01-31')
    expect(parseTypedDate('31/01/2027')).toBe('2027-01-31')
    expect(parseTypedDate('5.3.27')).toBe('2027-03-05')
    expect(parseTypedDate('31.2.2027')).toBeNull()
    expect(parseTypedDate('next friday')).toBeNull()
    expect(parseTypedDate('')).toBeNull()
  })
})
