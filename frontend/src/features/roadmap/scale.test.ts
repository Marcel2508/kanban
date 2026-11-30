import { describe, expect, it } from 'vitest'
import {
  addDays, addMonths, applyDrag, dateAt, dayDelta, defaultRange, dragPatch, fraction, fromDay, fullDate, gridLines, labelFits, lastMonthOf,
  longMonth, midFraction, monthRange, period, placement, rangeDays, shortDate, snapRange, ticks, timelineWidth, toDay, todayIso,
} from './scale'

const R = { from: '2026-11-01', to: '2027-07-01' } // Nov 2026 … Jun 2027

describe('dates', () => {
  it('converts dates to day numbers and back', () => {
    expect(fromDay(toDay('2026-11-30'))).toBe('2026-11-30')
    expect(toDay('2026-12-01') - toDay('2026-11-30')).toBe(1)
    // DST change at the end of March is not an issue (UTC day numbers)
    expect(toDay('2027-04-01') - toDay('2027-03-01')).toBe(31)
  })
  it('adds days and months', () => {
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
    expect(addDays('2027-03-01', -1)).toBe('2027-02-28')
    expect(addMonths('2027-01-31', 1)).toBe('2027-02-28')
    expect(addMonths('2026-11-15', -11)).toBe('2025-12-15')
  })
  it('today is the local calendar day', () => {
    expect(todayIso(new Date(2026, 10, 30, 23, 59))).toBe('2026-11-30')
  })
  it('formats short and full dates per language', () => {
    expect(shortDate('2027-01-05', 'de')).toBe('05.01.')
    expect(shortDate('2027-01-05', 'en')).toBe('5 Jan')
    expect(fullDate('2027-01-05', 'de')).toBe('05.01.2027')
    expect(fullDate('2027-01-05', 'en')).toBe('5 Jan 2027')
    expect(longMonth('2026-12', 'de')).toBe('Dezember 2026')
    expect(period({ start: '2026-11-09', target: '2027-01-25' }, 'de')).toBe('09.11.2026 – 25.01.2027')
    expect(period({ start: null, target: '2027-03-15' }, 'en')).toBe('15 Mar 2027')
  })
})

describe('range', () => {
  it('default: from a month before today to a month after the latest target', () => {
    expect(defaultRange([], '2026-11-30')).toEqual({ from: '2026-10-01', to: '2027-01-01' })
    expect(defaultRange([{ start: '2026-11-09', target: '2027-01-25' }, { start: null, target: '2027-05-28' }], '2026-11-30')).toEqual({ from: '2026-10-01', to: '2027-07-01' })
  })
  it('default starts at an earlier epic start', () => {
    expect(defaultRange([{ start: '2026-06-15', target: '2026-12-01' }], '2026-11-30').from).toBe('2026-06-01')
    // a milestone in the past counts with its target
    expect(defaultRange([{ start: null, target: '2026-03-02' }], '2026-11-30').from).toBe('2026-03-01')
  })
  it('snaps to whole units of the zoom level', () => {
    expect(snapRange(R, 'months')).toEqual(R)
    expect(snapRange(R, 'quarters')).toEqual({ from: '2026-10-01', to: '2027-07-01' })
    expect(snapRange(R, 'year')).toEqual({ from: '2026-01-01', to: '2028-01-01' })
  })
  it('month ranges for the PDF are inclusive and ordered', () => {
    expect(monthRange('2026-12', '2027-06')).toEqual({ from: '2026-12-01', to: '2027-07-01' })
    expect(monthRange('2027-06', '2026-12')).toEqual({ from: '2026-12-01', to: '2027-07-01' })
    expect(lastMonthOf(R)).toBe('2027-06')
  })
  it('width follows the zoom but fills the container', () => {
    expect(rangeDays(R)).toBe(242)
    expect(timelineWidth(R, 'months', 400)).toBe(Math.round(242 * 4.8))
    expect(timelineWidth(R, 'year', 1200)).toBe(1200)
  })
})

describe('positions', () => {
  it('maps dates to fractions and back (snapped to days)', () => {
    expect(fraction('2026-11-01', R)).toBe(0)
    expect(fraction('2027-07-01', R)).toBe(1)
    expect(midFraction('2026-11-01', R)).toBeCloseTo(0.5 / 242)
    expect(dateAt(0, R)).toBe('2026-11-01')
    expect(dateAt(fraction('2027-02-14', R) + 0.001, R)).toBe('2027-02-14')
    expect(dateAt(1, R)).toBe('2027-06-30')
    expect(dateAt(-0.3, R)).toBe('2026-11-01')
  })
  it('converts pointer movement to whole days', () => {
    // 242 days on 1210 px = 5 px per day
    expect(dayDelta(12, 1210, R)).toBe(2)
    expect(dayDelta(-13, 1210, R)).toBe(-3)
    expect(dayDelta(2, 1210, R)).toBe(0)
    expect(Object.is(dayDelta(-1, 1210, R), -0)).toBe(false)
    expect(dayDelta(50, 0, R)).toBe(0)
  })
})

describe('header', () => {
  it('month labels carry the year at the first month and at January', () => {
    const t = ticks(R, 'months', 'de')
    expect(t.map((x) => x.label)).toEqual(['Nov', 'Dez', 'Jan', 'Feb', 'Mär', 'Apr', 'Mai', 'Jun'])
    expect(t.map((x) => x.year)).toEqual(['2026', undefined, '2027', undefined, undefined, undefined, undefined, undefined])
    expect(t[0]!.left).toBe(0)
    expect(t[1]!.left).toBeCloseTo(30 / 242)
    expect(t.reduce((s, x) => s + x.width, 0)).toBeCloseTo(1)
  })
  it('quarters and years', () => {
    const q = ticks(snapRange(R, 'quarters'), 'quarters', 'en')
    expect(q.map((x) => `${x.label}${x.year ? ' ' + x.year : ''}`)).toEqual(['Q4 2026', 'Q1 2027', 'Q2'])
    expect(ticks(snapRange(R, 'year'), 'year', 'en').map((x) => x.label)).toEqual(['2026', '2027'])
  })
  it('gridlines at month starts (quarters in the year view), without the left edge', () => {
    expect(gridLines(R, 'months')).toHaveLength(7)
    expect(gridLines({ from: '2026-01-01', to: '2028-01-01' }, 'year')).toHaveLength(7)
  })
})

describe('placement', () => {
  it('bar from the start of the start day to the end of the target day', () => {
    const p = placement('2026-11-01', '2026-11-30', R)
    expect(p).toEqual({ kind: 'bar', left: 0, right: 30 / 242, clipStart: false, clipEnd: false })
  })
  it('milestone without start (or with a start after the target)', () => {
    expect(placement(null, '2027-03-15', R)).toEqual({ kind: 'milestone', at: midFraction('2027-03-15', R) })
    expect(placement('2027-04-01', '2027-03-15', R)?.kind).toBe('milestone')
  })
  it('clips at the range edges and drops what lies outside', () => {
    const p = placement('2026-10-12', '2026-11-20', R)
    expect(p).toMatchObject({ kind: 'bar', left: 0, clipStart: true, clipEnd: false })
    expect(placement('2027-06-01', '2027-08-01', R)).toMatchObject({ right: 1, clipEnd: true })
    expect(placement('2026-09-01', '2026-10-31', R)).toBeNull()
    expect(placement(null, '2027-07-01', R)).toBeNull()
  })
})

describe('dragging', () => {
  const d = { start: '2026-11-09', target: '2027-01-25' }
  it('moving the bar shifts both dates', () => {
    expect(applyDrag('move', d, 7)).toEqual({ start: '2026-11-16', target: '2027-02-01' })
    expect(applyDrag('move', d, -9)).toEqual({ start: '2026-10-31', target: '2027-01-16' })
  })
  it('edges change one date and keep start <= target', () => {
    expect(applyDrag('start', d, 3)).toEqual({ start: '2026-11-12', target: '2027-01-25' })
    expect(applyDrag('start', d, 200)).toEqual({ start: '2027-01-25', target: '2027-01-25' })
    expect(applyDrag('end', d, -4)).toEqual({ start: '2026-11-09', target: '2027-01-21' })
    expect(applyDrag('end', d, -200)).toEqual({ start: '2026-11-09', target: '2026-11-09' })
  })
  it('a milestone moves its target', () => {
    expect(applyDrag('milestone', { start: null, target: '2027-03-15' }, -14)).toEqual({ start: null, target: '2027-03-01' })
  })
  it('patches only what changed', () => {
    expect(dragPatch(d, applyDrag('move', d, 1))).toEqual({ start_date: '2026-11-10', target_date: '2027-01-26' })
    expect(dragPatch(d, applyDrag('end', d, 1))).toEqual({ target_date: '2027-01-26' })
    expect(dragPatch(d, applyDrag('start', d, -1))).toEqual({ start_date: '2026-11-08' })
    expect(dragPatch(d, applyDrag('move', d, 0))).toBeNull()
  })
})

describe('labels', () => {
  it('fit inside wide bars only', () => {
    expect(labelFits('Checkout & payments 4/7', 400)).toBe(true)
    expect(labelFits('Mobile navigation 3/4', 120)).toBe(false)
  })
})
