import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useQueryClient } from '@tanstack/react-query'
import { qk, type Lang } from '../../api'
import { useOpenIssue, useRun } from '../../hooks'
import { formatDate, relativeTime, useLang, useT, type TKey } from '../../i18n'
import { startOfDay } from '../../lib/dates'
import { newTabClickProps, openIssueInNewTab } from '../../lib/issueLink'
import { isMobileLayout } from '../../lib/viewport'
import { Avatar, IconInbox } from '../../components/ui'
import { markRead, useNotifications, useUnreadCount, type NotificationItem } from './api'
import { markdownPreview } from './preview'
import './notifications.css'

/** Page size and maximum of the "load more" list. */
const PAGE = 30
const MAX = 100

/** Kinds with their own sentence template; others use notif.kind.generic. */
const KNOWN_KINDS = ['assigned', 'status', 'comment', 'mention', 'gitlab_mr', 'customer_ticket']

const IconBell = () => (
  <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
    <path d="M4 6.5a4 4 0 018 0c0 3 1.2 4.3 1.8 5H2.2c.6-.7 1.8-2 1.8-5z" />
    <path d="M6.5 13.5a1.6 1.6 0 003 0" />
  </svg>
)

/** Bell with unread badge; opens a popover with the latest notifications. */
export default function NotificationBell({ variant = 'sidebar' }: { variant?: 'sidebar' | 'mobile' }) {
  const t = useT()
  const unread = useUnreadCount()
  const [open, setOpen] = useState(false)
  const btn = useRef<HTMLButtonElement>(null)

  return (
    <>
      <button
        ref={btn}
        className={`icon-btn notif-bell notif-bell-${variant} ${open ? 'on' : ''}`}
        aria-label={unread > 0 ? `${t('notif.open')} (${t('notif.unreadCount', { n: unread })})` : t('notif.open')}
        aria-haspopup="dialog"
        aria-expanded={open}
        title={t('notif.title')}
        onClick={() => setOpen((o) => !o)}
      >
        <IconBell />
        {unread > 0 && <span className="notif-badge">{unread > 99 ? '99+' : unread}</span>}
      </button>
      {open && <NotificationPopover anchor={btn.current} onClose={() => { setOpen(false); btn.current?.focus() }} />}
    </>
  )
}

function NotificationPopover({ anchor, onClose }: { anchor: HTMLElement | null; onClose: () => void }) {
  const t = useT()
  const lang = useLang()
  const qc = useQueryClient()
  const run = useRun()
  const openIssue = useOpenIssue()
  const [limit, setLimit] = useState(PAGE)
  const [unreadOnly, setUnreadOnly] = useState(false)
  const list = useNotifications(limit, unreadOnly)
  const pop = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState<React.CSSProperties>({ visibility: 'hidden' })

  // Position next to the bell (right of the sidebar on desktop, below the header on mobile).
  useLayoutEffect(() => {
    const place = () => {
      if (!anchor) return
      const r = anchor.getBoundingClientRect()
      const narrow = isMobileLayout()
      if (narrow) {
        setPos({ top: r.bottom + 6, left: 8, right: 8, maxHeight: window.innerHeight - r.bottom - 16 })
      } else {
        const left = Math.min(r.right + 10, window.innerWidth - 400)
        const top = Math.max(8, Math.min(r.top - 6, window.innerHeight - 420))
        setPos({ top, left, width: 380, maxHeight: window.innerHeight - top - 12 })
      }
    }
    place()
    window.addEventListener('resize', place)
    return () => window.removeEventListener('resize', place)
  }, [anchor])

  // Close on outside click and on Escape (capture phase, so the issue panel / dialogs don't also close).
  useEffect(() => {
    const onDown = (e: PointerEvent) => {
      const target = e.target as Node
      if (pop.current?.contains(target) || anchor?.contains(target)) return
      onClose()
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      e.stopPropagation()
      onClose()
    }
    // pointerdown, not mousedown: iOS only synthesises mouse events for taps on "clickable" targets.
    document.addEventListener('pointerdown', onDown)
    window.addEventListener('keydown', onKey, true)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      window.removeEventListener('keydown', onKey, true)
    }
  }, [anchor, onClose])

  useEffect(() => { pop.current?.focus() }, [])

  const refresh = () => qc.invalidateQueries({ queryKey: qk.notifications })

  const markAll = async () => {
    if ((await run(() => markRead({ all: true }))).ok) refresh()
  }

  const openItem = async (it: NotificationItem, newTab = false) => {
    const sameIssue = (list.data?.items ?? []).filter((x) => !x.read && x.issue_key === it.issue_key).map((x) => x.id)
    if (sameIssue.length) {
      markRead({ ids: sameIssue }).then(refresh).catch(() => {})
    }
    // a new tab leaves the list open, like a link opened in the background
    if (newTab) {
      openIssueInNewTab(it.issue_key)
      return
    }
    onClose()
    openIssue(it.issue_key)
  }

  const items = list.data?.items ?? []
  const unread = list.data?.unread ?? 0
  const startOfToday = startOfDay()
  const today = items.filter((i) => new Date(i.created_at) >= startOfToday)
  const earlier = items.filter((i) => new Date(i.created_at) < startOfToday)

  return createPortal(
    <div ref={pop} className="menu notif-pop" role="dialog" aria-label={t('notif.title')} tabIndex={-1} style={pos}>
      <div className="notif-head">
        <div className="notif-title">
          {t('notif.title')}
          {unread > 0 && <span className="notif-count">{unread}</span>}
        </div>
        <label className="notif-toggle">
          <input type="checkbox" checked={unreadOnly} onChange={(e) => { setUnreadOnly(e.target.checked); setLimit(PAGE) }} />
          {t('notif.unreadOnly')}
        </label>
        <button className="link-btn" disabled={unread === 0} onClick={markAll}>{t('notif.markAll')}</button>
      </div>

      <div className="notif-list">
        {list.isLoading && <div className="notif-empty"><span className="spinner" /></div>}
        {!list.isLoading && items.length === 0 && (
          <div className="notif-empty">
            <IconInbox size={30} />
            <strong>{unreadOnly ? t('notif.allRead') : t('notif.empty')}</strong>
            {!unreadOnly && <span>{t('notif.emptyHint')}</span>}
          </div>
        )}
        {today.length > 0 && <Group label={t('notif.today')} items={today} onOpen={openItem} lang={lang} />}
        {earlier.length > 0 && <Group label={t('notif.earlier')} items={earlier} onOpen={openItem} lang={lang} />}
        {list.data?.has_more && limit < MAX && (
          <button className="btn btn-ghost btn-sm notif-more" onClick={() => setLimit((l) => Math.min(l + PAGE, MAX))}>{t('notif.loadMore')}</button>
        )}
      </div>
    </div>,
    document.body,
  )
}

function Group({ label, items, onOpen, lang }: { label: string; items: NotificationItem[]; onOpen: (i: NotificationItem, newTab: boolean) => void; lang: Lang }) {
  return (
    <section className="notif-group">
      <div className="notif-group-label">{label}</div>
      {items.map((it) => <Row key={it.id} it={it} onOpen={(newTab) => onOpen(it, newTab)} lang={lang} />)}
    </section>
  )
}

function Row({ it, onOpen, lang }: { it: NotificationItem; onOpen: (newTab: boolean) => void; lang: Lang }) {
  const t = useT()
  const actor = it.actor_name || t('notif.someone')
  const known = KNOWN_KINDS.includes(it.kind)
  const template = t((known ? `notif.kind.${it.kind}` : 'notif.kind.generic') as TKey)
  const showQuote = it.detail && it.kind !== 'status'
  return (
    <button
      className={`notif-row ${it.read ? '' : 'unread'}`}
      {...newTabClickProps(onOpen)}
    >
      {it.actor_id ? <Avatar id={it.actor_id} name={actor} size={28} /> : <span className="notif-system">{actor.slice(0, 2).toUpperCase()}</span>}
      <span className="notif-body">
        <span className="notif-text">
          {fill(template, {
            actor: <strong key="a">{actor}</strong>,
            key: <span key="k" className="issue-key">{it.issue_key}</span>,
            detail: <span key="d" className="notif-detail-inline">{it.detail}</span>,
          })}
        </span>
        {showQuote && <span className="notif-quote">{markdownPreview(it.detail)}</span>}
        <span className="notif-meta">
          <span className="notif-issue">{it.issue_title}</span>
          <span title={formatDate(it.created_at, lang, true)}>{relativeTime(it.created_at, lang)}</span>
        </span>
      </span>
      {!it.read && <span className="notif-dot" aria-hidden />}
    </button>
  )
}

/** Replace {name} placeholders in a translated template with React nodes. */
export function fill(template: string, parts: Record<string, ReactNode>): ReactNode[] {
  return template.split(/(\{\w+\})/g).filter(Boolean).map((chunk, i) => {
    const m = /^\{(\w+)\}$/.exec(chunk)
    return m && m[1] in parts ? <span key={i}>{parts[m[1]]}</span> : <span key={i}>{chunk}</span>
  })
}
