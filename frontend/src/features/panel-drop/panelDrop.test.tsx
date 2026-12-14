// @vitest-environment jsdom
import { act, cleanup, render } from '@testing-library/react'
import { useRef } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Issue } from '../../api'
import { issue } from '../../test/fixtures'
import { endPanelDrag, startPanelDrag, useDropZone, usePanelDragOver } from './panelDrop'

import { rect } from '../../test/panelDrop'

function Zone({ accepts, drop }: { accepts: (i: Issue) => boolean; drop: (i: Issue) => void }) {
  const ref = useRef<HTMLDivElement>(null)
  const state = useDropZone(ref, true, accepts, drop)
  return <div ref={ref} data-testid="zone" data-state={state ?? ''} />
}

function setup(accepts = () => true) {
  const drop = vi.fn()
  const panel = document.createElement('aside')
  panel.className = 'panel'
  document.body.appendChild(panel)
  panel.getBoundingClientRect = () => rect(500, 0, 500, 800)
  const r = render(<Zone accepts={accepts} drop={drop} />, { container: panel.appendChild(document.createElement('div')) })
  r.getByTestId('zone').getBoundingClientRect = () => rect(520, 100, 400, 200)
  return { drop, zone: r.getByTestId('zone'), panel }
}
const move = (x: number, y: number) => window.dispatchEvent(new MouseEvent('mousemove', { clientX: x, clientY: y }))

afterEach(() => { endPanelDrag(false); cleanup(); document.body.innerHTML = '' })

describe('panel drop', () => {
  it('drops into the zone under the pointer and tells the page to skip its own drop', async () => {
    const { drop, zone } = setup()
    const d = issue({ key: 'WEB-4' })
    startPanelDrag(d, 'FLUID')
    await vi.waitFor(() => expect(zone.dataset.state).toBe('ok'))
    move(600, 150)
    await vi.waitFor(() => expect(zone.dataset.state).toBe('over'))
    expect(endPanelDrag(true)).toBe(true)
    expect(drop).toHaveBeenCalledWith(d)
  })

  it('does nothing when cancelled, outside the panel, or when the zone refuses the issue', () => {
    const a = setup()
    startPanelDrag(issue(), 'FLUID')
    move(600, 150)
    expect(endPanelDrag(false)).toBe(true) // Escape: over the panel, but no drop
    startPanelDrag(issue(), 'FLUID')
    move(100, 150)
    expect(endPanelDrag(true)).toBe(false) // the page handles it
    expect(a.drop).not.toHaveBeenCalled()
    document.body.innerHTML = ''

    const b = setup(() => false)
    startPanelDrag(issue(), 'FLUID')
    move(600, 150)
    expect(endPanelDrag(true)).toBe(true) // over the panel: stays where it was
    expect(b.drop).not.toHaveBeenCalled()
  })

  it('picks the innermost of nested zones (a link group inside the links section)', () => {
    const outer = setup()
    const inner = vi.fn()
    function Inner() {
      const ref = useRef<HTMLDivElement>(null)
      useDropZone(ref, true, () => true, inner)
      return <div ref={ref} data-testid="inner" />
    }
    const r = render(<Inner />, { container: outer.zone.appendChild(document.createElement('div')) })
    r.getByTestId('inner').getBoundingClientRect = () => rect(530, 150, 300, 40)
    startPanelDrag(issue(), 'FLUID')
    move(600, 160)
    endPanelDrag(true)
    expect(inner).toHaveBeenCalledTimes(1)
    expect(outer.drop).not.toHaveBeenCalled()
    startPanelDrag(issue(), 'FLUID')
    move(600, 260) // in the section, below the group
    endPanelDrag(true)
    expect(inner).toHaveBeenCalledTimes(1)
    expect(outer.drop).toHaveBeenCalledTimes(1)
  })

  it('ignores keyboard drags and pages without an open panel', () => {
    const { drop } = setup()
    startPanelDrag(issue(), 'SNAP')
    move(600, 150)
    expect(endPanelDrag(true)).toBe(false)
    document.body.innerHTML = ''
    startPanelDrag(issue(), 'FLUID')
    expect(endPanelDrag(true)).toBe(false)
    expect(drop).not.toHaveBeenCalled()
  })

  it('counts the card’s centre over the panel: the library drops by it, not by the pointer', () => {
    const { drop } = setup()
    const card = document.body.appendChild(document.createElement('div'))
    card.setAttribute('data-rfd-draggable-id', 'WEB-4')
    card.getBoundingClientRect = () => rect(420, 100, 200, 100) // centre x 520: over the panel
    startPanelDrag(issue({ key: 'WEB-4' }), 'FLUID')
    move(480, 150) // the pointer is left of the panel (it starts at 500)
    expect(endPanelDrag(true)).toBe(true)
    expect(drop).not.toHaveBeenCalled() // the zone goes by the pointer
  })

  it('marks the page for the styles and tells the lists when they take no drop', () => {
    setup()
    const seen: boolean[] = []
    function List() {
      seen.push(usePanelDragOver())
      return null
    }
    render(<List />)
    const html = document.documentElement.classList
    act(() => startPanelDrag(issue(), 'FLUID'))
    expect(html.contains('panel-dragging')).toBe(true)
    expect(html.contains('panel-drop-over')).toBe(false)
    act(() => move(600, 150))
    expect(html.contains('panel-drop-over')).toBe(true)
    expect(seen.at(-1)).toBe(true)
    act(() => { endPanelDrag(true) })
    expect(html.contains('panel-dragging') || html.contains('panel-drop-over')).toBe(false)
    expect(seen.at(-1)).toBe(false)
  })

  it('a disabled or unmounted zone takes nothing', () => {
    const off = vi.fn()
    function Off() {
      const ref = useRef<HTMLDivElement>(null)
      useDropZone(ref, false, () => true, off)
      return <div ref={ref} data-testid="off" />
    }
    const { drop, panel } = setup()
    const r = render(<Off />, { container: panel.appendChild(document.createElement('div')) })
    r.getByTestId('off').getBoundingClientRect = () => rect(530, 150, 300, 40)
    startPanelDrag(issue(), 'FLUID')
    move(600, 160) // over both: the disabled one is ignored
    endPanelDrag(true)
    expect(off).not.toHaveBeenCalled()
    expect(drop).toHaveBeenCalledTimes(1)

    cleanup() // unmounts both
    startPanelDrag(issue(), 'FLUID')
    move(600, 160)
    endPanelDrag(true)
    expect(drop).toHaveBeenCalledTimes(1)
  })

  it('scrolls the panel while the pointer rests near its edge, until the end', () => {
    const frames: FrameRequestCallback[] = []
    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => frames.push(cb))
    vi.stubGlobal('cancelAnimationFrame', () => {})
    const { panel } = setup()
    const scroller = panel.appendChild(Object.assign(document.createElement('div'), { className: 'panel-scroll' }))
    scroller.getBoundingClientRect = () => rect(500, 0, 500, 800)
    let top = 0
    Object.defineProperty(scroller, 'scrollTop', { get: () => top, set: (v: number) => { top = Math.max(0, Math.min(v, 40)) } })
    startPanelDrag(issue(), 'FLUID')
    move(700, 790) // 10px above the bottom edge
    expect(frames).toHaveLength(1)
    frames.shift()!(0)
    expect(top).toBeGreaterThan(0)
    while (frames.length) frames.shift()!(0)
    expect(top).toBe(40) // the end: no further frame was asked for
    move(700, 400) // away from the edge: no scrolling
    expect(frames).toHaveLength(0)
    endPanelDrag(false)
    vi.unstubAllGlobals()
  })
})
