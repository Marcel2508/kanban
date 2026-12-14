import { act } from '@testing-library/react'
import type { Issue } from '../api'
import { endPanelDrag, startPanelDrag } from '../features/panel-drop/panelDrop'

/** A DOMRect for stubbing getBoundingClientRect (jsdom has no layout: every box is 0×0). */
export const rect = (left: number, top: number, width: number, height: number): DOMRect => ({
  left, top, width, height, right: left + width, bottom: top + height, x: left, y: top, toJSON: () => ({}),
})

/**
 * Drags `issue` (as from the board) over `target`, a drop zone inside an `<aside class="panel">`: the
 * panel and the target get boxes, every other zone stays 0×0, so the target is the one under the pointer.
 * The drag stays running; end it with endPanelDrag (or use dropOnto).
 */
export function dragOver(target: HTMLElement, issue: Issue) {
  const panel = target.closest<HTMLElement>('aside.panel')
  if (!panel) throw new Error('dragOver: render the section inside <aside className="panel">')
  panel.getBoundingClientRect = () => rect(0, 0, 1000, 1000)
  target.getBoundingClientRect = () => rect(10, 10, 500, 100)
  act(() => {
    startPanelDrag(issue, 'FLUID')
    window.dispatchEvent(new MouseEvent('mousemove', { clientX: 20, clientY: 20 }))
  })
}

/** dragOver, then lets go: true when the drop ended over the panel (the page skips its own drop). */
export function dropOnto(target: HTMLElement, issue: Issue): boolean {
  dragOver(target, issue)
  let overPanel = false
  act(() => { overPanel = endPanelDrag(true) })
  return overPanel
}
