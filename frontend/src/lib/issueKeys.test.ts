import { describe, expect, it } from 'vitest'
import { issueKeyOfHref, projectOfKey, splitIssueKeys } from './issueKeys'

const P = new Set(['WEB', 'OPS2'])
const keys = (s: string) => splitIssueKeys(s, P).filter((p) => typeof p !== 'string').map((p) => (p as { key: string }).key)

describe('splitIssueKeys', () => {
  it('finds keys of known projects only', () => {
    expect(splitIssueKeys('See WEB-12, OPS2-3 and UTF-8.', P)).toEqual(['See ', { key: 'WEB-12' }, ', ', { key: 'OPS2-3' }, ' and UTF-8.'])
    expect(splitIssueKeys('(WEB-1)', P)).toEqual(['(', { key: 'WEB-1' }, ')'])
    expect(splitIssueKeys('WEB-1', P)).toEqual([{ key: 'WEB-1' }])
  })
  it('needs the key to stand on its own', () => {
    for (const s of ['xWEB-1', 'WEB-1x', 'WEB-1_2', 'web-1', 'NEWWEB-1', 'a-WEB-1', 'ÄWEB-1', 'WEB-', '@WEB-1', 'WEB-1ä']) {
      expect(splitIssueKeys(s, P)).toEqual([s])
    }
  })
  it('handles punctuation and keys next to each other', () => {
    expect(keys('WEB-1. WEB-2: WEB-3!')).toEqual(['WEB-1', 'WEB-2', 'WEB-3'])
    expect(keys('WEB-1,WEB-2')).toEqual(['WEB-1', 'WEB-2'])
    expect(keys('WEB-1.5')).toEqual(['WEB-1']) // a version-like suffix: the key is still the key
  })
  it('returns the text unchanged without projects', () => {
    expect(splitIssueKeys('WEB-1', new Set())).toEqual(['WEB-1'])
  })
})

describe('issueKeyOfHref', () => {
  const origin = 'https://todo.example.com'
  it.each([
    ['/i/WEB-12', 'WEB-12'],
    ['https://todo.example.com/i/WEB-12', 'WEB-12'],
    ['/browse/WEB-12', 'WEB-12'],
    ['https://todo.example.com/browse/WEB-12', 'WEB-12'],
    ['https://other.example.com/browse/WEB-12', null],
    ['https://other.example.com/i/WEB-12', null],
    ['//other.example.com/i/WEB-12', null],
    ['https://todo.example.com/i/WEB-12?x=1', null],
    ['https://todo.example.com/i/WEB-12?full=1', 'WEB-12'],
    ['/i/WEB-12?full=1', 'WEB-12'],
    ['/i/WEB-12?full=1&x=1', null],
    ['//todo.example.com/i/WEB-12', 'WEB-12'],
    ['/\\evil.example.com/i/WEB-12', null],
    ['i/WEB-12', null],
    ['https://todo.example.com/i/WEB-12#c', null],
    ['/i/WEB-12/', null],
    ['/i/web-12', null],
    ['/p/WEB/board', null],
    ['javascript:alert(1)', null],
    [undefined, null],
  ])('%s → %s', (href, want) => {
    expect(issueKeyOfHref(href, origin)).toBe(want)
  })
})

describe('projectOfKey', () => {
  it('is the part before the last dash', () => {
    expect(projectOfKey('OPS2-17')).toBe('OPS2')
  })
})
