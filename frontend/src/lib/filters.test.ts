import { describe, expect, it } from 'vitest'
import { issue, member, version } from '../test/fixtures'
import { applyFilter, emptyFilter, isFiltered, parseFilter, sanitizeFilter, type Filter } from './filters'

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
  it('filters by version', () => {
    expect(run({ version: '3' })).toEqual([1])
    expect(run({ version: 'none' })).toEqual([2, 3])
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
