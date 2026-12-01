// Reusable building blocks for settings pages (Admin, project settings).
//
//   <PageTabs>          tab bar bound to ?tab=… (useTabParam)
//   <SettingsSection>   card with title, description and optional header actions
//   <SettingsRow>       label + help text on the left, control on the right (stacks on mobile)
//   <SaveBar>           sticky "unsaved changes" bar with discard / save
//   <SecretInput>       write-only secret field: "gesetzt • ändern" pattern
//   useSettingsForm()   draft state + dirty tracking for a section
import { useEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { useSearchParams } from 'react-router'
import { useT } from '../i18n'
import { IconKey } from './ui'

// ---------- tabs ----------

export interface TabDef<T extends string> {
  id: T
  label: ReactNode
  icon?: ReactNode
  hidden?: boolean
}

/** Current tab from ?tab=…, falling back to the first visible tab. */
export function useTabParam<T extends string>(tabs: TabDef<T>[]): [T, (t: T) => void] {
  const [params, setParams] = useSearchParams()
  const visible = tabs.filter((t) => !t.hidden)
  const raw = params.get('tab') as T | null
  const current = visible.find((t) => t.id === raw)?.id ?? visible[0]?.id
  const set = (t: T) => {
    const next = new URLSearchParams(params)
    if (t === visible[0]?.id) next.delete('tab')
    else next.set('tab', t)
    setParams(next, { replace: true })
  }
  return [current, set]
}

export function PageTabs<T extends string>({ tabs, current, onChange }: { tabs: TabDef<T>[]; current: T; onChange: (t: T) => void }) {
  const bar = useRef<HTMLDivElement>(null)
  // On narrow screens the tab bar scrolls sideways: keep the active tab visible (also after ?tab=…).
  // Only the bar scrolls — scrollIntoView would also move the page.
  useEffect(() => {
    const el = bar.current
    const on = el?.querySelector<HTMLElement>('[aria-selected="true"]')
    if (!el || !on || el.scrollWidth <= el.clientWidth) return
    if (on.offsetLeft < el.scrollLeft || on.offsetLeft + on.offsetWidth > el.scrollLeft + el.clientWidth) {
      el.scrollLeft = Math.max(0, on.offsetLeft - 16)
    }
  }, [current])
  // Tabs cut off at an edge fade out there, so a phone shows that the bar scrolls.
  const [more, setMore] = useState({ l: false, r: false })
  useEffect(() => {
    const el = bar.current
    if (!el) return
    const update = () => {
      const l = el.scrollLeft > 1
      const r = el.scrollLeft + el.clientWidth < el.scrollWidth - 1
      setMore((m) => (m.l === l && m.r === r ? m : { l, r }))
    }
    update()
    el.addEventListener('scroll', update, { passive: true })
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(update) : null
    ro?.observe(el)
    return () => { el.removeEventListener('scroll', update); ro?.disconnect() }
  }, [])
  const visible = tabs.filter((t) => !t.hidden)
  // ARIA tabs: one tab stop; the arrow keys (and Home/End) move between tabs and open them.
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const i = visible.findIndex((t) => t.id === current)
    const next = e.key === 'ArrowRight' ? i + 1 : e.key === 'ArrowLeft' ? i - 1 : e.key === 'Home' ? 0 : e.key === 'End' ? visible.length - 1 : null
    if (next === null || !visible.length) return
    e.preventDefault()
    const to = visible[(next + visible.length) % visible.length]!
    onChange(to.id)
    bar.current?.querySelector<HTMLElement>(`[data-tab="${to.id}"]`)?.focus()
  }
  return (
    <div ref={bar} className={`tabs tabs-page ${more.l ? 'more-l' : ''} ${more.r ? 'more-r' : ''}`} role="tablist" onKeyDown={onKeyDown}>
      {visible.map((t) => (
        <button key={t.id} type="button" role="tab" data-tab={t.id} aria-selected={current === t.id} tabIndex={current === t.id ? 0 : -1} className={current === t.id ? 'on' : ''} onClick={() => onChange(t.id)}>
          {t.icon}
          {t.label}
        </button>
      ))}
    </div>
  )
}

// ---------- layout ----------

export function SettingsSection({ title, description, actions, children, danger, id }: {
  title: ReactNode
  description?: ReactNode
  actions?: ReactNode
  children?: ReactNode
  danger?: boolean
  id?: string
}) {
  return (
    <section className={`card-section settings-section ${danger ? 'danger-zone' : ''}`} id={id}>
      <div className="settings-head">
        <div className="settings-head-text">
          <h2>{title}</h2>
          {description && <p className="section-desc">{description}</p>}
        </div>
        {actions && <div className="settings-head-actions">{actions}</div>}
      </div>
      {children}
    </section>
  )
}

export function SettingsRow({ label, hint, children, htmlFor, align = 'center' }: {
  label: ReactNode
  hint?: ReactNode
  children: ReactNode
  htmlFor?: string
  align?: 'center' | 'start'
}) {
  return (
    <div className={`settings-row ${align === 'start' ? 'align-start' : ''}`}>
      <div className="settings-row-label">
        <label htmlFor={htmlFor}>{label}</label>
        {hint && <p className="field-hint">{hint}</p>}
      </div>
      <div className="settings-row-control">{children}</div>
    </div>
  )
}

// ---------- form state ----------

/** Draft copy of `initial` with dirty tracking; resets when `initial` changes (e.g. after save). */
export function useSettingsForm<T extends Record<string, unknown>>(initial: T) {
  const key = JSON.stringify(initial)
  const [draft, setDraft] = useState<T>(initial)
  useEffect(() => setDraft(initial), [key])
  const dirty = useMemo(() => JSON.stringify(draft) !== key, [draft, key])
  const set = <K extends keyof T>(k: K, v: T[K]) => setDraft((d) => ({ ...d, [k]: v }))
  return { draft, set, setDraft, dirty, reset: () => setDraft(initial) }
}

export function SaveBar({ dirty, saving, onSave, onDiscard, message }: {
  dirty: boolean
  saving?: boolean
  onSave: () => void
  onDiscard: () => void
  message?: ReactNode
}) {
  const t = useT()
  if (!dirty) return null
  return (
    <div className="save-bar" role="region" aria-label={t('settingsui.unsaved')}>
      <span className="save-bar-msg"><span className="save-dot" />{message ?? t('settingsui.unsaved')}</span>
      <button type="button" className="btn btn-sm btn-ghost" onClick={onDiscard} disabled={saving}>{t('settingsui.discard')}</button>
      <button type="button" className="btn btn-sm btn-primary" onClick={onSave} disabled={saving}>{t('app.save')}</button>
    </div>
  )
}

// ---------- secrets ----------

/**
 * Write-only secret: the stored value is never shown. While a secret is set the
 * field reads "Gesetzt • Ändern"; clicking "Ändern" reveals an empty input.
 * `value` is the new secret ('' = keep the stored one).
 */
export function SecretInput({ isSet, hint, value, onChange, placeholder, id, onClear }: {
  isSet: boolean
  hint?: string
  value: string
  onChange: (v: string) => void
  placeholder?: string
  id?: string
  onClear?: () => void
}) {
  const t = useT()
  const [editing, setEditing] = useState(!isSet)
  useEffect(() => { if (!isSet) setEditing(true) }, [isSet])
  if (!editing) {
    return (
      <div className="secret-set">
        <span className="secret-state"><IconKey /> {t('settingsui.secretSet')}{hint ? <span className="mono muted"> · {hint}</span> : null}</span>
        <button type="button" className="btn btn-sm" onClick={() => setEditing(true)}>{t('settingsui.change')}</button>
        {onClear && <button type="button" className="btn btn-sm btn-ghost" onClick={onClear}>{t('app.remove')}</button>}
      </div>
    )
  }
  return (
    <div className="secret-edit">
      <input
        id={id}
        className="input mono"
        type="password"
        autoComplete="new-password"
        value={value}
        placeholder={placeholder ?? (isSet ? t('settingsui.secretKeep') : '')}
        onChange={(e) => onChange(e.target.value)}
      />
      {isSet && (
        <button type="button" className="btn btn-sm btn-ghost" onClick={() => { onChange(''); setEditing(false) }}>{t('app.cancel')}</button>
      )}
    </div>
  )
}
