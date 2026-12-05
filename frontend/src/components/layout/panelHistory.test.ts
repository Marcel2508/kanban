import { describe, expect, it } from 'vitest'
import { nextPanelState, pageChanged, pageChangedState, panelDepth } from './panelHistory'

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
  it('remembers a change of the page under the panel, also for panels opened on top', () => {
    expect(pageChangedState(null)).toBeNull() // no panel: nothing to remember
    const changed = pageChangedState({ panel: 1 })
    expect([pageChanged(changed), panelDepth(changed)]).toEqual([true, 1])
    expect(pageChanged(nextPanelState(changed))).toBe(true)
    expect(pageChanged(nextPanelState({ panel: 1 }))).toBe(false)
  })
})
