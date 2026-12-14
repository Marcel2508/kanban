import { describe, expect, it } from 'vitest'
import { computeBlocked, linksOf, retyped } from './hooks'
import { linkActivityText } from './activity'
import type { IssueLink } from './api'

const link = (id: number, type: IssueLink['type'], s: number, t: number): IssueLink => ({
  id, type, source_id: s, target_id: t, source_key: `W-${s}`, target_key: `W-${t}`, created_at: '',
})

describe('computeBlocked', () => {
  const lanes = [{ id: 1, is_done: false }, { id: 2, is_done: true }]
  it('marks targets of blocks links whose source is unfinished', () => {
    const issues = [{ id: 1, lane_id: 1 }, { id: 2, lane_id: 1 }, { id: 3, lane_id: 2 }, { id: 4, lane_id: 1 }]
    const m = computeBlocked([link(1, 'blocks', 1, 2), link(2, 'blocks', 3, 4), link(3, 'relates', 1, 4), link(4, 'blocks', 1, 4)], issues, lanes)
    expect(m.get(2)).toEqual(['W-1'])
    expect(m.get(4)).toEqual(['W-1']) // W-3 is done
    expect(m.has(1)).toBe(false)
  })
  it('takes the state of a blocker in another project from the link', () => {
    const f = (id: number, done: boolean): IssueLink => ({
      ...link(id, 'blocks', 50 + id, 2), source_key: `OPS-${id}`,
      foreign: { id: 50 + id, key: `OPS-${id}`, project_key: 'OPS', project_name: 'Ops', title: '', status: '', status_tone: done ? 'done' : 'todo', done },
    })
    expect(computeBlocked([f(1, false), f(2, true)], [{ id: 2, lane_id: 1 }], lanes).get(2)).toEqual(['OPS-1'])
    // project without access: id 0, only the key and whether it is done
    const h: IssueLink = { ...link(9, 'blocks', 0, 2), source_key: 'SEC-2', foreign: { hidden: true, key: 'SEC-2', done: false } }
    expect(computeBlocked([h], [{ id: 2, lane_id: 1 }], lanes).get(2)).toEqual(['SEC-2'])
  })
  it('ignores blockers that are not loaded (closed sprint)', () => {
    expect(computeBlocked([link(1, 'blocks', 9, 2)], [{ id: 2, lane_id: 1 }], lanes).size).toBe(0)
  })
})

describe('linksOf', () => {
  it('describes links from the issue point of view', () => {
    const ls = [link(1, 'blocks', 1, 2), link(2, 'duplicates', 3, 1), link(3, 'relates', 4, 1), link(4, 'blocks', 5, 6)]
    expect(linksOf(ls, 1).map((e) => `${e.kind}:${e.otherKey}`)).toEqual(['blocks:W-2', 'duplicated_by:W-3', 'relates:W-4'])
    expect(linksOf(ls, 2).map((e) => `${e.kind}:${e.otherKey}`)).toEqual(['blocked_by:W-1'])
  })
})

describe('linkActivityText', () => {
  const t = ((k: string, v?: Record<string, string>) => `${k}|${v ? Object.values(v).join(',') : ''}`) as never
  it('formats link activities and ignores others', () => {
    expect(linkActivityText(t, { action: 'link_added', field: 'blocked_by', old_value: '', new_value: 'W-1' })).toBe('act.link_added|links.kind.blocked_by|,W-1')
    expect(linkActivityText(t, { action: 'link_changed', field: 'blocked_by', old_value: 'relates', new_value: 'W-1' }))
      .toBe('act.link_changed|W-1,links.kind.relates|,links.kind.blocked_by|')
    expect(linkActivityText(t, { action: 'updated', field: 'title', old_value: '', new_value: 'x' })).toBeNull()
  })
})

describe('retyped', () => {
  // W-1 relates W-2, changed from W-2's side
  const l = link(7, 'relates', 1, 2)
  it('turns the direction around for "blocked by" and "has duplicate"', () => {
    expect(retyped(l, 2, 'blocked_by')).toMatchObject({ id: 7, type: 'blocks', source_id: 1, source_key: 'W-1', target_id: 2, target_key: 'W-2' })
    expect(retyped(l, 2, 'duplicated_by')).toMatchObject({ type: 'duplicates', source_id: 1, target_id: 2 })
    expect(linksOf([retyped(l, 2, 'blocked_by')], 2)[0]!.kind).toBe('blocked_by')
  })
  it('points away from the issue for "blocks" and "duplicates"', () => {
    expect(retyped(l, 2, 'blocks')).toMatchObject({ type: 'blocks', source_id: 2, source_key: 'W-2', target_id: 1, target_key: 'W-1' })
    expect(retyped(link(8, 'blocks', 2, 1), 1, 'duplicates')).toMatchObject({ type: 'duplicates', source_id: 1, target_id: 2 })
  })
  it('"relates" points away from the issue, a link that already relates stays as it is', () => {
    expect(retyped(link(9, 'blocks', 2, 1), 1, 'relates')).toMatchObject({ type: 'relates', source_id: 1, target_id: 2 })
    expect(retyped(l, 2, 'relates')).toBe(l)
  })
})
