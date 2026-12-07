import type { ReactNode } from 'react'
import { Markdown, PortalMarkdown } from '../../components/markdown/Markdown'
import { Avatar, PriorityIcon } from '../../components/ui'
import { formatDate, relativeTime, useLang, useT } from '../../i18n'
import { formatSize } from '../../lib/format'
import { openViewer, viewerKind } from '../attachments/viewer'
import { portalFileURL, type PortalFile, type Ticket, type TicketSummary } from './api'

/** A stable number for a name: the portal has no user ids, but one person keeps one avatar colour. */
const nameId = (name: string) => [...name].reduce((h, c) => (h * 31 + c.charCodeAt(0)) % 100003, 7) + 1

/** Status of a ticket as the customer sees it: the lane's name, or "Waiting for your reply". */
export function TicketStatus({ t: tk }: { t: TicketSummary }) {
  const t = useT()
  const tone = tk.done ? 'done' : tk.waiting ? 'waiting' : 'active'
  return <span className={`pt-status pt-status-${tone}`}>{tk.waiting ? t('portal.waiting') : tk.status}</span>
}

/**
 * A ticket with what the customer may see: description, replies, files. In the portal (`mode`
 * 'portal') files come from the portal's download; the team's preview uses the team's.
 * `actions` go next to the title, `composer` below the conversation.
 */
export function TicketView({ ticket, actions, composer, mode = 'portal' }: {
  ticket: Ticket
  actions?: ReactNode
  composer?: ReactNode
  mode?: 'portal' | 'preview'
}) {
  const t = useT()
  const lang = useLang()
  return (
    <PortalMarkdown.Provider value={mode}>
      <article className="pt-ticket">
        <header className="pt-ticket-head">
          <div className="pt-ticket-meta">
            <span className="mono muted">{ticket.key}</span>
            <TicketStatus t={ticket} />
            <span className="pt-prio"><PriorityIcon p={ticket.priority} /> {t(`prio.${ticket.priority}`)}</span>
          </div>
          <div className="pt-ticket-title">
            <h1>{ticket.title}</h1>
            {actions && <div className="pt-ticket-actions">{actions}</div>}
          </div>
          <div className="muted small">
            {t('portal.openedBy', { name: ticket.reporter || '—', date: formatDate(ticket.created_at, lang, true) })}
            {ticket.project_name && <> · {ticket.project_name}</>}
          </div>
        </header>
        {ticket.description.trim() && (
          <section className="pt-desc">
            <Markdown text={ticket.description} />
          </section>
        )}
        {ticket.files.length > 0 && <FileList files={ticket.files} mode={mode} />}
        <section className="pt-thread" aria-label={t('portal.conversation')}>
          <h2>{t('portal.conversation')}</h2>
          {ticket.replies.length === 0 && <p className="muted">{t('portal.noReplies')}</p>}
          <ol>
            {ticket.replies.map((r) => (
              <li key={r.id} className={`pt-reply ${r.from_team ? 'pt-from-team' : 'pt-from-customer'}`}>
                <div className="pt-reply-head">
                  <Avatar id={nameId(r.author)} name={r.author || '?'} size={26} />
                  <strong>{r.author}</strong>
                  {r.from_team && <span className="pt-team-badge">{t('portal.team')}</span>}
                  <span className="muted small" title={formatDate(r.created_at, lang, true)}>{relativeTime(r.created_at, lang)}</span>
                  {r.edited && <span className="muted small">· {t('portal.edited')}</span>}
                </div>
                <div className="pt-reply-body"><Markdown text={r.body} /></div>
              </li>
            ))}
          </ol>
          {composer}
        </section>
      </article>
    </PortalMarkdown.Provider>
  )
}

function FileList({ files, mode }: { files: PortalFile[]; mode: 'portal' | 'preview' }) {
  const t = useT()
  const lang = useLang()
  const url = (id: number, inline = false) => (mode === 'portal' ? portalFileURL(id, inline) : `/api/attachments/${id}${inline ? '?inline=1' : ''}`)
  const items = files.map((f) => ({
    filename: f.filename, kind: viewerKind(f.mime), url: url(f.id, true), downloadUrl: url(f.id), size: f.size, createdAt: f.created_at, author: f.author,
  }))
  return (
    <section className="pt-files" aria-label={t('portal.files')}>
      <h2>{t('portal.files')}</h2>
      <ul>
        {files.map((f, i) => (
          <li key={f.id}>
            <a href={url(f.id)} onClick={(e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
              if (items[i].kind !== 'file' && openViewer(items, i)) e.preventDefault()
            }}>{f.filename}</a>
            <span className="muted small"> · {formatSize(f.size)} · {f.author} · {formatDate(f.created_at, lang)}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}
