import { describe, expect, it } from 'vitest'
import type { IssueType, Label } from '../../api'
import { issue, lane, version } from '../../test/fixtures'
import { epicRows } from './model'
import { cardWidth, dotColor, releasePlan, spreadCards } from './releases'
import { releaseRange } from './view'

const types: IssueType[] = [{ id: 2, project_id: 1, name: 'Epic', icon: 'epic', color: 'purple', position: 1, is_default: false, is_epic: true }]
const lanes = [lane({ id: 1, name: 'To do' }), lane({ id: 3, name: 'Done', position: 2, is_done: true })]
const versions = [
  version({ id: 1, name: '2.3', release_date: '2026-11-18', released: true }),
  version({ id: 2, name: '2.4', release_date: '2027-01-20' }),
  version({ id: 3, name: '2.5', release_date: '2027-03-17' }),
  version({ id: 4, name: '3.0', release_date: '2027-06-30' }),
  version({ id: 5, name: 'Someday', release_date: null }),
]
const epic = (p: Parameters<typeof issue>[0]) => issue({ type_id: 2, ...p })
const rows = epicRows([
  epic({ id: 1, title: 'SSO', version_id: 1, lane_id: 3, label_ids: [12] }),
  epic({ id: 2, title: 'Push', version_id: 2, label_ids: [99, 11] }),
  epic({ id: 3, title: 'Files', version_id: 2, label_ids: [10] }),
  epic({ id: 4, title: 'Offline', version_id: 3 }),
  epic({ id: 5, title: 'Tablet', version_id: 5 }),
  epic({ id: 6, title: 'Survey' }),
  epic({ id: 7, title: 'Roles', version_id: 4 }),
], types, lanes, versions, '2026-12-10')
const titles = (r: { epic: { title: string } }[]) => r.map((x) => x.epic.title)
const range = { from: '2026-11-01', to: '2027-05-01' }

describe('releases layout', () => {
  it('groups the epics by release in date order; the first unreleased one is next', () => {
    // 3.0 lies outside the range, the release of 2.5 is not among the flags shown
    const plan = releasePlan(rows, versions.filter((v) => v.id !== 3), range)
    expect(plan.groups.map((g) => [g.version.name, g.state, titles(g.rows)])).toEqual([
      ['2.3', 'released', ['SSO']],
      ['2.4', 'next', ['Files', 'Push']],
    ])
    expect(plan.groups[0]!.at).toBeGreaterThan(0)
    expect(plan.groups[1]!.at).toBeLessThan(1)
    // without a version, or a version without date; epics of a release not shown are left out
    expect(titles(plan.undated)).toEqual(['Survey', 'Tablet'])
  })

  it('"next" is the first unreleased release, also when it lies outside the range or has no card', () => {
    // 2.4 is next but before the range: 2.5 is only planned
    const later = { from: '2027-02-01', to: '2027-08-01' }
    expect(releasePlan(rows, versions, later).groups.map((g) => [g.version.name, g.state])).toEqual([['2.5', 'planned'], ['3.0', 'planned']])
    // 2.4 has no epics shown: no card, and none of the others is next
    expect(releasePlan(rows.filter((r) => r.epic.version_id !== 2), versions, range).groups.map((g) => g.state)).toEqual(['released', 'planned'])
  })

  it('an epic of a deleted version has no release', () => {
    const orphan = epicRows([epic({ id: 9, title: 'Orphan', version_id: 42 })], types, lanes, versions, '2026-12-10')
    expect(titles(releasePlan(orphan, versions, range).undated)).toEqual(['Orphan'])
  })

  it('releases without epics are left out', () => {
    expect(releasePlan(rows.filter((r) => r.epic.id !== 1), versions, range).groups.map((g) => [g.version.name, g.state])).toEqual([
      ['2.4', 'next'], ['2.5', 'planned'],
    ])
  })

  it('the automatic range covers the releases of the epics shown and today; a period wins', () => {
    expect(releaseRange({ kind: 'auto' }, rows, versions, '2026-12-10')).toEqual({ from: '2026-11-01', to: '2027-08-01' })
    expect(releaseRange({ kind: 'auto' }, rows.filter((r) => r.epic.id === 2), versions, '2026-12-10')).toEqual({ from: '2026-11-01', to: '2027-03-01' })
    expect(releaseRange({ kind: 'fixed', from: '2027-01', to: '2027-03' }, rows, versions, '2026-12-10')).toEqual({ from: '2027-01-01', to: '2027-04-01' })
  })

  it('dot colour: the first label that still exists', () => {
    const labels: Label[] = [{ id: 10, project_id: 1, name: 'Portal', color: 'blue' }, { id: 11, project_id: 1, name: 'App', color: 'green' }]
    const of = (title: string) => dotColor(rows.find((r) => r.epic.title === title)!, labels)?.name ?? null
    expect(['SSO', 'Push', 'Files', 'Offline'].map(of)).toEqual([null, 'App', 'Portal', null])
  })

  it('spreads cards without overlap, inside the width, near their markers', () => {
    expect(spreadCards([0.5], 0.2, 0.02)).toEqual([0.4])
    expect(spreadCards([0.02, 0.98], 0.2, 0.02)).toEqual([0, 0.8])
    const l = spreadCards([0.3, 0.32, 0.34], 0.2, 0.02)
    for (let i = 1; i < l.length; i++) expect(l[i]! - l[i - 1]!).toBeGreaterThanOrEqual(0.22 - 1e-9)
    expect(Math.min(...l)).toBeGreaterThanOrEqual(0)
    expect(Math.max(...l) + 0.2).toBeLessThanOrEqual(1 + 1e-9)
    expect(cardWidth(2, 0.02)).toBe(0.24)
    expect(cardWidth(6, 0.02)).toBeCloseTo(0.15, 5)
    // many releases: narrow, never negative
    expect(cardWidth(60, 0.02)).toBe(0.05)
  })
})
