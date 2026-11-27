import { describe, expect, it } from 'vitest'
import type { Issue } from './api'
import { byRank, localRank, neighbours } from './hooks'
import { applyFilter, emptyFilter, isFiltered, type Filter } from './components/IssueBits'
import { suggestKey } from './pages/Setup'
import { formatSize } from './components/ui'
import { ApiError } from './api'
import { errorText, makeT } from './i18n'

let nextId = 1
function issue(p: Partial<Issue> = {}): Issue {
  const id = p.id ?? nextId++
  return {
    id,
    project_id: 1,
    number: id,
    key: `WEB-${id}`,
    title: `Issue ${id}`,
    lane_id: 1,
    sprint_id: null,
    parent_id: null,
    parent_key: null,
    priority: 'medium',
    assignee_id: null,
    reporter_id: 1,
    rank: id * 1024,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    subtask_count: 0,
    subtask_done: 0,
    comment_count: 0,
    attachment_count: 0,
    estimate: null,
    version_id: null,
    ...p,
  }
}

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

describe('suggestKey', () => {
  it.each([
    ['Website Relaunch', 'WR'],
    ['Marketing', 'MARK'],
    ['Ärzte Portal', 'AP'],
    ['a', 'AX'],
    ['', 'XX'],
    ['!!!', 'XX'],
    ['123 Projekt', 'P1P'],
    ['a b c d e f g h i j k l', 'ABCDEFGHIJ'],
  ])('%j → %s', (name, key) => {
    expect(suggestKey(name)).toBe(key)
  })
  it('always produces a valid project key', () => {
    for (const name of ['Über uns', 'x', '42', 'Ops & Infra 2026', '  spaced   out  ', 'ñandú', '日本語 プロジェクト']) {
      expect(suggestKey(name)).toMatch(/^[A-Z][A-Z0-9]{1,9}$/)
    }
  })
})

describe('formatSize', () => {
  it.each([
    [0, '0 B'],
    [1023, '1023 B'],
    [1024, '1 KB'],
    [1536, '2 KB'],
    [1024 * 1024, '1.0 MB'],
    [25 * 1024 * 1024, '25.0 MB'],
  ])('%d → %s', (n, s) => expect(formatSize(n)).toBe(s))
})

describe('i18n', () => {
  const de = makeT('de')
  const en = makeT('en')

  it('translates and interpolates', () => {
    expect(de('app.save')).toBe('Speichern')
    expect(en('app.save')).toBe('Save')
    expect(en('filter.count', { n: 3, t: 10 })).toBe('3 of 10')
    expect(de('backlog.subtasks', { d: 1, n: 2 })).toBe('1/2 Subtickets')
  })
  it('leaves unknown placeholders untouched', () => {
    expect(en('filter.count', { n: 1 })).toBe('1 of {t}')
  })
  it('errorText maps API error codes', () => {
    expect(errorText(en, new ApiError(401, 'invalid_credentials', 'x'))).toBe('Wrong login or password.')
    expect(errorText(de, new ApiError(502, 'smtp_failed', 'connection refused'))).toBe('Versand fehlgeschlagen: connection refused')
    expect(errorText(en, new ApiError(500, 'weird_code', 'boom'))).toBe('Something went wrong: boom')
    expect(errorText(en, 'plain string')).toBe('Something went wrong: plain string')
  })
})
