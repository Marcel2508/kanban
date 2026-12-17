import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { IconChevronRight } from './ui'

/** An entry that does something; `checked` marks the current value in a choice (status, priority …). */
export interface MenuItem {
  kind: 'item'
  id: string
  label: string
  icon?: ReactNode
  hint?: string
  /** more text the filter box of a submenu matches (e.g. an e-mail address) */
  keywords?: string
  checked?: boolean
  danger?: boolean
  disabled?: boolean
  run: () => void
}

/** An entry that opens a list of items to the side; `searchable` puts a filter box on top. */
export interface MenuSub {
  kind: 'sub'
  id: string
  label: string
  icon?: ReactNode
  /** the current value, shown muted before the arrow */
  hint?: string
  items: MenuItem[]
  searchable?: boolean
  searchPlaceholder?: string
  empty?: string
}

export type MenuEntry = MenuItem | MenuSub | { kind: 'sep'; id: string }

interface Props {
  /** where the pointer was (viewport coordinates) */
  x: number
  y: number
  entries: MenuEntry[]
  /** names the menu for screen readers */
  label: string
  /** a line above the entries (e.g. which issue the menu is about) */
  header?: ReactNode
  onClose: () => void
}

const MARGIN = 8
const SUB_MAX_HEIGHT = 360

const HOVER_DELAY = 200
const matches = (i: MenuItem, q: string) => `${i.label} ${i.hint ?? ''} ${i.keywords ?? ''}`.toLowerCase().includes(q.trim().toLowerCase())

const usable = (e: MenuEntry | undefined): e is MenuItem | MenuSub => !!e && e.kind !== 'sep' && !(e.kind === 'item' && e.disabled)

/** Index of the next usable entry from `from` in direction `dir` (stays put at the ends). */
function step(list: (MenuEntry | undefined)[], from: number, dir: 1 | -1): number {
  for (let i = from + dir; i >= 0 && i < list.length; i += dir) if (usable(list[i])) return i
  return from
}

/**
 * Context menu at the pointer, portalled to the body: arrow keys, Enter, Esc; one level of submenus that
 * open to the side (→ / hover; ← or Esc closes them). Closes on a pointer down outside, scrolling,
 * resizing and leaving the window; the focus goes back where it was.
 */
export function ContextMenu({ x, y, entries, label, header, onClose }: Props) {
  const root = useRef<HTMLDivElement>(null)
  const subRef = useRef<HTMLDivElement>(null)
  const search = useRef<HTMLInputElement>(null)
  const itemRefs = useRef<(HTMLButtonElement | null)[]>([])
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null)
  // nothing highlighted until the pointer or an arrow key picks an entry
  const [sel, setSel] = useState(-1)
  const [open, setOpen] = useState<number | null>(null)
  const [subSel, setSubSel] = useState(-1)
  const [q, setQ] = useState('')
  const [subPos, setSubPos] = useState<{ left: number; top: number; maxHeight: number } | null>(null)
  const closeRef = useRef(onClose)
  useLayoutEffect(() => {
    closeRef.current = onClose
  })
  // Screen readers follow the highlighted entry through aria-activedescendant (the focus stays on the menu).
  const uid = useId()
  const rootId = (i: number) => `${uid}-r${i}`
  const subId = (i: number) => `${uid}-s${i}`
  const headId = `${uid}-head`
  // Moving the pointer from an entry to its submenu may cross other entries: switch only after a pause.
  const hoverTimer = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(hoverTimer.current), [])

  const sub = open !== null && entries[open]?.kind === 'sub' ? (entries[open] as MenuSub) : null
  const subItems = useMemo(() => {
    if (!sub) return []
    return q.trim() ? sub.items.filter((i) => matches(i, q)) : sub.items
  }, [sub, q])

  // Clamp into the viewport once the size is known; the focus moves into the menu, and back on close.
  // offsetWidth/Height, not getBoundingClientRect: the opening animation scales the menu down a little.
  useLayoutEffect(() => {
    const el = root.current
    if (!el) return
    setPos({
      left: Math.max(MARGIN, Math.min(x, window.innerWidth - el.offsetWidth - MARGIN)),
      top: Math.max(MARGIN, Math.min(y, window.innerHeight - el.offsetHeight - MARGIN)),
    })
    const before = document.activeElement as HTMLElement | null
    el.focus({ preventScroll: true })
    return () => {
      if (before?.isConnected) before.focus({ preventScroll: true })
    }
  }, [x, y])

  useEffect(() => {
    const close = () => closeRef.current()
    const onDown = (e: PointerEvent) => {
      const t = e.target as Node
      if (root.current?.contains(t) || subRef.current?.contains(t)) return
      close()
    }
    const onScroll = (e: Event) => {
      const t = e.target
      if (t instanceof Node && (root.current?.contains(t) || subRef.current?.contains(t))) return
      close()
    }
    document.addEventListener('pointerdown', onDown, true)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', close)
    window.addEventListener('blur', close)
    return () => {
      document.removeEventListener('pointerdown', onDown, true)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', close)
      window.removeEventListener('blur', close)
    }
  }, [])

  // The submenu sits to the right of its entry, or to the left where there is no room.
  useLayoutEffect(() => {
    if (open === null || !sub) {
      setSubPos(null)
      return
    }
    const anchor = itemRefs.current[open]?.getBoundingClientRect()
    const el = subRef.current
    if (!anchor || !el) return
    const w = el.offsetWidth
    const h = Math.min(el.scrollHeight, SUB_MAX_HEIGHT)
    const right = anchor.right + 4
    const left = right + w + MARGIN <= window.innerWidth ? right : Math.max(MARGIN, anchor.left - 4 - w)
    const top = Math.max(MARGIN, Math.min(anchor.top - 5, window.innerHeight - h - MARGIN))
    setSubPos({ left, top, maxHeight: Math.min(SUB_MAX_HEIGHT, window.innerHeight - 2 * MARGIN) })
  }, [open, sub])

  useEffect(() => {
    subRef.current?.querySelector<HTMLElement>('.menu-item.sel')?.scrollIntoView?.({ block: 'nearest' })
  }, [subSel])
  useEffect(() => {
    if (sel >= 0) itemRefs.current[sel]?.scrollIntoView?.({ block: 'nearest' })
  }, [sel])

  const openSub = (i: number, focus: boolean) => {
    if (open !== i) {
      setOpen(i)
      setQ('')
    }
    setSubSel(focus ? 0 : -1)
    if (focus) requestAnimationFrame(() => ((entries[i] as MenuSub).searchable ? search.current : subRef.current)?.focus({ preventScroll: true }))
  }
  const closeSub = () => {
    setOpen(null)
    root.current?.focus({ preventScroll: true })
  }
  const hoverRoot = (i: number) => {
    setSel(i)
    window.clearTimeout(hoverTimer.current)
    const e = entries[i]
    const go = () => (e?.kind === 'sub' ? openSub(i, false) : setOpen(null))
    if (open === null || open === i) go()
    else hoverTimer.current = window.setTimeout(go, HOVER_DELAY)
  }
  const choose = (item: MenuItem) => {
    if (item.disabled) return
    onClose()
    item.run()
  }

  const onRootKey = (e: React.KeyboardEvent) => {
    const cur = entries[sel]
    if (e.key === 'ArrowDown') { e.preventDefault(); setSel((s) => step(entries, s, 1)); setOpen(null) }
    // nothing highlighted yet: ↑ starts at the last entry
    else if (e.key === 'ArrowUp') { e.preventDefault(); setSel((s) => step(entries, s < 0 ? entries.length : s, -1)); setOpen(null) }
    // the pointer highlighted an entry of the open submenu: Enter chooses it
    else if (e.key === 'Enter' && cur?.kind === 'sub' && open === sel && subItems[subSel]) { e.preventDefault(); choose(subItems[subSel]!) }
    else if ((e.key === 'ArrowRight' || e.key === 'Enter' || e.key === ' ') && cur?.kind === 'sub') { e.preventDefault(); openSub(sel, true) }
    else if ((e.key === 'Enter' || e.key === ' ') && cur?.kind === 'item') { e.preventDefault(); choose(cur) }
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onClose() }
    else if (e.key === 'Tab') { e.preventDefault(); onClose() }
  }
  const onSubKey = (e: React.KeyboardEvent) => {
    e.stopPropagation()
    if (e.key === 'ArrowDown') { e.preventDefault(); setSubSel((s) => step(subItems, s, 1)) }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setSubSel((s) => step(subItems, s, -1)) }
    else if (e.key === 'Enter' || (e.key === ' ' && e.target === subRef.current)) { e.preventDefault(); const it = subItems[subSel]; if (it) choose(it) }
    // Esc in the filter box clears it first
    else if (e.key === 'Escape' && q && e.target === search.current) { e.preventDefault(); setQ(''); setSubSel(-1) }
    else if (e.key === 'Escape' || (e.key === 'ArrowLeft' && e.target === subRef.current)) { e.preventDefault(); closeSub() }
    else if (e.key === 'Tab') { e.preventDefault(); onClose() }
  }

  const row = (item: MenuItem, i: number, id: string, selected: boolean, onHover: () => void) => (
    <button
      key={item.id}
      id={id}
      type="button"
      role={item.checked !== undefined ? 'menuitemradio' : 'menuitem'}
      aria-checked={item.checked !== undefined ? item.checked : undefined}
      aria-disabled={item.disabled || undefined}
      tabIndex={-1}
      className={`menu-item ${selected ? 'sel' : ''} ${item.checked ? 'current' : ''} ${item.danger ? 'danger' : ''} ${item.disabled ? 'disabled' : ''}`}
      ref={i >= 0 ? (el) => { itemRefs.current[i] = el } : undefined}
      onMouseEnter={onHover}
      onClick={() => choose(item)}
    >
      {item.icon !== undefined && <span className="menu-icon">{item.icon}</span>}
      <span className="menu-label">{item.label}</span>
      {item.hint && <span className="menu-hint">{item.hint}</span>}
      {item.checked && (
        <svg className="menu-check" viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden><path d="M3.5 8.5l3 3 6-7" /></svg>
      )}
    </button>
  )

  return createPortal(
    <>
      <div
        ref={root}
        className="menu ctx-menu"
        role="menu"
        aria-label={header ? undefined : label}
        aria-labelledby={header ? headId : undefined}
        aria-activedescendant={sel >= 0 ? rootId(sel) : undefined}
        tabIndex={-1}
        style={{ left: pos?.left ?? x, top: pos?.top ?? y, visibility: pos ? undefined : 'hidden' }}
        onKeyDown={onRootKey}
        onContextMenu={(e) => e.preventDefault()}
      >
        {header && <div className="ctx-head" id={headId}>{header}</div>}
        <div className="menu-items">
          {entries.map((e, i) => {
            if (e.kind === 'sep') return <div key={e.id} className="menu-sep" role="separator" />
            if (e.kind === 'item') return row(e, i, rootId(i), i === sel, () => hoverRoot(i))
            return (
              <button
                key={e.id}
                id={rootId(i)}
                type="button"
                role="menuitem"
                aria-haspopup="menu"
                aria-expanded={open === i}
                tabIndex={-1}
                className={`menu-item ${i === sel ? 'sel' : ''} ${open === i ? 'open' : ''}`}
                ref={(el) => { itemRefs.current[i] = el }}
                onMouseEnter={() => hoverRoot(i)}
                onClick={() => openSub(i, true)}
              >
                {e.icon !== undefined && <span className="menu-icon">{e.icon}</span>}
                <span className="menu-label">{e.label}</span>
                {e.hint && <span className="menu-hint">{e.hint}</span>}
                <span className="menu-sub-caret" aria-hidden><IconChevronRight size={14} /></span>
              </button>
            )
          })}
        </div>
      </div>
      {sub && (
        <div
          ref={subRef}
          className="menu ctx-menu ctx-sub"
          role="menu"
          aria-label={sub.label}
          aria-activedescendant={subSel >= 0 ? subId(subSel) : undefined}
          tabIndex={-1}
          style={{ left: subPos?.left ?? -9999, top: subPos?.top ?? 0, maxHeight: subPos?.maxHeight, visibility: subPos ? undefined : 'hidden' }}
          onKeyDown={onSubKey}
          onContextMenu={(e) => e.preventDefault()}
          onMouseEnter={() => { window.clearTimeout(hoverTimer.current); if (open !== null) setSel(open) }}
        >
          {sub.searchable && (
            <input
              ref={search}
              className="menu-search"
              placeholder={sub.searchPlaceholder}
              aria-label={sub.searchPlaceholder ?? sub.label}
              aria-activedescendant={subSel >= 0 ? subId(subSel) : undefined}
              value={q}
              onChange={(e) => { setQ(e.target.value); setSubSel(step(sub.items.filter((i) => matches(i, e.target.value)), -1, 1)) }}
            />
          )}
          <div className="menu-items">
            {subItems.length === 0 && <div className="menu-empty">{sub.empty}</div>}
            {subItems.map((it, i) => row(it, -1, subId(i), i === subSel, () => setSubSel(i)))}
          </div>
        </div>
      )}
    </>,
    document.body,
  )
}
