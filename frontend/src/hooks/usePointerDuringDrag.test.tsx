// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { usePointerDuringDrag } from './usePointerDuringDrag'

// left half: 'a', right half: 'b'
const locate = (x: number) => (x < 100 ? 'a' : 'b')
const mouse = (x: number) => act(() => { window.dispatchEvent(new MouseEvent('pointermove', { clientX: x, clientY: 0 })) })
const finger = (x: number) => act(() => {
  const e = new Event('touchmove') as Event & { touches: { clientX: number; clientY: number }[] }
  e.touches = [{ clientX: x, clientY: 0 }]
  window.dispatchEvent(e)
})

describe('usePointerDuringDrag', () => {
  afterEach(() => vi.restoreAllMocks())

  it('follows the mouse and a finger while a drag runs, idle before and after', () => {
    const { result } = renderHook(() => usePointerDuringDrag<string | null>(locate, null))
    mouse(150)
    expect(result.current.value).toBeNull() // no drag yet
    act(() => result.current.start())
    mouse(150)
    expect(result.current.value).toBe('b')
    finger(20)
    expect(result.current.value).toBe('a')
    expect(result.current.current()).toBe('a')
    act(() => result.current.stop())
    expect(result.current.value).toBeNull()
    mouse(150)
    expect(result.current.current()).toBeNull()
  })

  it('re-renders only when the value changes', () => {
    let renders = 0
    const { result } = renderHook(() => { renders++; return usePointerDuringDrag(locate, null) })
    act(() => result.current.start())
    mouse(10)
    const before = renders
    mouse(20)
    mouse(30)
    expect(renders).toBe(before)
    mouse(150)
    expect(renders).toBeGreaterThan(before)
  })

  it('removes its listeners when unmounted mid-drag', () => {
    const add = vi.spyOn(window, 'addEventListener')
    const { result, unmount } = renderHook(() => usePointerDuringDrag(locate, null))
    act(() => result.current.start())
    const signals = add.mock.calls.map((c) => (c[2] as AddEventListenerOptions | undefined)?.signal).filter(Boolean)
    expect(signals.length).toBe(2)
    unmount()
    expect(signals.every((sig) => sig!.aborted)).toBe(true)
  })
})
