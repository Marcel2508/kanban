import { describe, expect, it } from 'vitest'
import { nextPanelState, panelDepth } from './panelHistory'

describe('panelHistory', () => {
  it('reads the depth defensively', () => {
    expect(panelDepth(null)).toBe(0)
    expect(panelDepth(undefined)).toBe(0)
    expect(panelDepth({ panel: 'x' })).toBe(0)
    expect(panelDepth({ panel: -1 })).toBe(0)
    expect(panelDepth({ panel: 2 })).toBe(2)
  })
  it('stacks panels', () => {
    expect(nextPanelState(null)).toEqual({ panel: 1 })
    expect(nextPanelState({ panel: 1 })).toEqual({ panel: 2 })
  })
})
