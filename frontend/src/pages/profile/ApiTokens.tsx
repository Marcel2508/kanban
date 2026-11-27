import { useState } from 'react'
import { createToken, revokeToken, type ApiToken, type CreatedToken } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { Select } from '../../components/Picker'
import { CopyField, ErrorNote, IconKey, IconTrash } from '../../components/ui'
import { useRun, useSubmit, useTokens } from '../../hooks'
import { formatDate, relativeTime, useLang, useT } from '../../i18n'

const EXPIRY_DAYS = ['30', '90', '365']

/** Personal API tokens plus copy-ready MCP setup snippets. */
export function ApiTokens() {
  const t = useT()
  const run = useRun()
  const tokens = useTokens()
  const { error, submit } = useSubmit()
  const [name, setName] = useState('')
  const [days, setDays] = useState('90')
  const [fresh, setFresh] = useState<CreatedToken | null>(null)

  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    const ok = await submit(async () => setFresh(await createToken(name, Number(days))))
    if (!ok) return
    setName('')
    tokens.refetch()
  }
  const revoke = async (tk: ApiToken) => {
    const ok = await confirmDialog({ title: t('tok.revokeTitle', { name: tk.name }), message: t('tok.revokeMessage'), confirmLabel: t('tok.revoke'), danger: true })
    if (!ok || !(await run(() => revokeToken(tk.id))).ok) return
    if (fresh?.details.id === tk.id) setFresh(null)
    tokens.refetch()
  }

  const url = `${window.location.origin}/mcp`
  const tok = fresh?.token ?? t('tok.placeholder')
  const cli = `claude mcp add --transport http kanban ${url} --header "Authorization: Bearer ${tok}"`
  const json = JSON.stringify({ mcpServers: { kanban: { type: 'http', url, headers: { Authorization: `Bearer ${tok}` } } } }, null, 2)
  const list = tokens.data ?? []

  return (
    <section className="card-section">
      <h2>{t('tok.title')}</h2>
      <p className="section-desc">{t('tok.intro')} {t('tok.docs')}</p>

      {fresh && (
        <div className="token-reveal" role="status">
          <h3>{t('tok.createdTitle')}</h3>
          <p>{t('tok.once')}</p>
          <CopyField value={fresh.token} label={t('tok.copy')} />
          <div className="row-end"><button className="btn btn-sm" onClick={() => setFresh(null)}>{t('tok.done')}</button></div>
        </div>
      )}

      {list.length === 0 ? (
        <p className="muted small" style={{ marginBottom: 14 }}>{t('tok.none')}</p>
      ) : (
        <div className="token-list">{list.map((tk) => <TokenRow key={tk.id} token={tk} onRevoke={() => revoke(tk)} />)}</div>
      )}

      <form className="inline-form" onSubmit={create} style={{ marginTop: 0 }}>
        <input className="input input-sm" required maxLength={80} placeholder={t('tok.namePlaceholder')} aria-label={t('tok.name')} value={name} onChange={(e) => setName(e.target.value)} />
        <Select
          size="sm"
          className="w-140"
          ariaLabel={t('tok.expires')}
          value={days}
          onChange={setDays}
          options={[...EXPIRY_DAYS.map((d) => ({ value: d, label: t('tok.days', { n: d }) })), { value: '0', label: t('tok.never') }]}
        />
        <button className="btn btn-sm btn-primary" disabled={!name.trim()}>{t('tok.create')}</button>
      </form>
      <ErrorNote error={error} />

      <h3 style={{ marginTop: 22 }}>{t('tok.setup')}</h3>
      {!fresh && <p className="muted small" style={{ marginTop: 4 }}>{t('tok.placeholderHint')}</p>}
      <div className="setup-block">
        <span className="field-label">{t('tok.setupClaude')}</span>
        <CopyField value={cli} label={t('tok.copy')} />
      </div>
      <div className="setup-block">
        <span className="field-label">{t('tok.setupJson')}</span>
        <CopyField value={json} multiline label={t('tok.copy')} />
      </div>
    </section>
  )
}

function TokenRow({ token: tk, onRevoke }: { token: ApiToken; onRevoke: () => void }) {
  const t = useT()
  const lang = useLang()
  // ISO timestamps compare lexicographically.
  const expired = !!tk.expires_at && tk.expires_at < new Date().toISOString()
  return (
    <div className={`token-row ${expired ? 'expired' : ''}`}>
      <span className="token-ico"><IconKey /></span>
      <div className="token-main">
        <div className="token-name">{tk.name} <span className="issue-key">{tk.prefix}…</span></div>
        <div className="muted small">
          {tk.last_used_at ? t('tok.lastUsed', { v: relativeTime(tk.last_used_at, lang) }) : t('tok.neverUsed')}
          {' · '}
          {expired ? t('tok.expired') : tk.expires_at ? t('tok.expiresAt', { v: formatDate(tk.expires_at, lang) }) : t('tok.noExpiry')}
        </div>
      </div>
      <button className="btn btn-sm btn-ghost" onClick={onRevoke}><IconTrash /> {t('tok.revoke')}</button>
    </div>
  )
}
