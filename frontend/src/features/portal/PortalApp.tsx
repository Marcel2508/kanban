import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Navigate, NavLink, Route, Routes, useNavigate, useParams } from 'react-router'
import { changePassword, logout, qk, updateMe, type Lang, type Priority } from '../../api'
import { confirmDialog, DialogHost } from '../../components/Dialog'
import { priorityOptions } from '../../components/issue/options'
import { LangSwitch } from '../../components/layout/LangSwitch'
import { SourceLink } from '../../components/layout/SourceLink'
import { Select } from '../../components/Picker'
import { Empty, EmptyState, ErrorNote, Field, IconPlus, ListSkeleton, toast, Toggle } from '../../components/ui'
import { useInvalidate, useMeData, useRun, useSubmit } from '../../hooks'
import { errorText, relativeTime, useLang, useT } from '../../i18n'
import { AttachmentViewerHost } from '../attachments/AttachmentViewer'
import MarkdownEditor from '../editor/MarkdownEditor'
import { ColorModeSwitch } from '../theme/ColorModeSwitch'
import { Brand } from '../theme/Brand'
import {
  closeTicket, createTicket, getTicket, listPortalProjects, listTickets, replyToTicket, uploadTicketFiles,
  type Ticket, type TicketState,
} from './api'
import { TicketStatus, TicketView } from './TicketView'
import './portal.css'

/** The customer portal: the only UI of customer accounts. */
export default function PortalApp() {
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
      <Link to="/portal" className="pt-brand"><Brand size={26} /></Link>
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

function useProjects() {
  return useQuery({ queryKey: qk.portalProjects, queryFn: listPortalProjects })
}

function TicketList() {
  const t = useT()
  const lang = useLang()
  const projects = useProjects()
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
        <div className="pt-seg" role="group" aria-label={t('portal.tickets')}>
          {(['open', 'done', 'all'] as const).map((s) => (
            <button key={s} type="button" className={state === s ? 'on' : ''} aria-pressed={state === s} onClick={() => setState(s)}>{t(`portal.state.${s}`)}</button>
          ))}
        </div>
        {many && (
          <Select ariaLabel={t('portal.new.project')} value={project} onChange={setProject} size="sm"
            options={[{ value: '', label: t('portal.allProjects') }, ...(projects.data ?? []).map((p) => ({ value: p.key, label: p.name }))]} />
        )}
      </div>
      {tickets.isLoading ? <ListSkeleton /> : list.length === 0 ? (
        <EmptyState title={state === 'open' ? t('portal.emptyOpen') : t('portal.empty')} hint={t('portal.emptyHint')} />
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
                {tk.waiting && <span className="pt-waiting-dot" title={t('portal.waiting')} />}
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
  const run = useRun()
  const q = useQuery({ queryKey: qk.portalTicket(key), queryFn: () => getTicket(key) })
  const [body, setBody] = useState('')
  const [uploading, setUploading] = useState(0)
  const { busy, error, submit } = useSubmit()
  const tk = q.data

  if (q.isLoading) return <div className="pt-page"><ListSkeleton /></div>
  if (!tk) return <div className="pt-page"><Empty>{t('portal.notFound')}</Empty><Link to="/portal">{t('portal.back')}</Link></div>

  const update = (next: Ticket) => {
    qc.setQueryData(qk.portalTicket(key), next)
    qc.invalidateQueries({ queryKey: ['portal', 'tickets'] })
  }
  const send = async () => {
    if (!body.trim() || uploading) return
    const ok = await submit(async () => update(await replyToTicket(key, body)))
    if (ok) {
      setBody('')
      toast(t('portal.sent'))
    }
  }
  const close = async () => {
    if (!(await confirmDialog({ title: t('portal.closeTitle'), message: t('portal.closeMessage'), confirmLabel: t('portal.close') }))) return
    const res = await run(() => closeTicket(key), t('portal.closed'))
    if (res.ok) update(res.value)
  }
  const attach = async (files: FileList | null) => {
    if (!files?.length) return
    const res = await run(() => uploadTicketFiles(key, [...files].map((file) => ({ file }))), t('portal.uploaded'))
    if (res.ok) qc.invalidateQueries({ queryKey: qk.portalTicket(key) })
  }

  const composer = tk.can_reply ? (
    <form className="pt-composer" onSubmit={(e) => { e.preventDefault(); send() }}>
      <h3>{t('portal.reply')}</h3>
      {tk.done && <p className="muted small">{t('portal.reopenHint')}</p>}
      <MarkdownEditor value={body} onChange={setBody} onSubmit={send} placeholder={t('portal.replyPlaceholder')} ariaLabel={t('portal.reply')}
        minRows={4} onUploadingChange={setUploading}
        upload={{ send: (files) => uploadTicketFiles(key, files) }}
        actions={<button className="btn btn-primary btn-sm" disabled={busy || !!uploading || !body.trim()}>{t('portal.send')}</button>} />
      <ErrorNote error={error} />
      <label className="btn btn-sm btn-ghost pt-attach">
        {t('portal.attach')}
        <input type="file" multiple className="sr-only" onChange={(e) => { attach(e.target.files); e.target.value = '' }} />
      </label>
    </form>
  ) : <p className="pt-closed-note muted">{t('portal.closedHint')}</p>

  return (
    <div className="pt-page">
      <Link to="/portal" className="pt-back">← {t('portal.back')}</Link>
      <TicketView ticket={tk} composer={composer}
        actions={!tk.done ? <button type="button" className="btn btn-sm" onClick={close}>{t('portal.close')}</button> : undefined} />
    </div>
  )
}

function NewTicket() {
  const t = useT()
  const me = useMeData()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const projects = useProjects()
  const { busy, error, submit } = useSubmit()
  const [f, setF] = useState({ project: '', title: '', description: '', priority: 'medium' as Priority })
  const [files, setFiles] = useState<File[]>([])
  const list = projects.data ?? []
  const project = f.project || list[0]?.key || ''

  if (projects.data && list.length === 0) {
    return <div className="pt-page"><EmptyState title={t('portal.newTicket')} hint={t('portal.noProjects')} /></div>
  }
  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    let created: Ticket | null = null
    const ok = await submit(async () => {
      created = await createTicket(project, { title: f.title, description: f.description, priority: f.priority })
    })
    if (!ok || !created) return
    const tk: Ticket = created
    if (files.length) {
      try {
        await uploadTicketFiles(tk.key, files.map((file) => ({ file })))
      } catch (err) {
        toast(t('portal.new.filesFailed') + ' ' + errorText(t, err), 'err')
      }
    }
    qc.invalidateQueries({ queryKey: qk.portal })
    toast(t('portal.new.created', { key: tk.key }))
    navigate(`/portal/t/${tk.key}`)
  }
  const tooBig = files.find((x) => x.size > me.max_upload_mb * 1024 * 1024)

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
          <MarkdownEditor value={f.description} onChange={(description) => setF({ ...f, description })} placeholder={t('portal.new.descriptionPlaceholder')}
            ariaLabel={t('portal.new.description')} minRows={6} />
        </div>
        <Field label={t('portal.new.priority')}>
          <Select ariaLabel={t('portal.new.priority')} value={f.priority} onChange={(v) => setF({ ...f, priority: v as Priority })}
            options={priorityOptions(t)} />
        </Field>
        <div className="field">
          <span className="field-label">{t('portal.new.files')}</span>
          {files.length > 0 && (
            <ul className="pt-pending">
              {files.map((file, i) => (
                <li key={i}>
                  <span>{file.name}</span>
                  <button type="button" className="btn btn-sm btn-ghost" aria-label={t('portal.new.remove', { name: file.name })}
                    onClick={() => setFiles(files.filter((_, j) => j !== i))}>✕</button>
                </li>
              ))}
            </ul>
          )}
          <label className="btn btn-sm pt-attach">
            {t('portal.attach')}
            <input type="file" multiple className="sr-only" onChange={(e) => { setFiles([...files, ...(e.target.files ?? [])]); e.target.value = '' }} />
          </label>
          <span className="field-hint">{t('portal.new.filesHint', { mb: me.max_upload_mb })}</span>
        </div>
        <ErrorNote error={error ?? (tooBig ? `${tooBig.name}: ${t('err.too_large')}` : null)} />
        <div className="row-end"><button className="btn btn-primary" disabled={busy || !!tooBig || !project}>{t('portal.new.create')}</button></div>
      </form>
    </div>
  )
}

function PortalProfile() {
  const t = useT()
  const me = useMeData()
  const invalidate = useInvalidate()
  const { error, submit } = useSubmit()
  const [f, setF] = useState({ name: me.user.name, lang: me.user.lang, notify_email: me.user.notify_email })
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (await submit(async () => {
      await updateMe(f)
      await invalidate.me()
    })) toast(t('app.saved'))
  }
  return (
    <div className="pt-page pt-narrow">
      <h1>{t('portal.profile')}</h1>
      <p className="muted">{me.user.email}{me.user.customer_name && <> · {me.user.customer_name}</>}</p>
      <section className="card-section">
        <form className="stack" onSubmit={save}>
          <div className="grid2">
            <Field label={t('user.name')}><input className="input" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required /></Field>
            <Field label={t('user.lang')}>
              <Select ariaLabel={t('user.lang')} value={f.lang} onChange={(v) => setF({ ...f, lang: v as Lang })} options={[{ value: 'de', label: 'Deutsch' }, { value: 'en', label: 'English' }]} />
            </Field>
          </div>
          <div className="field" role="group" aria-labelledby="pt-mode-label">
            <span className="field-label" id="pt-mode-label">{t('mode.label')}</span>
            <div><ColorModeSwitch labels /></div>
          </div>
          <Toggle checked={f.notify_email} onChange={(notify_email) => setF({ ...f, notify_email })} title={t('portal.notify')} hint={t('portal.notifyHint')} />
          <ErrorNote error={error} />
          <div className="row-end"><button className="btn btn-primary">{t('app.save')}</button></div>
        </form>
      </section>
      <PasswordChange />
    </div>
  )
}

function PasswordChange() {
  const t = useT()
  const { error, submit } = useSubmit()
  const [pw, setPw] = useState({ current: '', next: '' })
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!(await submit(() => changePassword(pw.current, pw.next)))) return
    setPw({ current: '', next: '' })
    toast(t('user.passwordChanged'))
  }
  return (
    <section className="card-section">
      <h2>{t('user.password')}</h2>
      <form className="stack" onSubmit={save}>
        <div className="grid2">
          <Field label={t('user.currentPassword')}><input className="input" type="password" autoComplete="current-password" value={pw.current} onChange={(e) => setPw({ ...pw, current: e.target.value })} required /></Field>
          <Field label={t('user.newPassword')} hint={t('user.passwordHint')}><input className="input" type="password" autoComplete="new-password" minLength={8} value={pw.next} onChange={(e) => setPw({ ...pw, next: e.target.value })} required /></Field>
        </div>
        <ErrorNote error={error} />
        <div className="row-end"><button className="btn">{t('app.save')}</button></div>
      </form>
    </section>
  )
}
