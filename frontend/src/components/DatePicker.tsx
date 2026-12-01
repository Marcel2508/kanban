import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { formatDate, useLang, useT } from '../i18n'
import { addDays, addMonths, dateOf, inRange, isoOf, monthGrid, monthStart, parseTypedDate } from '../lib/calendar'
import { isCoarsePointer } from '../lib/viewport'
import { IconCalendar, IconChevronLeft, IconChevronRight } from './ui'

const POP_W = 296

interface Props {
  /** YYYY-MM-DD, or '' for no date */
  value: string
  /** the picked day, or '' when the date was removed; may return the save's promise */
  onChange: (value: string) => void | Promise<void>
  ariaLabel: string
  min?: string | null
  max?: string | null
  disabled?: boolean
  /** offer "Remove" and accept an emptied field (default: true) */
  clearable?: boolean
  /** text of the empty field (default: the date format, e.g. "TT.MM.JJJJ") */
  placeholder?: string
  /** field look, like Picker's triggers: 'as-input' (default), 'as-input as-input-sm', 'pill', 'full' */
  className?: string
  icon?: ReactNode
}

/**
 * Date field: type a date (31.1.2027, 31/01/2027, 2027-01-31) or pick it in the calendar that opens on
 * click (month grid, Monday first, "Today", "Remove"). While typing, the calendar follows; Enter or
 * leaving the field takes the date (an invalid one reverts). Keyboard in the calendar (↓ from the
 * field): arrows by day/week, Page Up/Down by month (Shift: year), Home/End to the week's ends, Enter
 * picks, Escape closes. Days outside min/max can't be picked. On touch screens the field only opens
 * the calendar (no keyboard covering it).
 */
export function DatePicker({ value, onChange, ariaLabel, min, max, disabled, clearable = true, placeholder, className = 'as-input', icon }: Props) {
  const t = useT()
  const lang = useLang()
  const locale = lang === 'de' ? 'de-DE' : 'en-GB'
  const shown = value ? formatDate(value, lang) : ''
  const [text, setText] = useState(shown)
  const [bad, setBad] = useState(false)
  const [open, setOpen] = useState(false)
  const [focus, setFocus] = useState('') // the day the calendar shows / has keyboard focus
  const [pos, setPos] = useState<{ left: number; top?: number; bottom?: number } | null>(null)
  const field = useRef<HTMLSpanElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const pop = useRef<HTMLDivElement>(null)
  const moveFocus = useRef(false) // focus the day button after keyboard navigation in the calendar
  const today = isoOf(new Date())
  const touch = isCoarsePointer()

  const shownRef = useRef(shown)
  shownRef.current = shown
  useEffect(() => { setText(shown); setBad(false) }, [shown])

  const place = () => {
    const r = field.current?.getBoundingClientRect()
    if (!r) return false
    const vw = window.innerWidth
    const vh = window.innerHeight
    if (r.bottom < 0 || r.top > vh) return false
    const left = Math.max(8, Math.min(r.left, vw - POP_W - 8))
    const below = vh - r.bottom
    setPos(below >= 380 || below >= r.top ? { left, top: r.bottom + 6 } : { left, bottom: vh - r.top + 6 })
    return true
  }
  const startDay = () => value || (inRange(today, min, max) ? today : (min ?? max ?? today))
  const openPop = (day = startDay()) => {
    if (disabled || open) return
    setFocus(day)
    place()
    setOpen(true)
  }
  const close = () => setOpen(false)

  /** Takes a day (or '' = remove); the field shows the stored value again via `shown`. */
  const choose = (iso: string) => {
    if (iso && !inRange(iso, min, max)) return
    close()
    setText(iso ? formatDate(iso, lang) : '')
    setBad(false)
    // Once saved (or refused), the field shows what is stored.
    if (iso !== value) void Promise.resolve(onChange(iso)).finally(() => setText(shownRef.current))
    input.current?.focus({ preventScroll: true })
  }
  /** The typed text: a valid day is taken, an empty field removes the date, anything else reverts. */
  const commitText = () => {
    const s = text.trim()
    if (s === shown) return
    if (!s) return clearable ? choose('') : setText(shown)
    const iso = parseTypedDate(s)
    if (iso && inRange(iso, min, max)) choose(iso)
    else { setText(shown); setBad(false) }
  }

  const onType = (next: string) => {
    setText(next)
    const iso = parseTypedDate(next)
    setBad(!!next.trim() && (!iso || !inRange(iso, min, max)) && next.trim().length >= 6)
    if (iso) {
      if (open) setFocus(iso)
      else openPop(iso)
    } else if (!open) openPop()
  }
  const onFieldKey = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter') {
      e.preventDefault()
      commitText()
      close()
    } else if (e.key === 'Escape' && (open || text !== shown)) {
      e.preventDefault() // the dialog around stays open
      e.stopPropagation()
      setText(shown)
      setBad(false)
      close()
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      if (open) pop.current?.querySelector<HTMLButtonElement>(`[data-day="${focus}"]`)?.focus({ preventScroll: true })
      else { moveFocus.current = true; openPop() }
    } else if (e.key === 'Tab') {
      close()
    }
  }

  // Keyboard focus follows the focused day (also into another month).
  useLayoutEffect(() => {
    if (!open || !moveFocus.current) return
    moveFocus.current = false
    pop.current?.querySelector<HTMLButtonElement>(`[data-day="${focus}"]`)?.focus({ preventScroll: true })
  }, [open, focus])

  useEffect(() => {
    if (!open) return
    const onDown = (e: PointerEvent) => {
      const target = e.target as Node
      if (pop.current?.contains(target) || field.current?.contains(target)) return
      commitRef.current()
      close()
    }
    const onScroll = (e: Event) => {
      if (e.target instanceof Node && pop.current?.contains(e.target)) return
      if (!place()) close()
    }
    const startWidth = window.innerWidth
    const onResize = () => { if (window.innerWidth !== startWidth || !place()) close() }
    document.addEventListener('pointerdown', onDown)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', onResize)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', onResize)
    }
  }, [open])
  const commitRef = useRef(commitText)
  commitRef.current = commitText

  const go = (iso: string) => {
    moveFocus.current = true
    setFocus(iso)
  }
  const onGridKey = (e: React.KeyboardEvent) => {
    const steps: Record<string, () => string> = {
      ArrowLeft: () => addDays(focus, -1),
      ArrowRight: () => addDays(focus, 1),
      ArrowUp: () => addDays(focus, -7),
      ArrowDown: () => addDays(focus, 7),
      PageUp: () => addMonths(focus, e.shiftKey ? -12 : -1),
      PageDown: () => addMonths(focus, e.shiftKey ? 12 : 1),
      Home: () => addDays(focus, -((dateOf(focus).getDay() + 6) % 7)),
      End: () => addDays(focus, 6 - ((dateOf(focus).getDay() + 6) % 7)),
    }
    const step = steps[e.key]
    if (step) {
      e.preventDefault()
      go(step())
    }
  }
  const onPopKey = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      close()
      input.current?.focus({ preventScroll: true })
    }
  }

  const typing = text !== shown
  const days = useMemo(() => (focus ? monthGrid(focus) : []), [focus])
  const month = focus ? monthStart(focus) : ''
  const monthName = month ? new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric' }).format(dateOf(month)) : ''
  const weekdays = useMemo(() => {
    const f = new Intl.DateTimeFormat(locale, { weekday: 'short' })
    return Array.from({ length: 7 }, (_, i) => f.format(dateOf(addDays('2024-01-01', i)))) // 1 Jan 2024: a Monday
  }, [locale])
  const long = new Intl.DateTimeFormat(locale, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })

  return (
    <>
      <span
        ref={field}
        className={`picker-trigger date-trigger ${open ? 'open' : ''} ${bad ? 'invalid' : ''} ${disabled ? 'disabled' : ''} ${className}`}
        // Opening by click selects the date, so typing replaces it.
        onClick={() => { if (!disabled && !open) { input.current?.focus(); if (!touch) input.current?.select(); openPop() } }}
      >
        {icon ?? <IconCalendar />}
        <input
          ref={input}
          className="date-text"
          value={text}
          disabled={disabled}
          readOnly={touch}
          placeholder={placeholder ?? t('date.format')}
          role="combobox"
          aria-label={ariaLabel}
          aria-haspopup="dialog"
          aria-expanded={open}
          aria-invalid={bad || undefined}
          autoComplete="off"
          spellCheck={false}
          size={placeholder ? Math.max(placeholder.length, 10) : 10}
          onChange={(e) => onType(e.target.value)}
          onKeyDown={onFieldKey}
          // Leaving the field (not into the calendar) takes the typed date.
          onBlur={(e) => { if (!pop.current?.contains(e.relatedTarget as Node)) { commitText(); close() } }}
        />
      </span>
      {open && pos && createPortal(
        <div ref={pop} className="datepicker" role="dialog" aria-label={ariaLabel} style={{ left: pos.left, top: pos.top, bottom: pos.bottom, width: POP_W }} onKeyDown={onPopKey}
          // Tabbing out of the calendar closes it (clicks outside close it in the pointerdown handler).
          onBlur={(e) => { if (e.relatedTarget && !pop.current?.contains(e.relatedTarget) && e.relatedTarget !== input.current) close() }}>
          <div className="dp-head">
            <button type="button" className="icon-btn" aria-label={t('date.prevMonth')} onClick={() => go(addMonths(focus, -1))}><IconChevronLeft /></button>
            <span className="dp-month" aria-live="polite">{monthName}</span>
            <button type="button" className="icon-btn" aria-label={t('date.nextMonth')} onClick={() => go(addMonths(focus, 1))}><IconChevronRight /></button>
          </div>
          <div className="dp-grid" role="grid" aria-label={monthName} onKeyDown={onGridKey}>
            <div className="dp-week" role="row">
              {weekdays.map((w) => <span key={w} className="dp-wd" role="columnheader" aria-label={w}>{w}</span>)}
            </div>
            {[0, 1, 2, 3, 4, 5].map((w) => (
              <div key={w} className="dp-week" role="row">
                {days.slice(w * 7, w * 7 + 7).map((d) => (
                  <button
                    key={d}
                    type="button"
                    role="gridcell"
                    data-day={d}
                    tabIndex={d === focus ? 0 : -1}
                    disabled={!inRange(d, min, max)}
                    aria-selected={d === value}
                    aria-current={d === today ? 'date' : undefined}
                    aria-label={long.format(dateOf(d))}
                    className={`dp-day ${d.slice(0, 7) !== month.slice(0, 7) ? 'out' : ''} ${d === today ? 'today' : ''} ${d === value ? 'sel' : ''} ${typing && d === focus && d !== value ? 'hint' : ''}`}
                    onClick={() => choose(d)}
                  >
                    {Number(d.slice(8))}
                  </button>
                ))}
              </div>
            ))}
          </div>
          <div className="dp-foot">
            <button type="button" className="btn btn-sm btn-ghost" disabled={!inRange(today, min, max)} onClick={() => choose(today)}>{t('date.today')}</button>
            {clearable && value && <button type="button" className="btn btn-sm btn-ghost" onClick={() => choose('')}>{t('date.clear')}</button>}
          </div>
        </div>,
        document.body,
      )}
    </>
  )
}
