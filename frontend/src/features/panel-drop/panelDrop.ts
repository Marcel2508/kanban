// Dragging a board card or backlog row onto the open issue's panel (mouse only). The pages report drag
// start and end; while a drag runs, the pointer is tracked against the panel and the sections that
// registered as drop zones (useDropZone). Over the panel the pages' own lists take no drop, so a card let
// go there stays where it was, or goes into the section under the pointer when that section takes it.
import { useEffect, useRef, useSyncExternalStore, type RefObject } from 'react'
import type { Issue } from '../../api'
import { isCoarsePointer } from '../../lib/viewport'
import './panel-drop.css'

interface Zone {
  el: () => HTMLElement | null
  accepts: (i: Issue) => boolean
  drop: (i: Issue) => void
}

interface State {
  /** the issue being dragged (null: no drag, or no panel open when it started) */
  dragged: Issue | null
  overPanel: boolean
  overZone: Zone | null
}

const PANEL = 'aside.panel'
const PANEL_SCROLL = 'aside.panel .panel-scroll'

const IDLE: State = { dragged: null, overPanel: false, overZone: null }
let state: State = IDLE
const zones = new Set<Zone>()
const listeners = new Set<() => void>()
let last: { x: number; y: number } | null = null

function set(next: State) {
  if (next.dragged === state.dragged && next.overPanel === state.overPanel && next.overZone === state.overZone) return
  state = next
  // for the styles: no hover effects in the panel during a drag, a see-through card over it
  const root = document.documentElement.classList
  root.toggle('panel-dragging', !!next.dragged)
  root.toggle('panel-drop-over', next.overPanel)
  listeners.forEach((l) => l())
}

const inside = (el: Element | null, x: number, y: number) => {
  if (!el) return false
  const r = el.getBoundingClientRect()
  return x >= r.left && x <= r.right && y >= r.top && y <= r.bottom
}

function locate() {
  const dragged = state.dragged
  if (!dragged || !last) return
  const { x, y } = last
  const panel = document.querySelector(PANEL)
  // The library picks its drop target by the card's centre, not the pointer: over the panel counts
  // either, so a card held by its edge never lands in a lane hidden behind the panel.
  // issue keys are letters, digits and a dash: safe inside the attribute selector
  const card = document.querySelector(`[data-rfd-draggable-id="${dragged.key}"]`)?.getBoundingClientRect()
  const overPanel = inside(panel, x, y) || (!!card && inside(panel, card.left + card.width / 2, card.top + card.height / 2))
  // zones may nest (the link groups inside the links section): the smallest one under the pointer wins
  let overZone: Zone | null = null
  let best = Infinity
  if (overPanel) {
    for (const z of zones) {
      const el = z.el()
      if (!el || !z.accepts(dragged) || !inside(el, x, y)) continue
      const r = el.getBoundingClientRect()
      if (r.width * r.height < best) { best = r.width * r.height; overZone = z }
    }
  }
  set({ dragged, overPanel, overZone })
}

// The panel scrolls while the pointer rests near its top or bottom edge (the library scrolls only its
// own lists), so sections below the fold can be reached.
const EDGE = 60
const MAX_SPEED = 18
let speed = 0
let frame = 0

function autoScroll() {
  frame = 0
  const el = document.querySelector(PANEL_SCROLL)
  if (!speed || !el || !state.dragged) return
  const before = el.scrollTop
  el.scrollTop += speed // the scroll listener then finds the zone now under the pointer
  if (el.scrollTop === before) return // at the end: the next pointer move starts it again
  frame = requestAnimationFrame(autoScroll)
}

function updateSpeed() {
  const el = document.querySelector(PANEL_SCROLL)
  speed = 0
  if (el && last && state.overPanel) {
    const r = el.getBoundingClientRect()
    if (last.y < r.top + EDGE) speed = -MAX_SPEED * Math.min(1, (r.top + EDGE - last.y) / EDGE)
    else if (last.y > r.bottom - EDGE) speed = MAX_SPEED * Math.min(1, (last.y - (r.bottom - EDGE)) / EDGE)
  }
  if (speed && !frame) frame = requestAnimationFrame(autoScroll)
}

function stopScroll() {
  speed = 0
  if (frame) cancelAnimationFrame(frame)
  frame = 0
}

const onMove = (e: MouseEvent) => {
  last = { x: e.clientX, y: e.clientY }
  locate()
  updateSpeed()
}
// the panel may scroll under a resting pointer (wheel during the drag)
const onScroll = () => locate()

/**
 * A drag of `issue` started on a page (board, backlog). Tracked only for the mouse (`mode` FLUID: not the
 * keyboard; no touch screens) and while an issue panel is open.
 */
export function startPanelDrag(issue: Issue | undefined, mode: 'FLUID' | 'SNAP') {
  if (!issue || mode !== 'FLUID' || isCoarsePointer() || !document.querySelector(PANEL)) return
  last = null
  window.addEventListener('mousemove', onMove, true)
  window.addEventListener('scroll', onScroll, true)
  set({ dragged: issue, overPanel: false, overZone: null })
}

/**
 * The drag ended (`dropped`: let go, not cancelled with Escape). True when it ended over the panel: the
 * page then ignores the drop (its lists take none there), and the section under the pointer gets the
 * issue if it takes it.
 */
export function endPanelDrag(dropped: boolean): boolean {
  const { dragged, overPanel, overZone } = state
  if (!dragged) return false
  window.removeEventListener('mousemove', onMove, true)
  window.removeEventListener('scroll', onScroll, true)
  stopScroll()
  last = null
  set(IDLE)
  if (dropped && overZone) overZone.drop(dragged)
  return overPanel
}

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => listeners.delete(l)
}

function usePanelDrag(): State {
  return useSyncExternalStore(subscribe, () => state, () => IDLE)
}

/** Whether a drag is over the panel (for the pages: no drop into their lists then). */
export function usePanelDragOver(): boolean {
  return useSyncExternalStore(subscribe, () => state.overPanel, () => false)
}

/** Whether a card is being dragged while the panel is open (the panel then keeps its layout). */
export const panelDragActive = () => state.dragged !== null

/**
 * Registers a panel section as a drop zone while `enabled`. Returns how it shows during a drag: 'ok'
 * (takes the dragged issue), 'over' (… and the pointer is over it), or null.
 */
export function useDropZone(ref: RefObject<HTMLElement | null>, enabled: boolean, accepts: (i: Issue) => boolean, drop: (i: Issue) => void): 'ok' | 'over' | null {
  const latest = useRef({ accepts, drop })
  latest.current = { accepts, drop }
  const zone = useRef<Zone>(null)
  zone.current ??= { el: () => ref.current, accepts: (i) => latest.current.accepts(i), drop: (i) => latest.current.drop(i) }
  useEffect(() => {
    if (!enabled) return
    const z = zone.current!
    zones.add(z)
    return () => { zones.delete(z) }
  }, [enabled])
  const s = usePanelDrag()
  if (!enabled || !s.dragged || !accepts(s.dragged)) return null
  return s.overZone === zone.current ? 'over' : 'ok'
}
