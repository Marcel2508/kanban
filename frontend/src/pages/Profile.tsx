import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useQueryClient } from '@tanstack/react-query'
import { del, get, patch, post, type ApiToken } from '../api'
import { useMeData } from '../hooks'
import { errorText, formatDate, relativeTime, useLang, useT } from '../i18n'
import { Select } from '../components/Picker'
import { Avatar, ErrorNote, Field, IconCopy, IconKey, IconTrash, toast } from '../components/ui'
import { confirmDialog } from '../components/Dialog'
import { ssoFlags } from '../features/oidc/api'

export default function Profile() {
  const t = useT()
  const me = useMeData()
  const qc = useQueryClient()
  const [f, setF] = useState({
    name: me.user.name,
    lang: me.user.lang,
    notify_email: me.user.notify_email,
    default_project_id: me.user.default_project_id ? String(me.user.default_project_id) : '',
  })
  const [error, setError] = useState<string | null>(null)
  const [pw, setPw] = useState({ current: '', new: '' })
  const [pwError, setPwError] = useState<string | null>(null)

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    try {
      await patch('/me', {
        name: f.name,
        lang: f.lang,
        notify_email: f.notify_email,
        ...(f.default_project_id ? { default_project_id: Number(f.default_project_id) } : { clear_default_project: true }),
      })
      await qc.invalidateQueries({ queryKey: ['me'] })
      toast(t('app.saved'))
    } catch (err) {
      setError(errorText(t, err))
    }
  }

  const changePw = async (e: React.FormEvent) => {
    e.preventDefault()
    setPwError(null)
    try {
      await post('/me/password', pw)
      setPw({ current: '', new: '' })
      toast(t('user.passwordChanged'))
    } catch (err) {
      setPwError(errorText(t, err))
    }
  }

  return (
    <div className="page page-narrow">
      <header className="page-head">
        <div className="row-gap">
          <Avatar id={me.user.id} name={me.user.name} size={44} />
          <div>
            <h1>{me.user.name}</h1>
            <div className="muted">@{me.user.username} · {me.user.email}</div>
          </div>
        </div>
      </header>

      <section className="card-section">
        <h2>{t('nav.profile')}</h2>
        <form className="stack" onSubmit={save}>
          <div className="grid2">
            <Field label={t('user.name')}><input className="input" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required /></Field>
            <Field label={t('user.lang')}>
              <Select ariaLabel={t('user.lang')} value={f.lang} onChange={(v) => setF({ ...f, lang: v as 'de' | 'en' })} options={[{ value: 'de', label: 'Deutsch' }, { value: 'en', label: 'English' }]} />
            </Field>
          </div>
          <Field label={t('user.defaultProject')} hint={t('user.defaultProjectHint')}>
            <Select
              ariaLabel={t('user.defaultProject')}
              value={f.default_project_id}
              onChange={(v) => setF({ ...f, default_project_id: v })}
              options={[
                { value: '', label: t('user.firstVisible') },
                ...me.projects.map((p) => ({ value: String(p.id), label: p.name, hint: p.key, icon: <span className="project-badge project-badge-sm">{p.key.slice(0, 2)}</span> })),
              ]}
            />
          </Field>
          <label className="toggle">
            <input type="checkbox" checked={f.notify_email} onChange={(e) => setF({ ...f, notify_email: e.target.checked })} />
            <span><strong>{t('user.notify')}</strong><span className="muted small">{t('user.notifyHint')}</span></span>
          </label>
          <ErrorNote error={error} />
          <div className="row-end"><button className="btn btn-primary">{t('app.save')}</button></div>
        </form>
      </section>

      {ssoFlags(me.user).has_password === false ? (
      <section className="card-section">
        <h2>{t('user.password')}</h2>
        <p className="muted">{t('sso.profileHint')}</p>
      </section>
      ) : (
      <section className="card-section">
        <h2>{t('user.password')}</h2>
        <form className="stack" onSubmit={changePw}>
          <div className="grid2">
            <Field label={t('user.currentPassword')}><input className="input" type="password" autoComplete="current-password" value={pw.current} onChange={(e) => setPw({ ...pw, current: e.target.value })} required /></Field>
            <Field label={t('user.newPassword')} hint={t('user.passwordHint')}><input className="input" type="password" autoComplete="new-password" minLength={8} value={pw.new} onChange={(e) => setPw({ ...pw, new: e.target.value })} required /></Field>
          </div>
          <ErrorNote error={pwError} />
          <div className="row-end"><button className="btn">{t('app.save')}</button></div>
        </form>
      </section>
      )}
      <ApiTokens />
    </div>
  )
}

function CopyField({ value, multiline }: { value: string; multiline?: boolean }) {
  const t = useT()
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
      toast(t('app.copied'))
    } catch {
      toast(value, 'err')
    }
  }
  return (
    <div className="copy-field">
      {multiline ? <pre>{value}</pre> : <code>{value}</code>}
      <button type="button" onClick={copy} aria-label={t('tok.copy')} title={t('tok.copy')}><IconCopy /> <span className="copy-label">{t('tok.copy')}</span></button>
    </div>
  )
}

function ApiTokens() {
  const t = useT()
  const lang = useLang()
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: () => get<ApiToken[]>('/me/tokens') })
  const [name, setName] = useState('')
  const [days, setDays] = useState('90')
  const [fresh, setFresh] = useState<{ token: string; details: ApiToken } | null>(null)
  const [error, setError] = useState<string | null>(null)

  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    try {
      const res = await post<{ token: string; details: ApiToken }>('/me/tokens', { name, expires_in_days: Number(days) })
      setFresh(res)
      setName('')
      tokens.refetch()
    } catch (err) {
      setError(errorText(t, err))
    }
  }
  const revoke = async (tk: ApiToken) => {
    const ok = await confirmDialog({ title: t('tok.revokeTitle', { name: tk.name }), message: t('tok.revokeMessage'), confirmLabel: t('tok.revoke'), danger: true })
    if (!ok) return
    try {
      await del(`/me/tokens/${tk.id}`)
      if (fresh?.details.id === tk.id) setFresh(null)
      tokens.refetch()
    } catch (err) {
      toast(errorText(t, err), 'err')
    }
  }

  const url = `${window.location.origin}/mcp`
  const tok = fresh?.token ?? t('tok.placeholder')
  const cli = `claude mcp add --transport http kanban ${url} --header "Authorization: Bearer ${tok}"`
  const json = JSON.stringify({ mcpServers: { kanban: { type: 'http', url, headers: { Authorization: `Bearer ${tok}` } } } }, null, 2)
  const now = new Date().toISOString()

  return (
    <section className="card-section">
      <h2>{t('tok.title')}</h2>
      <p className="section-desc">{t('tok.intro')} {t('tok.docs')}</p>

      {fresh && (
        <div className="token-reveal" role="status">
          <h3>{t('tok.createdTitle')}</h3>
          <p>{t('tok.once')}</p>
          <CopyField value={fresh.token} />
          <div className="row-end"><button className="btn btn-sm" onClick={() => setFresh(null)}>{t('tok.done')}</button></div>
        </div>
      )}

      {(tokens.data ?? []).length === 0 ? (
        <p className="muted small" style={{ marginBottom: 14 }}>{t('tok.none')}</p>
      ) : (
        <div className="token-list">
          {(tokens.data ?? []).map((tk) => {
            const expired = !!tk.expires_at && tk.expires_at < now
            return (
              <div key={tk.id} className={`token-row ${expired ? 'expired' : ''}`}>
                <span className="token-ico"><IconKey /></span>
                <div className="token-main">
                  <div className="token-name">{tk.name} <span className="issue-key">{tk.prefix}…</span></div>
                  <div className="muted small">
                    {tk.last_used_at ? t('tok.lastUsed', { v: relativeTime(tk.last_used_at, lang) }) : t('tok.neverUsed')}
                    {' · '}
                    {expired ? t('tok.expired') : tk.expires_at ? t('tok.expiresAt', { v: formatDate(tk.expires_at, lang) }) : t('tok.noExpiry')}
                  </div>
                </div>
                <button className="btn btn-sm btn-ghost" onClick={() => revoke(tk)}><IconTrash /> {t('tok.revoke')}</button>
              </div>
            )
          })}
        </div>
      )}

      <form className="inline-form" onSubmit={create} style={{ marginTop: 0 }}>
        <input className="input input-sm" required maxLength={80} placeholder={t('tok.namePlaceholder')} aria-label={t('tok.name')} value={name} onChange={(e) => setName(e.target.value)} />
        <Select
          size="sm"
          className="w-140"
          ariaLabel={t('tok.expires')}
          value={days}
          onChange={setDays}
          options={[...['30', '90', '365'].map((d) => ({ value: d, label: t('tok.days', { n: d }) })), { value: '0', label: t('tok.never') }]}
        />
        <button className="btn btn-sm btn-primary" disabled={!name.trim()}>{t('tok.create')}</button>
      </form>
      <ErrorNote error={error} />

      <h3 style={{ marginTop: 22 }}>{t('tok.setup')}</h3>
      {!fresh && <p className="muted small" style={{ marginTop: 4 }}>{t('tok.placeholderHint')}</p>}
      <div className="setup-block">
        <span className="field-label">{t('tok.setupClaude')}</span>
        <CopyField value={cli} />
      </div>
      <div className="setup-block">
        <span className="field-label">{t('tok.setupJson')}</span>
        <CopyField value={json} multiline />
      </div>
    </section>
  )
}
