// @vitest-environment jsdom
import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { useRef } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useAnchoredPopover, type AnchoredPopoverHandlers } from './useAnchoredPopover'

function Harness({ open, handlers }: { open: boolean; handlers: AnchoredPopoverHandlers }) {
  const anchor = useRef<HTMLButtonElement>(null)
  const pop = useRef<HTMLDivElement>(null)
  useAnchoredPopover(open, anchor, pop, handlers)
  return (
    <div data-testid="scroller">
      <button ref={anchor}>anchor</button>
      <div ref={pop} data-testid="pop"><div data-testid="inside" /></div>
      <div data-testid="other" />
      <div data-testid="sibling-list" />
    </div>
  )
}

function setup(open = true, place = () => true) {
  const handlers = { place: vi.fn(place), onOutside: vi.fn(), onLost: vi.fn() }
  const r = render(<Harness open={open} handlers={handlers} />)
  return { ...r, handlers }
}

const startWidth = window.innerWidth
afterEach(() => {
  cleanup()
  window.innerWidth = startWidth
})

describe('useAnchoredPopover', () => {
  it('reports a pointer down outside, but not on the anchor or inside the popover', () => {
    const { getByTestId, getByText, handlers } = setup()
    fireEvent.pointerDown(getByText('anchor'))
    fireEvent.pointerDown(getByTestId('inside'))
    expect(handlers.onOutside).not.toHaveBeenCalled()
    fireEvent.pointerDown(getByTestId('other'))
    expect(handlers.onOutside).toHaveBeenCalledTimes(1)
  })

  it('does nothing while closed', () => {
    const { getByTestId, handlers } = setup(false)
    fireEvent.pointerDown(getByTestId('other'))
    fireEvent.scroll(window)
    expect(handlers.onOutside).not.toHaveBeenCalled()
    expect(handlers.place).not.toHaveBeenCalled()
  })

  it('follows scrolling around the anchor and gives up once it is out of view', () => {
    let visible = true
    const { getByTestId, handlers } = setup(true, () => visible)
    fireEvent.scroll(getByTestId('scroller'))
    expect(handlers.place).toHaveBeenCalledTimes(1)
    expect(handlers.onLost).not.toHaveBeenCalled()
    // scrolling inside the popover or a scroller that can't move the anchor is ignored
    fireEvent.scroll(getByTestId('inside'))
    fireEvent.scroll(getByTestId('sibling-list'))
    expect(handlers.place).toHaveBeenCalledTimes(1)
    visible = false
    fireEvent.scroll(window)
    expect(handlers.onLost).toHaveBeenCalledTimes(1)
  })

  it('re-places on height changes and gives up on width changes', () => {
    const { handlers } = setup()
    act(() => { window.dispatchEvent(new Event('resize')) })
    expect(handlers.place).toHaveBeenCalledTimes(1)
    expect(handlers.onLost).not.toHaveBeenCalled()
    window.innerWidth = startWidth + 100
    act(() => { window.dispatchEvent(new Event('resize')) })
    expect(handlers.onLost).toHaveBeenCalledTimes(1)
  })

  it('uses the latest handlers and unsubscribes when closed', () => {
    const first = { place: vi.fn(() => true), onOutside: vi.fn(), onLost: vi.fn() }
    const second = { place: vi.fn(() => true), onOutside: vi.fn(), onLost: vi.fn() }
    const { getByTestId, rerender } = render(<Harness open handlers={first} />)
    rerender(<Harness open handlers={second} />)
    fireEvent.pointerDown(getByTestId('other'))
    expect(first.onOutside).not.toHaveBeenCalled()
    expect(second.onOutside).toHaveBeenCalledTimes(1)
    rerender(<Harness open={false} handlers={second} />)
    fireEvent.pointerDown(getByTestId('other'))
    expect(second.onOutside).toHaveBeenCalledTimes(1)
  })
})
