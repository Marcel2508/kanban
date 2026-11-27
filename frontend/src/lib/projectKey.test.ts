import { describe, expect, it } from 'vitest'
import { suggestKey } from './projectKey'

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
