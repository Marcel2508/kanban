import { describe, expect, it } from 'vitest'
import { issue, member, version } from '../test/fixtures'
import { applyFilter, dropMissingEpic, emptyFilter, isFiltered, parseFilter, sanitizeFilter, type Filter, showsEpics, toggleEpics } from './filters'

describe('applyFilter', () => {
  const me = 7
  const issues = [
    issue({ id: 1, title: 'Fix login page', assignee_id: me, priority: 'high', version_id: 3 }),
    issue({ id: 2, title: 'Write docs', assignee_id: 8, priority: 'low' }),
    issue({ id: 3, title: 'Refactor', assignee_id: null, priority: 'high', key: 'WEB-3' }),
  ]
  const run = (f: Partial<Filter>) => applyFilter(issues, { ...emptyFilter, ...f }, me).map((i) => i.id)

  it('returns everything for the empty filter', () => {
    expect(run({})).toEqual([1, 2, 3])
    expect(isFiltered(emptyFilter)).toBe(false)
  })
  it('matches text in title and key, case-insensitively', () => {
    expect(run({ text: 'LOGIN' })).toEqual([1])
    expect(run({ text: 'web-3' })).toEqual([3])
    expect(run({ text: '   ' })).toEqual([1, 2, 3])
    expect(isFiltered({ ...emptyFilter, text: 'x' })).toBe(true)
  })
  it('filters by assignee: me, none, id', () => {
    expect(run({ assignee: 'me' })).toEqual([1])
    expect(run({ assignee: 'none' })).toEqual([3])
    expect(run({ assignee: '8' })).toEqual([2])
  })
  it('filters by priority and combines filters', () => {
    expect(run({ priority: 'high' })).toEqual([1, 3])
    expect(run({ priority: 'high', assignee: 'none' })).toEqual([3])
  })
  it('filters by label: one label or none', () => {
    const list = [issue({ id: 1, label_ids: [4, 5] }), issue({ id: 2, label_ids: [5] }), issue({ id: 3 })]
    const lb = (label: string) => applyFilter(list, { ...emptyFilter, label }, me).map((i) => i.id)
    expect(lb('5')).toEqual([1, 2])
    expect(lb('4')).toEqual([1])
    expect(lb('none')).toEqual([3])
    expect(isFiltered({ ...emptyFilter, label: '4' })).toBe(true)
    const stale = { ...emptyFilter, label: '9' }
    expect(sanitizeFilter(stale, [], [], [], [{ id: 4, project_id: 1, name: 'Bug', color: 'red' }])).toEqual(emptyFilter)
  })
  it('filters by issue type: one type or none', () => {
    const list = [issue({ id: 1, type_id: 2 }), issue({ id: 2, type_id: 3 }), issue({ id: 3 })]
    const ty = (type: string) => applyFilter(list, { ...emptyFilter, type }, me).map((i) => i.id)
    expect(ty('2')).toEqual([1])
    expect(ty('none')).toEqual([3])
    expect(isFiltered({ ...emptyFilter, type: '2' })).toBe(true)
    expect(sanitizeFilter({ ...emptyFilter, type: '9' }, [], [], [], [], [])).toEqual(emptyFilter)
  })
  it('filters by version', () => {
    expect(run({ version: '3' })).toEqual([1])
    expect(run({ version: 'none' })).toEqual([2, 3])
  })
  it('filters by status: done lanes or one lane; open/all leave it to the backlog sections', () => {
    const list = [issue({ id: 1, lane_id: 1 }), issue({ id: 2, lane_id: 2 }), issue({ id: 3, lane_id: 9 })]
    const ctx = { doneLanes: new Set([9]) }
    const st = (status: string) => applyFilter(list, { ...emptyFilter, status }, me, ctx).map((i) => i.id)
    expect(st('open')).toEqual([1, 2, 3])
    expect(st('all')).toEqual([1, 2, 3])
    expect(st('done')).toEqual([3])
    expect(st('2')).toEqual([2])
    expect(isFiltered({ ...emptyFilter, status: 'all' })).toBe(true)
  })
  it('filters blocked and unestimated issues', () => {
    const list = [issue({ id: 1, estimate: 3 }), issue({ id: 2, estimate: null }), issue({ id: 3, estimate: 5 })]
    const ctx = { blocked: new Map([[3, ['WEB-9']]]) }
    expect(applyFilter(list, { ...emptyFilter, more: 'blocked' }, me, ctx).map((i) => i.id)).toEqual([3])
    expect(applyFilter(list, { ...emptyFilter, more: 'unestimated' }, me, ctx).map((i) => i.id)).toEqual([2])
    expect(isFiltered({ ...emptyFilter, more: 'blocked' })).toBe(true)
  })
  it('reads filters stored before status/more existed as unfiltered', () => {
    const old = parseFilter(JSON.stringify({ text: '', assignee: 'all', priority: 'all', version: 'all' }))
    expect(isFiltered(old)).toBe(false)
  })
})

describe('parseFilter', () => {
  it('merges stored values over the empty filter', () => {
    expect(parseFilter('{"text":"x"}')).toEqual({ ...emptyFilter, text: 'x' })
    // filters stored before versions existed
    expect(parseFilter('{"text":"","assignee":"me","priority":"all"}').version).toBe('all')
  })
  it('falls back to the empty filter for garbage', () => {
    expect(parseFilter(null)).toEqual(emptyFilter)
    expect(parseFilter('not json')).toEqual(emptyFilter)
    expect(parseFilter('42')).toEqual(emptyFilter)
    expect(parseFilter('null')).toEqual(emptyFilter)
  })
})

describe('sanitizeFilter', () => {
  const members = [member({ user_id: 7 })]
  const versions = [version({ id: 3 })]
  it('keeps values that still exist and the special values', () => {
    const f: Filter = { text: 'a', assignee: '7', priority: 'high', version: '3' }
    expect(sanitizeFilter(f, members, versions)).toBe(f)
    const special: Filter = { ...emptyFilter, assignee: 'me', version: 'none' }
    expect(sanitizeFilter(special, members, versions)).toBe(special)
  })
  it('drops removed members and deleted versions', () => {
    expect(sanitizeFilter({ ...emptyFilter, assignee: '8', version: '4' }, members, versions)).toEqual(emptyFilter)
  })
})

describe('epic filter', () => {
  const inEpic = issue({ id: 1, epic_id: 10 })
  const sub = issue({ id: 2, parent_id: 1 })
  const loose = issue({ id: 3 })
  const epicOf = (i: { epic_id: number | null; parent_id: number | null }) => (i.parent_id === 1 ? 10 : i.epic_id)
  it('keeps issues of one epic (subtasks via the context) or those without', () => {
    expect(applyFilter([inEpic, sub, loose], { ...emptyFilter, epic: '10' }, 1, { epicOf }).map((i) => i.id)).toEqual([1, 2])
    expect(applyFilter([inEpic, sub, loose], { ...emptyFilter, epic: 'none' }, 1, { epicOf }).map((i) => i.id)).toEqual([3])
    // the epic itself is listed with its issues (board and backlog show it only with "Show epics")
    expect(applyFilter([issue({ id: 10 }), issue({ id: 11 }), inEpic], { ...emptyFilter, epic: '10' }, 1, { epicOf }).map((i) => i.id)).toEqual([10, 1])
    // without a context the issue's own epic counts
    expect(applyFilter([inEpic, sub, loose], { ...emptyFilter, epic: '10' }, 1).map((i) => i.id)).toEqual([1])
  })
  it('counts as filtered, and is dropped without an epic type', () => {
    expect(isFiltered({ ...emptyFilter, epic: '10' })).toBe(true)
    expect(isFiltered({ ...emptyFilter, showEpics: true })).toBe(true)
    // hiding them where they are shown by default (support boards) is a filter too
    expect(isFiltered({ ...emptyFilter, showEpics: false })).toBe(true)
    expect(showsEpics(emptyFilter, true)).toBe(true)
    expect(showsEpics({ ...emptyFilter, showEpics: false }, true)).toBe(false)
    expect(toggleEpics(emptyFilter, false)).toEqual({ ...emptyFilter, showEpics: true })
    expect(toggleEpics({ ...emptyFilter, showEpics: true }, false)).toEqual(emptyFilter)
    expect(sanitizeFilter({ ...emptyFilter, epic: '10', showEpics: true }, [], [], [], [], [])).toEqual(emptyFilter)
  })
  it('drops an epic that no longer exists', () => {
    const f = { ...emptyFilter, epic: '10', showEpics: true }
    expect(dropMissingEpic(f, [{ id: 10 }])).toBe(f)
    expect(dropMissingEpic(f, [{ id: 11 }])).toEqual({ ...f, epic: 'all' })
    const none = { ...emptyFilter, epic: 'none' }
    expect(dropMissingEpic(none, [])).toBe(none)
  })
})
