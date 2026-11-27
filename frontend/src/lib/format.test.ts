import { describe, expect, it } from 'vitest'
import { member } from '../test/fixtures'
import { formatSize, initials, memberName, projectBadge } from './format'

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

describe('initials, memberName, projectBadge', () => {
  it('builds initials from up to two words', () => {
    expect(initials('Anna Maria Schneider')).toBe('AS')
    expect(initials('anna')).toBe('A')
    expect(initials('   ')).toBe('?')
  })
  it('looks up member names', () => {
    const members = [member({ user_id: 1, name: 'Anna' })]
    expect(memberName(members, 1)).toBe('Anna')
    expect(memberName(members, 2)).toBe('')
    expect(memberName(members, null)).toBe('')
  })
  it('uses the first two key letters as badge', () => {
    expect(projectBadge('WEB')).toBe('WE')
  })
})
