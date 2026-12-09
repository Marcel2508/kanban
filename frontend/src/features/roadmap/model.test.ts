import { describe, expect, it } from 'vitest'
import type { IssueType } from '../../api'
import { issue, lane, version } from '../../test/fixtures'
import { datesOf, epicRows, isScheduled, monthGroups, percent, releases, sortScheduled, unscheduled } from './model'

const types: IssueType[] = [
  { id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: true, is_epic: false },
  { id: 2, project_id: 1, name: 'Epic', icon: 'epic', color: 'purple', position: 1, is_default: false, is_epic: true },
]
const lanes = [lane({ id: 1, name: 'To do' }), lane({ id: 2, name: 'Doing', position: 1 }), lane({ id: 3, name: 'Done', position: 2, is_done: true })]
const versions = [version({ id: 1, name: '1.0', release_date: '2026-12-15' }), version({ id: 2, name: '2.0', release_date: null }), version({ id: 3, name: '0.9', release_date: '2026-10-01', released: true })]

const epic = (p: Parameters<typeof issue>[0]) => issue({ type_id: 2, ...p })
const all = [
  epic({ id: 1, title: 'Checkout', start_date: '2026-11-09', target_date: '2027-01-25', lane_id: 2, child_count: 7, child_done: 4 }),
  epic({ id: 2, title: 'Blog', target_date: '2027-03-15' }),
  epic({ id: 3, title: 'Mobile', version_id: 1, start_date: '2026-11-16' }),
  epic({ id: 4, title: 'Hero', start_date: '2026-10-12', target_date: '2026-11-20', lane_id: 3, child_count: 5, child_done: 5 }),
  epic({ id: 5, title: 'Newsletter', version_id: 2 }),
  issue({ id: 6, title: 'A task', type_id: 1, target_date: null }),
]
const rows = epicRows(all, types, lanes, versions)
const byTitle = (t: string) => rows.find((r) => r.epic.title === t)!

describe('epic rows', () => {
  it('start "from the previous release" from the versions', () => {
    const [r] = epicRows([epic({ id: 9, title: 'After', version_id: 1, start_after_release: true, start_date: null, target_date: '2027-01-20' })], types, lanes, versions)
    // the release before 1.0 (15 Dec) is 0.9 (1 Oct)
    expect(r).toMatchObject({ start: '2026-10-02', target: '2027-01-20' })
  })
  it('only epics, with effective target, status and progress', () => {
    expect(rows.map((r) => r.epic.title)).toEqual(['Blog', 'Checkout', 'Hero', 'Mobile', 'Newsletter'])
    expect(byTitle('Mobile')).toMatchObject({ target: '2026-12-15', targetFromVersion: true, tone: 'todo', done: false })
    expect(byTitle('Hero')).toMatchObject({ done: true, tone: 'done' })
    expect(byTitle('Checkout').tone).toBe('active')
    expect(percent(byTitle('Checkout').progress)).toBe(57)
    expect(byTitle('Newsletter').target).toBeNull()
  })
  it('splits scheduled (sorted by start) and the tray', () => {
    expect(sortScheduled(rows).map((r) => r.epic.title)).toEqual(['Hero', 'Checkout', 'Mobile', 'Blog'])
    expect(unscheduled(rows).map((r) => r.epic.title)).toEqual(['Newsletter'])
    const blog = byTitle('Blog')
    expect(isScheduled(blog) && datesOf(blog)).toEqual({ start: null, target: '2027-03-15', open: false })
  })
})

describe('releases and mobile groups', () => {
  it('releases: versions with a date, by date', () => {
    expect(releases(versions).map((v) => v.name)).toEqual(['0.9', '1.0'])
  })
  it('groups by target month, the tray last', () => {
    const g = monthGroups(rows)
    expect(g.map((x) => x.month)).toEqual(['2026-11', '2026-12', '2027-01', '2027-03', null])
    expect(g[4]!.rows.map((r) => r.epic.title)).toEqual(['Newsletter'])
  })
})

describe('mobile groups', () => {
  it('orders the epics of a month by target, then title', () => {
    const many = [
      epic({ id: 11, title: 'B', target_date: '2027-02-20' }),
      epic({ id: 12, title: 'A', target_date: '2027-02-20' }),
      epic({ id: 13, title: 'C', target_date: '2027-02-03' }),
      epic({ id: 14, title: 'D', target_date: '2027-01-31' }),
    ]
    const g = monthGroups(epicRows(many, types, lanes, versions))
    expect(g.map((x) => [x.month, x.rows.map((r) => r.epic.title)])).toEqual([['2027-01', ['D']], ['2027-02', ['C', 'A', 'B']]])
  })
})

describe('epics with a start but no target', () => {
  const rowsOf = (list: ReturnType<typeof epic>[]) => epicRows(list, types, lanes, versions, '2026-12-07')
  it('run from the start up to today, with an open end; done ones end at their last change', () => {
    const [open, done, future] = rowsOf([
      epic({ id: 21, title: 'Ticket', start_date: '2026-11-20' }),
      epic({ id: 22, title: 'Closed', start_date: '2026-11-02', lane_id: 3, updated_at: '2026-11-25T10:00:00Z' }),
      epic({ id: 23, title: 'Later', start_date: '2027-01-10' }),
    ]).sort((a, b) => a.epic.id - b.epic.id)
    expect(open).toMatchObject({ target: '2026-12-07', noTarget: true, targetFromVersion: false })
    expect(isScheduled(open!) && datesOf(open)).toEqual({ start: '2026-11-20', target: '2026-12-07', open: true })
    expect(isScheduled(done!) && datesOf(done)).toEqual({ start: '2026-11-02', target: '2026-11-25', open: false })
    // a start in the future: one day, still open
    expect(isScheduled(future!) && datesOf(future)).toEqual({ start: '2027-01-10', target: '2027-01-10', open: true })
    expect(unscheduled([open!, done!, future!])).toEqual([])
    // phones: the running ones first, by start; the done one by its end
    expect(monthGroups([done!, future!, open!]).map((g) => [g.open ? 'open' : g.month, g.rows.map((r) => r.epic.title)]))
      .toEqual([['open', ['Ticket', 'Later']], ['2026-11', ['Closed']]])
  })
})
