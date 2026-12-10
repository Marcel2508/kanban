import { describe, expect, it } from 'vitest'
import type { IssueType } from '../../api'
import type { Label } from '../../api'
import { issue, lane, version } from '../../test/fixtures'
import { epicRows } from './model'
import {
  defaultView, effectiveView, filterRows, isChanged, parseView, periodRange, printRange, releaseChoices, splitHidden, toggleRelease, undatedReleases, writeView, type RoadmapView,
} from './view'

const types: IssueType[] = [{ id: 2, project_id: 1, name: 'Epic', icon: 'epic', color: 'purple', position: 1, is_default: false, is_epic: true }]
const lanes = [lane({ id: 1, name: 'To do' }), lane({ id: 3, name: 'Done', position: 2, is_done: true })]
const versions = [
  version({ id: 1, name: '1.0', release_date: '2026-12-15' }),
  version({ id: 2, name: 'intern-2', release_date: '2027-02-01' }),
  version({ id: 3, name: 'Go-live', release_date: '2027-04-01' }),
  version({ id: 4, name: 'Someday', release_date: null }),
]
const epic = (p: Parameters<typeof issue>[0]) => issue({ type_id: 2, ...p })
const rows = epicRows([
  epic({ id: 1, key: 'WEB-1', title: 'Shop', target_date: '2027-01-10', version_id: 1, label_ids: [10] }),
  epic({ id: 2, key: 'WEB-2', title: 'Ops', target_date: '2027-01-20', version_id: 2, label_ids: [11] }),
  epic({ id: 3, key: 'WEB-3', title: 'Hero', target_date: '2026-11-20', lane_id: 3, label_ids: [10, 12] }),
  epic({ id: 4, key: 'WEB-4', title: 'Blog', target_date: '2027-03-01', label_ids: [] }),
], types, lanes, versions)
const titles = (r: { epic: { title: string } }[]) => r.map((x) => x.epic.title)
const view = (p: Partial<RoadmapView>): RoadmapView => ({ ...defaultView, ...p })

describe('roadmap view in the URL', () => {
  it('reads and writes every part; defaults leave no trace', () => {
    expect(writeView(new URLSearchParams('issue=WEB-9'), defaultView).toString()).toBe('issue=WEB-9')
    const v: RoadmapView = {
      status: 'all', version: 'none', withLabels: [10, 12], withoutLabels: [11], period: { kind: 'fixed', from: '2027-01', to: '2027-03' },
      hidden: ['WEB-4'], showReleases: [3], hideReleases: [1], progress: false,
      print: { title: 'Für Kunden', today: false, details: true, layout: 'releases' },
    }
    const p = writeView(new URLSearchParams('issue=WEB-9'), v)
    expect(p.get('issue')).toBe('WEB-9')
    expect(parseView(p)).toEqual(v)
    expect(parseView(new URLSearchParams('next=6'))).toEqual(view({ period: { kind: 'next', months: 6 } }))
  })

  it('ignores broken values', () => {
    const v = parseView(new URLSearchParams('status=x&layout=gantt&version=abc&with=1,x,-2,1&hide=web-4,<b>,WEB-&next=99&from=2027-13&to=2027-01&progress=no&title=%20'))
    expect(v).toEqual(view({ withLabels: [1], hidden: ['WEB-4'] }))
    // a fixed period given backwards is turned around; "next" wins over from/to
    expect(parseView(new URLSearchParams('from=2027-05&to=2027-02')).period).toEqual({ kind: 'fixed', from: '2027-02', to: '2027-05' })
    expect(parseView(new URLSearchParams('next=3&from=2027-01&to=2027-02')).period).toEqual({ kind: 'next', months: 3 })
    // no timelines of centuries, no zero or broken numbers
    for (const q of ['from=1000-01&to=9999-12', 'from=2020-01&to=2031-01', 'next=0', 'next=1.5', 'version=007']) {
      expect(parseView(new URLSearchParams(q))).toEqual(defaultView)
    }
    expect(parseView(new URLSearchParams(`title=${'x'.repeat(300)}`)).print.title).toHaveLength(200)
  })

  it('drops labels and versions that no longer exist', () => {
    const labels: Label[] = [{ id: 10, project_id: 1, name: 'a', color: 'red' }]
    const v = effectiveView(view({ withLabels: [10, 99], withoutLabels: [98], version: '42' }), labels, versions)
    expect([v.withLabels, v.withoutLabels, v.version]).toEqual([[10], [], 'all'])
    expect(effectiveView(view({ version: '2' }), labels, versions).version).toBe('2')
  })

  it('filters by status, version and the epic\'s labels (with: any of them, without: none)', () => {
    expect(titles(filterRows(rows, defaultView))).toEqual(['Blog', 'Ops', 'Shop'])
    expect(titles(filterRows(rows, view({ status: 'all', withLabels: [10] })))).toEqual(['Hero', 'Shop'])
    expect(titles(filterRows(rows, view({ status: 'all', withLabels: [11, 12] })))).toEqual(['Hero', 'Ops'])
    expect(titles(filterRows(rows, view({ withoutLabels: [11] })))).toEqual(['Blog', 'Shop'])
    expect(titles(filterRows(rows, view({ version: 'none' })))).toEqual(['Blog'])
    expect(titles(filterRows(rows, view({ version: '2' })))).toEqual(['Ops'])
    const { shown, hidden } = splitHidden(filterRows(rows, defaultView), view({ hidden: ['WEB-2'] }))
    expect([titles(shown), titles(hidden)]).toEqual([['Blog', 'Shop'], ['Ops']])
  })

  it('periods: fixed stays, "next" moves with today, automatic follows the epics', () => {
    expect(periodRange({ kind: 'fixed', from: '2027-01', to: '2027-03' }, '2027-06-10')).toEqual({ from: '2027-01-01', to: '2027-04-01' })
    expect(periodRange({ kind: 'next', months: 6 }, '2026-11-30')).toEqual({ from: '2026-11-01', to: '2027-05-01' })
    expect(periodRange({ kind: 'auto' }, '2026-11-30')).toBeNull()
    expect(printRange({ kind: 'auto' }, rows.filter((r) => r.epic.title === 'Blog'), '2026-11-30')).toEqual({ from: '2026-10-01', to: '2027-05-01' })
  })

  it('release flags: all without narrowing; narrowed only those of the epics shown; overrides by hand', () => {
    const split = (v: RoadmapView) => splitHidden(filterRows(rows, v), v)
    const shownOf = (v: RoadmapView) => split(v).shown
    const names = (v: RoadmapView) => releaseChoices(versions, shownOf(v), v, split(v).hidden.length).filter((c) => c.shown).map((c) => c.version.name)
    expect(names(defaultView)).toEqual(['1.0', 'intern-2', 'Go-live'])
    // the status and a period don't narrow; a version, labels and hidden epics do
    expect(names(view({ status: 'all' }))).toEqual(['1.0', 'intern-2', 'Go-live'])
    expect(names(view({ version: '2' }))).toEqual(['intern-2'])
    expect(names(view({ hidden: ['WEB-2'] }))).toEqual(['1.0'])
    // a hidden key that matches no epic shown (deleted, or done while "open only") narrows nothing
    expect(names(view({ hidden: ['WEB-99', 'WEB-3'] }))).toEqual(['1.0', 'intern-2', 'Go-live'])
    // releases without a date (tray): the unreleased ones, narrowed like the flags
    const undated = (v: RoadmapView, list = versions) => undatedReleases(list, shownOf(v), v, split(v).hidden.length).map((x) => x.name)
    expect(undated(defaultView)).toEqual(['Someday'])
    expect(undated(defaultView, [...versions, version({ id: 5, name: 'Old', release_date: null, released: true })])).toEqual(['Someday'])
    expect(undated(view({ version: '2' }))).toEqual([])
    const customer = view({ withoutLabels: [11] })
    expect(names(customer)).toEqual(['1.0'])
    expect(isChanged(customer)).toBe(true)
    expect(isChanged(view({ print: { ...defaultView.print, title: 'x' } }))).toBe(false)
    // switch "Go-live" on and "1.0" off; switching back removes the override again
    let v = customer
    const pick = (name: string) => releaseChoices(versions, shownOf(v), v, 0).find((c) => c.version.name === name)!
    v = toggleRelease(v, pick('Go-live'))
    v = toggleRelease(v, pick('1.0'))
    expect([v.showReleases, v.hideReleases, names(v)]).toEqual([[3], [1], ['Go-live']])
    v = toggleRelease(toggleRelease(v, pick('Go-live')), pick('1.0'))
    expect([v.showReleases, v.hideReleases]).toEqual([[], []])
  })
})
