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
  /** the picked day, or '' when the date was removed */
  onChange: (value: string) => void
  ariaLabel: string
  min?: string | null
  max?: string | null
  disabled?: boolean
  /** offer "Remove" (default: true) */
  clearable?: boolean
  /** text of the trigger without a date (default: "Pick a date") */
  placeholder?: string
  /** trigger look, like Picker's: 'as-input' (default), 'as-input as-input-sm', 'pill' … */
  className?: string
  icon?: ReactNode
}

/**
 * Date field: a button showing the date that opens a calendar (month grid, Monday first) with a field
 * to type a date (31.1.2027, 31/01/2027, 2027-01-31), "Today" and "Remove". Keyboard: arrows move by
 * day/week, Page Up/Down by month (with Shift: year), Home/End to the week's ends, Enter picks,
 * Escape closes. Days outside min/max can't be picked.
 */
export function DatePicker({ value, onChange, ariaLabel, min, max, disabled, clearable = true, placeholder, className = 'as-input', icon }: Props) {
  const t = useT()
  const lang = useLang()
  const locale = lang === 'de' ? 'de-DE' : 'en-GB'
  const [open, setOpen] = useState(false)
  const [focus, setFocus] = useState('') // the day with keyboard focus
  const [typed, setTyped] = useState('')
  const [typedBad, setTypedBad] = useState(false)
  const [pos, setPos] = useState<{ left: number; top?: number; bottom?: number } | null>(null)
  const btn = useRef<HTMLButtonElement>(null)
  const pop = useRef<HTMLDivElement>(null)
  const moveFocus = useRef(false) // focus the day button after keyboard navigation
  const today = isoOf(new Date())

  const place = () => {
    const r = btn.current?.getBoundingClientRect()
    if (!r) return false
    const vw = window.innerWidth
    const vh = window.innerHeight
    if (r.bottom < 0 || r.top > vh) return false
    const left = Math.max(8, Math.min(r.left, vw - POP_W - 8))
    const below = vh - r.bottom
    setPos(below >= 380 || below >= r.top ? { left, top: r.bottom + 6 } : { left, bottom: vh - r.top + 6 })
    return true
  }

  const openPop = () => {
    if (disabled) return
    const start = value || (inRange(today, min, max) ? today : (min ?? max ?? today))
    setFocus(start)
    setTyped(value ? formatDate(value, lang) : '')
    setTypedBad(false)
    place()
    moveFocus.current = true
    setOpen(true)
  }
  const close = (focusTrigger = true) => {
    setOpen(false)
    if (focusTrigger) btn.current?.focus()
  }
  const choose = (iso: string) => {
    if (iso && !inRange(iso, min, max)) return
    close()
    if (iso !== value) onChange(iso)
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
      if (pop.current?.contains(target) || btn.current?.contains(target)) return
      close(false)
    }
    const onScroll = (e: Event) => {
      if (e.target instanceof Node && pop.current?.contains(e.target)) return
      if (!place()) close(false)
    }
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
    } else if (/^\d$/.test(e.key)) {
      // typing a date: continue in the text field (the key lands there)
      pop.current?.querySelector<HTMLInputElement>('.dp-type')?.focus()
    }
  }
  const onPopKey = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault() // the dialog around stays open
      e.stopPropagation()
      close()
    }
  }
  const submitTyped = () => {
    const iso = parseTypedDate(typed)
    if (!iso || !inRange(iso, min, max)) return setTypedBad(true)
    choose(iso)
  }

  const days = useMemo(() => (focus ? monthGrid(focus) : []), [focus])
  const month = focus ? monthStart(focus) : ''
  const weekdays = useMemo(() => {
    const f = new Intl.DateTimeFormat(locale, { weekday: 'short' })
    return Array.from({ length: 7 }, (_, i) => f.format(dateOf(addDays('2024-01-01', i)))) // 1 Jan 2024: a Monday
  }, [locale])
  const long = new Intl.DateTimeFormat(locale, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })

  return (
    <>
      <button
        ref={btn}
        type="button"
        className={`picker-trigger date-trigger ${open ? 'open' : ''} ${className}`}
        disabled={disabled}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={value ? `${ariaLabel}: ${formatDate(value, lang)}` : ariaLabel}
        title={ariaLabel}
        onClick={() => (open ? close() : openPop())}
        onKeyDown={(e) => { if (e.key === 'ArrowDown' && !open) { e.preventDefault(); openPop() } }}
      >
        {icon ?? <IconCalendar />}
        <span className={`label ${value ? '' : 'muted'}`}>{value ? formatDate(value, lang) : (placeholder ?? t('date.pick'))}</span>
      </button>
      {open && pos && createPortal(
        <div ref={pop} className="datepicker" role="dialog" aria-label={ariaLabel} style={{ left: pos.left, top: pos.top, bottom: pos.bottom, width: POP_W }} onKeyDown={onPopKey}
          // Tabbing out of the calendar closes it (clicks outside close it in the pointerdown handler).
          onBlur={(e) => { if (e.relatedTarget && !pop.current?.contains(e.relatedTarget)) close(false) }}>
          <input
            className={`input input-sm dp-type ${typedBad ? 'invalid' : ''}`}
            value={typed}
            placeholder={t('date.typeHint')}
            aria-label={t('date.type')}
            aria-invalid={typedBad || undefined}
            inputMode={isCoarsePointer() ? 'numeric' : undefined}
            onChange={(e) => { setTyped(e.target.value); setTypedBad(false) }}
            onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); submitTyped() } }}
          />
          <div className="dp-head">
            <button type="button" className="icon-btn" aria-label={t('date.prevMonth')} onClick={() => go(addMonths(focus, -1))}><IconChevronLeft /></button>
            <span className="dp-month" aria-live="polite">{new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric' }).format(dateOf(month))}</span>
            <button type="button" className="icon-btn" aria-label={t('date.nextMonth')} onClick={() => go(addMonths(focus, 1))}><IconChevronRight /></button>
          </div>
          <div className="dp-grid" role="grid" aria-label={new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric' }).format(dateOf(month))} onKeyDown={onGridKey}>
            <div className="dp-week" role="row">
              {weekdays.map((w) => <span key={w} className="dp-wd" role="columnheader" aria-label={w}>{w}</span>)}
            </div>
            {[0, 1, 2, 3, 4, 5].map((w) => (
              <div key={w} className="dp-week" role="row">
                {days.slice(w * 7, w * 7 + 7).map((d) => {
                  const off = !inRange(d, min, max)
                  return (
                    <button
                      key={d}
                      type="button"
                      role="gridcell"
                      data-day={d}
                      tabIndex={d === focus ? 0 : -1}
                      disabled={off}
                      aria-selected={d === value}
                      aria-current={d === today ? 'date' : undefined}
                      aria-label={long.format(dateOf(d))}
                      className={`dp-day ${d.slice(0, 7) !== month.slice(0, 7) ? 'out' : ''} ${d === today ? 'today' : ''} ${d === value ? 'sel' : ''}`}
                      onClick={() => choose(d)}
                    >
                      {Number(d.slice(8))}
                    </button>
                  )
                })}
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
