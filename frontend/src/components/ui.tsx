import { useEffect, useRef, useState, type ReactNode } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import type { Member, Priority } from '../api'
import { useT } from '../i18n'

export const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

const avatarColors =['#2f6fde', '#0f9d8a', '#c2410c', '#7c3aed', '#be185d', '#15803d', '#b45309', '#0e7490', '#4f46e5', '#9f1239']

export function initials(name: string) {
  const parts = name.trim().split(/\s+/)
  return ((parts[0]?.[0] ?? '') + (parts.length > 1 ? parts[parts.length - 1][0] : '')).toUpperCase() || '?'
}

export function Avatar({ id, name, size = 24 }: { id?: number | null; name?: string; size?: number }) {
  if (!id || !name) {
    return (
      <span className="avatar avatar-empty" style={{ width: size, height: size }} aria-hidden>
        <svg viewBox="0 0 16 16" width={size * 0.6} height={size * 0.6}><circle cx="8" cy="5.5" r="3" fill="currentColor" /><path d="M2.5 14c.6-3 2.9-4.5 5.5-4.5s4.9 1.5 5.5 4.5" fill="currentColor" /></svg>
      </span>
    )
  }
  return (
    <span className="avatar" title={name} style={{ width: size, height: size, fontSize: size * 0.42, background: avatarColors[id % avatarColors.length] }}>
      {initials(name)}
    </span>
  )
}

export function memberName(members: Member[], id: number | null | undefined) {
  if (!id) return ''
  return members.find((m) => m.user_id === id)?.name ?? ''
}

const prioColor: Record<Priority, string> = {
  highest: 'var(--prio-highest)',
  high: 'var(--prio-high)',
  medium: 'var(--prio-medium)',
  low: 'var(--prio-low)',
  lowest: 'var(--prio-lowest)',
}

export function PriorityIcon({ p, withLabel = false }: { p: Priority; withLabel?: boolean }) {
  const t = useT()
  const c = prioColor[p]
  let path: ReactNode
  switch (p) {
    case 'highest':
      path = <><path d="M3 9l5-4 5 4" /><path d="M3 13l5-4 5 4" /></>
      break
    case 'high':
      path = <path d="M3 11l5-5 5 5" />
      break
    case 'medium':
      path = <><path d="M3 6.5h10" /><path d="M3 10.5h10" /></>
      break
    case 'low':
      path = <path d="M3 5l5 5 5-5" />
      break
    case 'lowest':
      path = <><path d="M3 3l5 4 5-4" /><path d="M3 7.5l5 4 5-4" /></>
      break
  }
  return (
    <span className="prio" title={t(`prio.${p}`)}>
      <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke={c} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">{path}</svg>
      {withLabel && <span>{t(`prio.${p}`)}</span>}
    </span>
  )
}

/**
 * True while the user is typing: focus is in a text input, textarea, select,
 * contenteditable or ARIA text widget, or an IME composition is in progress.
 * Global keyboard shortcuts must never fire in that state.
 */
export function isTypingEvent(e: KeyboardEvent): boolean {
  if (e.isComposing || e.keyCode === 229) return true
  const el = (e.target instanceof HTMLElement ? e.target : null) ?? (document.activeElement as HTMLElement | null)
  return isEditableElement(el)
}

export function isEditableElement(el: Element | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  if (el.isContentEditable) return true
  if (el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) return true
  if (el instanceof HTMLInputElement) {
    return !['checkbox', 'radio', 'button', 'submit', 'reset', 'range', 'color', 'file', 'image'].includes(el.type)
  }
  const role = el.getAttribute('role')
  return role === 'textbox' || role === 'combobox' || role === 'searchbox' || role === 'spinbutton'
}

/**
 * Escape inside a text field only leaves the field (blur); a second Escape closes.
 * Prevents losing typed text by accident.
 */
export function escapeLeavesField(e: KeyboardEvent): boolean {
  if (e.key !== 'Escape' || !isTypingEvent(e)) return false
  ;(document.activeElement as HTMLElement | null)?.blur()
  return true
}

export function Modal({ title, onClose, children, width = 520 }: { title: ReactNode; onClose: () => void; children: ReactNode; width?: number }) {
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      // A picker/menu inside the modal handles its own Escape first.
      if (document.querySelector('.menu')) return
      if (escapeLeavesField(e)) return
      onClose()
    }
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [onClose])
  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal" style={{ width }} role="dialog" aria-modal>
        <div className="modal-head">
          <h2>{title}</h2>
          <button className="icon-btn" onClick={onClose} aria-label="close"><IconX /></button>
        </div>
        <div className="modal-body">{children}</div>
      </div>
    </div>
  )
}

export function Field({ label, hint, children }: { label: ReactNode; hint?: ReactNode; children: ReactNode }) {
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </label>
  )
}

export function ErrorNote({ error }: { error: string | null | undefined }) {
  if (!error) return null
  return <div className="error-note" role="alert">{error}</div>
}

// Minimal hast shape for the plugin below (avoids a dependency on @types/hast).
type HastNode = { type: string; tagName?: string; properties?: Record<string, unknown>; children?: HastNode[] }

/** Numbers GFM task checkboxes in document order (data-task-index), StrictMode-safe. */
function rehypeTaskIndex() {
  return (tree: HastNode) => {
    let i = 0
    const walk = (n: HastNode) => {
      if (n.type === 'element' && n.tagName === 'input' && n.properties?.type === 'checkbox') {
        n.properties.dataTaskIndex = i++
      }
      n.children?.forEach(walk)
    }
    walk(tree)
  }
}

/** Only our own attachment URLs are rendered as images (the CSP blocks everything else anyway). */
export function isAttachmentImage(src: string) {
  return /^\/api\/attachments\/\d+(\?inline=1)?$/.test(src)
}

/**
 * Renders user Markdown safely (no raw HTML, safe URL protocols via react-markdown's default
 * urlTransform). With `onToggleTask`, GFM checkboxes are clickable; the callback receives the
 * index in document order (matching findTasks in features/editor/markdown.ts).
 */
export function Markdown({ text, onToggleTask }: { text: string; onToggleTask?: (index: number, checked: boolean) => void }) {
  const t = useT()
  return (
    <div className="md">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeTaskIndex]}
        components={{
          a: ({ href, children }) => <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>,
          img: ({ src, alt }) => {
            const s = typeof src === 'string' ? src : ''
            if (!s) return <span className="md-img-pending">{alt}</span>
            if (!isAttachmentImage(s)) {
              return <a href={s} target="_blank" rel="noopener noreferrer" className="md-img-external" title={t('editor.externalImage')}>{alt || s}</a>
            }
            return (
              <a href={s} target="_blank" rel="noopener noreferrer" className="md-img-link" title={t('editor.openImage')} onClick={(e) => e.stopPropagation()}>
                <img src={s} alt={alt ?? ''} loading="lazy" className="md-img" />
              </a>
            )
          },
          input: ({ type, checked, node }) => {
            if (type !== 'checkbox') return null
            const idx = Number((node?.properties as Record<string, unknown> | undefined)?.dataTaskIndex)
            const enabled = !!onToggleTask && Number.isFinite(idx)
            return (
              <input
                type="checkbox"
                className="md-task"
                checked={!!checked}
                disabled={!enabled}
                aria-label={t('editor.toggleTask')}
                onClick={(e) => e.stopPropagation()}
                onChange={(e) => { if (enabled) onToggleTask!(idx, e.target.checked) }}
              />
            )
          },
        }}
      >
        {highlightMentions(text)}
      </ReactMarkdown>
    </div>
  )
}

/** Render @username bold — but never inside fenced code blocks or inline code spans. */
export function highlightMentions(text: string) {
  return text
    .split(/(```[\s\S]*?(?:```|$)|`[^`\n]*`)/g)
    .map((part, i) => (i % 2 === 1 ? part : part.replace(/(^|[^\w@`*])@([a-zA-Z0-9_.-]{2,32})/g, (_m, pre, name) => `${pre}**@${name}**`)))
    .join('')
}

/** "5 SP" / "8 h"; trims trailing zeros of fractional estimates. */
export function formatEstimate(v: number | null | undefined, mode: 'points' | 'hours' | 'none'): string {
  if (v === null || v === undefined || mode === 'none') return ''
  const n = Math.round(v * 10) / 10
  return `${n.toLocaleString(undefined, { maximumFractionDigits: 1 })} ${mode === 'hours' ? 'h' : 'SP'}`
}

export const fmtNum = (n: number) => (Math.round(n * 10) / 10).toLocaleString(undefined, { maximumFractionDigits: 1 })

export function sumEstimates(issues: { estimate: number | null }[]): number {
  return issues.reduce((acc, i) => acc + (i.estimate ?? 0), 0)
}

export function Spinner() {
  return <div className="spinner" aria-label="loading" />
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="empty">{children}</div>
}

/** Friendly empty state with icon, short explanation and an optional action. */
export function EmptyState({ icon, title, hint, action }: { icon?: ReactNode; title: ReactNode; hint?: ReactNode; action?: ReactNode }) {
  return (
    <div className="empty-state">
      {icon && <div className="empty-icon">{icon}</div>}
      <div className="empty-title">{title}</div>
      {hint && <div className="empty-hint">{hint}</div>}
      {action && <div className="empty-action">{action}</div>}
    </div>
  )
}

export function Skeleton({ w = '100%', h = 12, r = 6 }: { w?: number | string; h?: number; r?: number }) {
  return <span className="skel" style={{ width: w, height: h, borderRadius: r }} />
}

export function BoardSkeleton() {
  return (
    <div className="page page-board" aria-busy>
      <div className="page-head"><div className="stack-sm"><Skeleton w={90} h={10} /><Skeleton w={180} h={20} /></div></div>
      <div className="board">
        {[4, 2, 3, 1].map((n, c) => (
          <section key={c} className="column">
            <div className="column-head"><Skeleton w={100} h={12} /></div>
            <div className="column-body">
              {Array.from({ length: n }).map((_, i) => (
                <div key={i} className="card card-skel"><Skeleton w="85%" h={12} /><Skeleton w="55%" h={12} /><div className="row-gap"><Skeleton w={40} h={10} /><span style={{ flex: 1 }} /><Skeleton w={22} h={22} r={11} /></div></div>
              ))}
            </div>
          </section>
        ))}
      </div>
    </div>
  )
}

export function ListSkeleton() {
  return (
    <div className="page" aria-busy>
      <div className="page-head"><div className="stack-sm"><Skeleton w={90} h={10} /><Skeleton w={160} h={20} /></div></div>
      <div className="bl-section">
        {Array.from({ length: 6 }).map((_, i) => (
          <div key={i} className="bl-row"><Skeleton w={16} h={16} r={4} /><Skeleton w={44} h={10} /><Skeleton w={`${40 + ((i * 17) % 40)}%`} h={12} /></div>
        ))}
      </div>
    </div>
  )
}

export type LaneTone = 'todo' | 'active' | 'done'

/** First lane = to do, done-lanes = done, everything in between = in progress. */
export function laneTone(lane: { id: number; is_done: boolean; position: number }, lanes: { id: number; is_done: boolean; position: number }[]): LaneTone {
  if (lane.is_done) return 'done'
  const first = [...lanes].sort((a, b) => a.position - b.position || a.id - b.id)[0]
  return first && first.id === lane.id ? 'todo' : 'active'
}

export function StatusDot({ tone }: { tone: LaneTone }) {
  if (tone === 'done') {
    return (
      <span className={`status-dot tone-${tone}`} aria-hidden>
        <svg viewBox="0 0 14 14" width="14" height="14"><circle cx="7" cy="7" r="6" fill="currentColor" /><path d="M4.2 7.2l1.9 1.9 3.7-4" fill="none" stroke="var(--bg-elev)" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" /></svg>
      </span>
    )
  }
  return (
    <span className={`status-dot tone-${tone}`} aria-hidden>
      <svg viewBox="0 0 14 14" width="14" height="14">
        <circle cx="7" cy="7" r="5.6" fill="none" stroke="currentColor" strokeWidth="1.6" strokeDasharray={tone === 'todo' ? '2.2 1.6' : undefined} />
        {tone === 'active' && <path d="M7 3.2 A3.8 3.8 0 0 1 7 10.8 Z" fill="currentColor" />}
      </svg>
    </span>
  )
}

/** Tiny global toast. */
let pushToast: ((msg: string, kind?: 'ok' | 'err') => void) | null = null
export const toast = (msg: string, kind: 'ok' | 'err' = 'ok') => pushToast?.(msg, kind)

export function Toaster() {
  const [items, setItems] = useState<{ id: number; msg: string; kind: 'ok' | 'err' }[]>([])
  const idRef = useRef(0)
  useEffect(() => {
    pushToast = (msg, kind = 'ok') => {
      const id = ++idRef.current
      setItems((x) => [...x, { id, msg, kind }])
      setTimeout(() => setItems((x) => x.filter((i) => i.id !== id)), kind === 'err' ? 6000 : 2500)
    }
    return () => { pushToast = null }
  }, [])
  return (
    <div className="toaster">
      {items.map((i) => <div key={i.id} className={`toast toast-${i.kind}`}>{i.msg}</div>)}
    </div>
  )
}

export function formatSize(n: number) {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

// ---- icons (inline, stroke-based) ----
const I = ({ children, size = 16 }: { children: ReactNode; size?: number }) => (
  <svg viewBox="0 0 16 16" width={size} height={size} fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden>{children}</svg>
)
export const IconX = () => <I><path d="M4 4l8 8M12 4l-8 8" /></I>
export const IconPlus = () => <I><path d="M8 3v10M3 8h10" /></I>
export const IconBoard = () => <I><rect x="2" y="2.5" width="3.5" height="11" rx="1" /><rect x="6.75" y="2.5" width="3.5" height="7.5" rx="1" /><rect x="11.5" y="2.5" width="2.5" height="5" rx="1" /></I>
export const IconList = () => <I><path d="M5.5 4h8M5.5 8h8M5.5 12h8" /><circle cx="2.75" cy="4" r=".6" fill="currentColor" /><circle cx="2.75" cy="8" r=".6" fill="currentColor" /><circle cx="2.75" cy="12" r=".6" fill="currentColor" /></I>
export const IconGear = () => <I><circle cx="8" cy="8" r="2.2" /><path d="M8 1.5v1.8M8 12.7v1.8M14.5 8h-1.8M3.3 8H1.5M12.6 3.4l-1.3 1.3M4.7 11.3l-1.3 1.3M12.6 12.6l-1.3-1.3M4.7 4.7L3.4 3.4" /></I>
export const IconShield = () => <I><path d="M8 1.8l5 2v4c0 3.2-2.2 5.3-5 6.4-2.8-1.1-5-3.2-5-6.4v-4z" /></I>
export const IconUser = () => <I><circle cx="8" cy="5.5" r="2.7" /><path d="M2.8 14c.6-2.8 2.7-4.3 5.2-4.3s4.6 1.5 5.2 4.3" /></I>
export const IconLogout = () => <I><path d="M6 2.5H3.5v11H6M10 5l3 3-3 3M13 8H6" /></I>
export const IconComment = () => <I size={14}><path d="M2.5 3.5h11v7h-6l-3 2.5v-2.5h-2z" /></I>
export const IconClip = () => <I size={14}><path d="M10.5 5L6 9.5a1.4 1.4 0 002 2L13 6.5a2.8 2.8 0 00-4-4L4 7.5a4.2 4.2 0 006 6l4-4" /></I>
export const IconSub = () => <I size={14}><path d="M4 2.5v7.5h7M8.5 7.5L11 10l-2.5 2.5" /></I>
export const IconChevron = () => <I size={14}><path d="M4 6l4 4 4-4" /></I>
export const IconEye = () => <I><path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8 12.1 12.5 8 12.5 1.5 8 1.5 8z" /><circle cx="8" cy="8" r="2" /></I>
export const IconLink = () => <I><path d="M6.5 9.5l3-3M7 4.5l1-1a2.8 2.8 0 014 4l-1 1M9 11.5l-1 1a2.8 2.8 0 01-4-4l1-1" /></I>
export const IconTrash = () => <I><path d="M2.5 4.5h11M6 4.5V3h4v1.5M4 4.5l.7 9h6.6l.7-9" /></I>
export const IconSearch = () => <I><circle cx="7" cy="7" r="4.5" /><path d="M10.5 10.5l3 3" /></I>
export const IconGrip = () => <I><circle cx="6" cy="4" r=".8" fill="currentColor" /><circle cx="10" cy="4" r=".8" fill="currentColor" /><circle cx="6" cy="8" r=".8" fill="currentColor" /><circle cx="10" cy="8" r=".8" fill="currentColor" /><circle cx="6" cy="12" r=".8" fill="currentColor" /><circle cx="10" cy="12" r=".8" fill="currentColor" /></I>
export const IconDots = () => <I><circle cx="3.5" cy="8" r=".9" fill="currentColor" /><circle cx="8" cy="8" r=".9" fill="currentColor" /><circle cx="12.5" cy="8" r=".9" fill="currentColor" /></I>
export const IconFile = () => <I><path d="M4 1.5h5l3 3v10H4z" /><path d="M9 1.5v3h3" /></I>
export const IconMenu = () => <I><path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" /></I>
export const IconKeyboard = () => <I><rect x="1.5" y="4" width="13" height="8.5" rx="1.5" /><path d="M4 7h.01M6.5 7h.01M9 7h.01M11.5 7h.01M5 10h6" /></I>
export const IconCalendar = () => <I size={14}><rect x="2" y="3" width="12" height="11" rx="1.5" /><path d="M2 6.5h12M5.5 1.5v3M10.5 1.5v3" /></I>
export const IconInbox = ({ size = 28 }: { size?: number }) => <I size={size}><path d="M2 9.5l1.8-6h8.4l1.8 6v4H2z" /><path d="M2 9.5h3.5l1 1.5h3l1-1.5H14" /></I>
export const IconTarget = () => <I size={14}><circle cx="8" cy="8" r="6" /><circle cx="8" cy="8" r="2.5" /></I>
export const IconChevronDown = () => <I size={12}><path d="M4 6l4 4 4-4" /></I>
export const IconTag = () => <I size={13}><path d="M2 2.5h5.5L14 9l-5 5-6.5-6.5z" /><circle cx="5.2" cy="5.7" r=".9" fill="currentColor" /></I>
export const IconKey = () => <I><circle cx="5" cy="11" r="3" /><path d="M7.2 8.8L13.5 2.5M11 5l1.8 1.8M9.5 6.5l1.3 1.3" /></I>
export const IconCopy = () => <I size={14}><rect x="5" y="5" width="9" height="9" rx="1.5" /><path d="M11 5V3.5A1.5 1.5 0 009.5 2h-6A1.5 1.5 0 002 3.5v6A1.5 1.5 0 003.5 11H5" /></I>
export const IconGauge = () => <I size={13}><path d="M2.5 11a5.5 5.5 0 1111 0" /><path d="M8 11l2.5-3.5" /></I>
export const IconFilter = () => <I size={14}><path d="M2 3.5h12l-4.5 5.2v4.3l-3-1.5V8.7z" /></I>
