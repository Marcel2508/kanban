import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useT } from '../i18n'
import { isCoarsePointer } from '../lib/viewport'
import { IconChevronDown } from './ui'

export interface PickerOption {
  value: string
  label: string
  icon?: ReactNode
  hint?: string
  /** extra text matched by the search box */
  keywords?: string
  /** rendered muted (e.g. released versions) */
  dim?: boolean
}

interface Props {
  value: string
  options: PickerOption[]
  onChange: (value: string) => void
  /** trigger content */
  children: ReactNode
  ariaLabel: string
  disabled?: boolean
  searchable?: boolean
  width?: number
  align?: 'left' | 'right'
  className?: string
  title?: string
  searchPlaceholder?: string
  /** dynamic entry derived from the search text, e.g. "Create version 'x'" */
  extraOption?: (query: string) => PickerOption | null
  /** on-screen keyboard for the search box, e.g. "decimal" for numbers */
  searchInputMode?: React.HTMLAttributes<HTMLInputElement>['inputMode']
  /** Multi-select: these values are checked, choosing one calls onChange and keeps the menu open. */
  multi?: string[]
}

/**
 * Accessible dropdown picker rendered in a portal (so it is never clipped by
 * scroll containers like the issue panel). Arrow keys, Enter, Esc, type-to-search.
 */
export function Picker({ value, options, onChange, children, ariaLabel, disabled, searchable, width = 248, align = 'left', className = '', title, searchPlaceholder, extraOption, searchInputMode, multi }: Props) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const [q, setQ] = useState('')
  const [sel, setSel] = useState(0)
  const [pos, setPos] = useState<{ left: number; width: number; top?: number; bottom?: number; maxHeight: number } | null>(null)
  const btn = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const search = useRef<HTMLInputElement>(null)

  const filtered = useMemo(() => {
    const s = q.trim().toLowerCase()
    const list = s ? options.filter((o) => (o.label + ' ' + (o.hint ?? '') + ' ' + (o.keywords ?? '')).toLowerCase().includes(s)) : options
    const extra = extraOption && q.trim() ? extraOption(q.trim()) : null
    return extra ? [...list, extra] : list
  }, [q, options, extraOption])

  const place = () => {
    const r = btn.current?.getBoundingClientRect()
    if (!r) return false
    const vw = window.innerWidth
    const vh = window.innerHeight
    if (r.bottom < 0 || r.top > vh) return false // trigger scrolled out of view
    // form-style triggers (Select) get a menu at least as wide as the field
    const w = Math.min(className.includes('as-input') ? Math.max(width, r.width) : width, vw - 16)
    let left = align === 'right' ? r.right - w : r.left
    left = Math.max(8, Math.min(left, vw - w - 8))
    const below = vh - r.bottom - 12
    const above = r.top - 12
    if (below >= 220 || below >= above) setPos({ left, width: w, top: r.bottom + 6, maxHeight: Math.min(360, below) })
    else setPos({ left, width: w, bottom: vh - r.top + 6, maxHeight: Math.min(360, above) })
    return true
  }

  const openMenu = () => {
    if (disabled) return
    place()
    setQ('')
    setSel(Math.max(0, options.findIndex((o) => o.value === value)))
    setOpen(true)
  }
  const close = (focusTrigger = true) => {
    setOpen(false)
    if (focusTrigger) btn.current?.focus()
  }
  const isOn = (v: string) => (multi ? multi.includes(v) : v === value)
  const choose = (o: PickerOption) => {
    if (multi) {
      onChange(o.value)
      // The search clears, so keep the highlight on the toggled option within the full list
      // and the focus in the search box for the next pick.
      setQ('')
      setSel(Math.max(0, options.findIndex((x) => x.value === o.value)))
      if (searchable && !isCoarsePointer()) search.current?.focus()
      return
    }
    close()
    if (o.value !== value) onChange(o.value)
  }

  useLayoutEffect(() => {
    if (!open) return
    // Touch: focusing the search box would pop up the keyboard (covering the list) on every tap.
    if (searchable && !isCoarsePointer()) search.current?.focus()
    else menu.current?.focus({ preventScroll: true })
  }, [open, searchable])

  useEffect(() => {
    if (!open) return
    // pointerdown (not mousedown): iOS only synthesizes mouse events for some tap targets
    const onDown = (e: PointerEvent) => {
      const target = e.target as Node
      if (menu.current?.contains(target) || btn.current?.contains(target)) return
      close(false)
    }
    const onScroll = (e: Event) => {
      const target = e.target
      if (target instanceof Node && menu.current?.contains(target)) return
      // A scroller that doesn't contain the trigger can't move it (e.g. a text field resetting
      // its scrollLeft on blur, or another list on the page).
      if (target instanceof Element && btn.current && !target.contains(btn.current)) return
      // The page or a container around the trigger scrolled (incl. iOS panning for the
      // keyboard): follow the trigger, close only once it is out of view.
      if (!place()) close(false)
    }
    // Only width changes count: on phones the height changes whenever the keyboard or browser bars move.
    const startWidth = window.innerWidth
    const onResize = () => { if (window.innerWidth !== startWidth || !place()) close(false) }
    document.addEventListener('pointerdown', onDown)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', onResize)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', onResize)
    }
  }, [open])

  useEffect(() => {
    menu.current?.querySelector('.menu-item.sel')?.scrollIntoView({ block: 'nearest' })
  }, [sel, open])

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); setSel((s) => Math.min(s + 1, filtered.length - 1)) }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setSel((s) => Math.max(s - 1, 0)) }
    else if (e.key === 'Enter') { e.preventDefault(); if (filtered[sel]) choose(filtered[sel]) }
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close() }
    else if (e.key === 'Tab') close(false)
  }

  return (
    <>
      <button
        ref={btn}
        type="button"
        className={`picker-trigger ${open ? 'open' : ''} ${className}`}
        disabled={disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={ariaLabel}
        title={title ?? ariaLabel}
        onClick={() => (open ? close() : openMenu())}
        onKeyDown={(e) => { if (e.key === 'ArrowDown' && !open) { e.preventDefault(); openMenu() } }}
      >
        {children}
      </button>
      {open && pos && createPortal(
        <div
          ref={menu}
          className="menu"
          role="listbox"
          aria-multiselectable={multi ? true : undefined}
          tabIndex={-1}
          aria-label={ariaLabel}
          style={{ left: pos.left, top: pos.top, bottom: pos.bottom, width: pos.width, maxHeight: pos.maxHeight }}
          onKeyDown={onKey}
        >
          {searchable && (
            <input
              ref={search}
              className="menu-search"
              inputMode={searchInputMode}
              placeholder={searchPlaceholder ?? t('app.search')}
              value={q}
              onChange={(e) => { setQ(e.target.value); setSel(0) }}
            />
          )}
          <div className="menu-items">
            {filtered.length === 0 && <div className="menu-empty">{t('app.noResults')}</div>}
            {filtered.map((o, i) => (
              <button
                key={o.value}
                type="button"
                role="option"
                aria-selected={isOn(o.value)}
                className={`menu-item ${i === sel ? 'sel' : ''} ${isOn(o.value) ? 'current' : ''} ${o.dim ? 'dim' : ''}`}
                onMouseEnter={() => setSel(i)}
                onClick={() => choose(o)}
              >
                {o.icon && <span className="menu-icon">{o.icon}</span>}
                <span className="menu-label">{o.label}</span>
                {o.hint && <span className="menu-hint">{o.hint}</span>}
                {isOn(o.value) && (
                  <svg className="menu-check" viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="M3.5 8.5l3 3 6-7" /></svg>
                )}
              </button>
            ))}
          </div>
        </div>,
        document.body,
      )}
    </>
  )
}

/** Form-style dropdown (replacement for a native <select>) built on Picker. */
export function Select({ value, options, onChange, ariaLabel, disabled, size, searchable, width, className = '', placeholder }: {
  value: string
  options: PickerOption[]
  onChange: (value: string) => void
  ariaLabel: string
  disabled?: boolean
  size?: 'sm'
  searchable?: boolean
  width?: number
  className?: string
  placeholder?: string
}) {
  const cur = options.find((o) => o.value === value)
  return (
    <Picker
      className={`as-input ${size === 'sm' ? 'as-input-sm' : ''} ${className}`}
      ariaLabel={ariaLabel}
      disabled={disabled}
      searchable={searchable ?? options.length > 8}
      width={width}
      value={value}
      onChange={onChange}
      options={options}
    >
      {cur?.icon}
      <span className={`label ${cur ? '' : 'muted'}`}>{cur?.label ?? placeholder ?? ''}</span>
      <span className="caret"><IconChevronDown /></span>
    </Picker>
  )
}
