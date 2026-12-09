import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Navigate, NavLink, Route, Routes, useNavigate, useParams } from 'react-router'
import { logout, qk, updateMe, type Priority } from '../../api'
import { DialogHost } from '../../components/Dialog'
import { priorityOptions } from '../../components/issue/options'
import { LangSwitch } from '../../components/layout/LangSwitch'
import { SourceLink } from '../../components/layout/SourceLink'
import { PasswordSection } from '../../components/PasswordSection'
import { Select } from '../../components/Picker'
import { EmptyState, ErrorNote, Field, IconPlus, ListSkeleton, Modal, Segmented, toast, Toggle } from '../../components/ui'
import { useInvalidate, useMeData, useSubmit } from '../../hooks'
import { errorText, relativeTime, useLang, useT } from '../../i18n'
import { AttachmentViewerHost } from '../attachments/AttachmentViewer'
import { stripPlaceholders } from '../editor/markdown'
import MarkdownEditor from '../editor/MarkdownEditor'
import { ColorModeSwitch } from '../theme/ColorModeSwitch'
import { Brand } from '../theme/Brand'
import { useTheme } from '../theme/api'
import {
  closeTicket, createTicket, getTicket, listPortalProjects, listTickets, replyToTicket, uploadTicketFiles,
  type Ticket, type TicketState,
} from './api'
import { TicketStatus, TicketView } from './TicketView'
import './portal.css'

/** The customer portal: the only UI of customer accounts. */
export default function PortalApp() {
  const t = useT()
  const theme = useTheme()
  const me = useMeData()
  const appName = theme.data?.app_name ?? me.app_name
  useEffect(() => { document.title = `${appName} · ${t('portal.title')}` }, [appName, t])
  return (
    <div className="pt-app">
      <PortalHeader />
      <main className="pt-main">
        <Routes>
          <Route path="portal" element={<TicketList />} />
          <Route path="portal/new" element={<NewTicket />} />
          <Route path="portal/t/:key" element={<TicketPage />} />
          <Route path="portal/profile" element={<PortalProfile />} />
          <Route path="*" element={<Navigate to="/portal" replace />} />
        </Routes>
      </main>
      <footer className="pt-foot">
        <SourceLink />
        <LangSwitch signedIn />
      </footer>
      <AttachmentViewerHost />
      <DialogHost />
    </div>
  )
}

function PortalHeader() {
  const t = useT()
  const me = useMeData()
  const qc = useQueryClient()
  const signOut = async () => {
    await logout()
    qc.clear()
    window.location.href = '/'
  }
  return (
    <header className="pt-header">
      <Link to="/portal" className="pt-brand"><Brand size={26} /><span className="pt-brand-sub">{t('portal.title')}</span></Link>
      <nav className="pt-nav" aria-label={t('portal.title')}>
        <NavLink to="/portal" end>{t('portal.tickets')}</NavLink>
        <NavLink to="/portal/profile">{t('portal.profile')}</NavLink>
      </nav>
      <div className="pt-user">
        <span className="pt-user-name">{me.user.name}{me.user.customer_name && <span className="muted"> · {me.user.customer_name}</span>}</span>
        <button type="button" className="btn btn-sm btn-ghost" onClick={signOut}>{t('portal.logout')}</button>
      </div>
    </header>
  )
}

function usePortalProjects() {
  return useQuery({ queryKey: qk.portalProjects, queryFn: listPortalProjects })
}

function TicketList() {
  const t = useT()
  const lang = useLang()
  const projects = usePortalProjects()
  const [state, setState] = useState<TicketState>('open')
  const [project, setProject] = useState('')
  const tickets = useQuery({ queryKey: qk.portalTickets(state, project), queryFn: () => listTickets(state, project) })
  const list = tickets.data ?? []
  const many = (projects.data?.length ?? 0) > 1

  if (projects.data && projects.data.length === 0) {
    return <div className="pt-page"><EmptyState title={t('portal.tickets')} hint={t('portal.noProjects')} /></div>
  }
  return (
    <div className="pt-page">
      <div className="pt-page-head">
        <h1>{t('portal.tickets')}</h1>
        <Link to="/portal/new" className="btn btn-primary"><IconPlus /> {t('portal.newTicket')}</Link>
      </div>
      <div className="pt-filters">
        <Segmented ariaLabel={t('portal.status')} value={state} onChange={setState}
          options={(['open', 'done', 'all'] as const).map((s) => ({ value: s, label: t(`portal.state.${s}`) }))} />
        {many && (
          <Select ariaLabel={t('portal.new.project')} value={project} onChange={setProject} size="sm"
            options={[{ value: '', label: t('portal.allProjects') }, ...(projects.data ?? []).map((p) => ({ value: p.key, label: p.name }))]} />
        )}
      </div>
      {tickets.isLoading ? <ListSkeleton /> : tickets.isError ? <ErrorNote error={errorText(t, tickets.error)} /> : list.length === 0 ? (
        // the hint only when there is no ticket at all
        <EmptyState title={t(`portal.empty.${state}`)} hint={state === 'all' && !project ? t('portal.emptyHint') : undefined} />
      ) : (
        <ul className="pt-list">
          {list.map((tk) => (
            <li key={tk.key}>
              <Link to={`/portal/t/${tk.key}`} className="pt-row">
                <span className="pt-row-main">
                  <span className="pt-row-title">{tk.title}</span>
                  <span className="muted small">
                    <span className="mono">{tk.key}</span>
                    {many && <> · {tk.project_name}</>}
                    {' · '}{t('portal.updated', { when: relativeTime(tk.updated_at, lang) })}
                  </span>
                </span>
                <TicketStatus t={tk} />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function TicketPage() {
  const t = useT()
  const { key = '' } = useParams()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: qk.portalTicket(key), queryFn: () => getTicket(key) })
  const [body, setBody] = useState('')
  const [uploading, setUploading] = useState(0)
  const { busy, error, submit } = useSubmit()
  const sending = useRef(false) // Ctrl+Enter and the button may both fire before busy re-renders
  const [closing, setClosing] = useState(false)
  const tk = q.data

  if (q.isLoading) return <div className="pt-page"><ListSkeleton /></div>
  if (!tk) {
    const notFound = (q.error as { status?: number } | null)?.status === 404
    return (
      <div className="pt-page">
        <EmptyState title={notFound ? t('portal.notFound') : errorText(t, q.error)}
          action={<Link to="/portal" className="btn">{t('portal.back')}</Link>} />
      </div>
    )
  }

  const update = (next: Ticket) => {
    qc.setQueryData(qk.portalTicket(key), next)
    qc.invalidateQueries({ queryKey: qk.portalTicketLists })
  }
  const send = async () => {
    if (!body.trim() || uploading || sending.current) return
    sending.current = true
    const ok = await submit(async () => update(await replyToTicket(key, body)))
    sending.current = false
    if (ok) {
      setBody('')
      toast(t('portal.sent'))
    }
  }

  const composer = tk.can_reply ? (
    <form className="pt-composer" onSubmit={(e) => { e.preventDefault(); send() }}>
      {tk.done && <p className="muted small">{t('portal.reopenHint')}</p>}
      <MarkdownEditor value={body} onChange={setBody} onSubmit={send} placeholder={t('portal.replyPlaceholder')} ariaLabel={t('portal.reply')}
        minRows={4} onUploadingChange={setUploading} simple
        upload={{
          send: async (files) => {
            const created = await uploadTicketFiles(key, files)
            qc.invalidateQueries({ queryKey: qk.portalTicket(key) })
            return created
          },
        }}
        actions={<button className="btn btn-primary btn-sm" disabled={busy || !!uploading || !body.trim()}>{t('portal.send')}</button>} />
      <ErrorNote error={error} />
    </form>
  ) : <p className="pt-closed-note muted">{t('portal.closedHint')} <Link to="/portal/new">{t('portal.closedNew')}</Link></p>

  return (
    <div className="pt-page">
      <Link to="/portal" className="pt-back">← {t('portal.back')}</Link>
      <TicketView ticket={tk} composer={composer}
        actions={tk.can_reply && !tk.done && <button type="button" className="btn btn-sm" onClick={() => setClosing(true)}>{t('portal.close')}</button>} />
      {closing && <CloseModal ticketKey={key} onClose={() => setClosing(false)} onDone={update} />}
    </div>
  )
}

/** "Problem solved": asks for an optional reason, which becomes the customer's reply. */
function CloseModal({ ticketKey, onClose, onDone }: { ticketKey: string; onClose: () => void; onDone: (t: Ticket) => void }) {
  const t = useT()
  const { busy, error, submit } = useSubmit()
  const [reason, setReason] = useState('')
  const send = async (e: React.FormEvent) => {
    e.preventDefault()
    let done: Ticket | undefined
    if (!(await submit(async () => { done = await closeTicket(ticketKey, reason) })) || !done) return
    onDone(done)
    toast(t('portal.closed'))
    onClose()
  }
  return (
    <Modal title={t('portal.closeTitle')} onClose={onClose} width={480}>
      <form className="stack" onSubmit={send}>
        <p className="muted">{t('portal.closeMessage')}</p>
        <Field label={t('portal.closeReason')}>
          <textarea className="input" rows={3} autoFocus value={reason} placeholder={t('portal.closeReasonPlaceholder')} onChange={(e) => setReason(e.target.value)} />
        </Field>
        <ErrorNote error={error} />
        <div className="row-end">
          <button type="button" className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary" disabled={busy}>{t('portal.close')}</button>
        </div>
      </form>
    </Modal>
  )
}

function NewTicket() {
  const t = useT()
  const me = useMeData()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const projects = usePortalProjects()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [f, setF] = useState({ project: '', title: '', description: '', priority: 'medium' as Priority })
  // files with an id each, so removing one keeps the others' list items
  const [files, setFiles] = useState<{ id: number; file: File }[]>([])
  const nextFile = useRef(0)
  const addFiles = (more: Iterable<File>) => setFiles((x) => [...x, ...Array.from(more, (file) => ({ id: nextFile.current++, file }))])
  const list = projects.data ?? []
  const project = f.project || list[0]?.key || ''

  if (projects.data && list.length === 0) {
    return <div className="pt-page"><EmptyState title={t('portal.newTicket')} hint={t('portal.noProjects')} /></div>
  }
  // One sequence: the ticket, then its files. The button stays disabled until both are done.
  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const tk = await createTicket(project, { title: f.title, description: f.description, priority: f.priority })
      if (files.length) {
        await uploadTicketFiles(tk.key, files.map(({ file }) => ({ file }))).catch((err) => toast(`${t('portal.new.filesFailed')} ${errorText(t, err)}`, 'err'))
      }
      qc.invalidateQueries({ queryKey: qk.portal })
      toast(t('portal.new.created', { key: tk.key }))
      navigate(`/portal/t/${tk.key}`)
    } catch (err) {
      setError(errorText(t, err))
      setBusy(false)
    }
  }
  const tooBig = files.find((x) => x.file.size > me.max_upload_mb * 1024 * 1024)?.file

  return (
    <div className="pt-page pt-narrow">
      <Link to="/portal" className="pt-back">← {t('portal.back')}</Link>
      <h1>{t('portal.newTicket')}</h1>
      <form className="stack pt-form" onSubmit={create}>
        {list.length > 1 && (
          <Field label={t('portal.new.project')}>
            <Select ariaLabel={t('portal.new.project')} value={project} onChange={(v) => setF({ ...f, project: v })} options={list.map((p) => ({ value: p.key, label: p.name }))} />
          </Field>
        )}
        <Field label={t('portal.new.title')}>
          <input className="input" required maxLength={300} autoFocus placeholder={t('portal.new.titlePlaceholder')} value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} />
        </Field>
        <div className="field">
          <span className="field-label">{t('portal.new.description')}</span>
          {/* the ticket doesn't exist yet: pasted or dropped files join the list below */}
          <MarkdownEditor value={f.description} onChange={(description) => setF((x) => ({ ...x, description: stripPlaceholders(description) }))}
            placeholder={t('portal.new.descriptionPlaceholder')} ariaLabel={t('portal.new.description')} minRows={6} simple attachButton={false}
            upload={{ defer: (_token, file) => addFiles([file]) }} />
        </div>
        <Field label={t('portal.new.priority')}>
          <Select ariaLabel={t('portal.new.priority')} value={f.priority} onChange={(v) => setF({ ...f, priority: v as Priority })} options={priorityOptions(t)} />
        </Field>
        <div className="field">
          <span className="field-label">{t('portal.new.files')}</span>
          {files.length > 0 && (
            <ul className="pt-pending">
              {files.map(({ id, file }) => (
                <li key={id}>
                  <span>{file.name}</span>
                  <button type="button" className="btn btn-sm btn-ghost" aria-label={t('portal.new.remove', { name: file.name })}
                    onClick={() => setFiles((x) => x.filter((f) => f.id !== id))}>✕</button>
                </li>
              ))}
            </ul>
          )}
          <label className="btn btn-sm pt-attach">
            {t('portal.attach')}
            <input type="file" multiple className="sr-only" onChange={(e) => { addFiles(e.target.files ?? []); e.target.value = '' }} />
          </label>
          <span className="field-hint">{t('portal.new.filesHint', { mb: me.max_upload_mb })}</span>
        </div>
        <ErrorNote error={error ?? (tooBig ? `${tooBig.name}: ${t('err.too_large')}` : null)} />
        <div className="row-end"><button className="btn btn-primary" disabled={busy || !!tooBig || !project}>{t('portal.new.create')}</button></div>
      </form>
    </div>
  )
}

/** Name, colour mode, e-mails and password; the language is the switch in the footer. */
function PortalProfile() {
  const t = useT()
  const me = useMeData()
  const invalidate = useInvalidate()
  const { busy, error, submit } = useSubmit()
  const [f, setF] = useState({ name: me.user.name, notify_email: me.user.notify_email })
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (await submit(async () => {
      await updateMe({ ...f, lang: me.user.lang })
      await invalidate.me()
    })) toast(t('app.saved'))
  }
  return (
    <div className="pt-page pt-narrow">
      <h1>{t('portal.profile')}</h1>
      <p className="muted">{me.user.email}{me.user.customer_name && <> · {me.user.customer_name}</>}</p>
      <section className="card-section">
        <form className="stack" onSubmit={save}>
          <Field label={t('user.name')}><input className="input" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required /></Field>
          <div className="field" role="group" aria-labelledby="pt-mode-label">
            <span className="field-label" id="pt-mode-label">{t('mode.label')}</span>
            <div><ColorModeSwitch labels /></div>
          </div>
          <Toggle checked={f.notify_email} onChange={(notify_email) => setF({ ...f, notify_email })} title={t('portal.notify')} hint={t('portal.notifyHint')} />
          <ErrorNote error={error} />
          <div className="row-end"><button className="btn btn-primary" disabled={busy}>{t('app.save')}</button></div>
        </form>
      </section>
      <PasswordSection />
    </div>
  )
}
