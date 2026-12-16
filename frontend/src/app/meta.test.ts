import { describe, expect, it } from 'vitest'
import { versionLabel } from './meta'

describe('versionLabel', () => {
  it('puts a v before version numbers', () => {
    expect(versionLabel('1.2.0')).toBe('v1.2.0')
    expect(versionLabel('1.2.0-3-gabc1234')).toBe('v1.2.0-3-gabc1234')
    expect(versionLabel('0.0.0-dev')).toBe('v0.0.0-dev')
  })
  it('shows a bare commit (no tag yet) as it is', () => {
    expect(versionLabel('abc1234')).toBe('abc1234')
  })
})
