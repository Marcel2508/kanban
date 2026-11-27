import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { get, post, put, type ProjectData } from '../../api'
import { errorText, relativeTime, useLang, useT } from '../../i18n'
import { confirmDialog } from '../../components/Dialog'
import { Picker, type PickerOption } from '../../components/Picker'
import { statusOptions } from '../../components/options'
import { ErrorNote, Field, IconChevronDown, IconCopy, IconKey, laneTone, StatusDot, toast } from '../../components/ui'
import type { GitLabSettings as Settings } from './api'
import './gitlab.css'

export function CopyValue({ value }: { value: string }) {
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
      <code>{value}</code>
      <button type="button" onClick={copy} aria-label={t('app.copyLink')} title={t('app.copyLink')}><IconCopy /></button>
    </div>
  )
}

const NONE = ''

/** Project settings section for the optional GitLab integration. */
export default function GitLabSettings({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const lang = useLang()
  const qc = useQueryClient()
  const key = data.project.key
  const q = useQuery({ queryKey: ['gitlab', key], queryFn: () => get<Settings>(`/projects/${key}/gitlab`) })
  const [f, setF] = useState<Settings | null>(null)
  const [secret, setSecret] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => { if (q.data) setF(q.data) }, [q.data])

  if (!f) return null

  const laneOpts: PickerOption[] = [{ value: NONE, label: t('gl.noMove') }, ...statusOptions(data.lanes)]
  const laneLabel = (id: number | null) => data.lanes.find((l) => l.id === id)
  const dirty = q.data && (
    f.enabled !== q.data.enabled || f.repo_url !== q.data.repo_url || f.open_lane_id !== q.data.open_lane_id ||
    f.merged_lane_id !== q.data.merged_lane_id || f.link_commits !== q.data.link_commits || !q.data.configured
  )

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    setBusy(true)
    try {
      const res = await put<Settings>(`/projects/${key}/gitlab`, {
        enabled: f.enabled, repo_url: f.repo_url, open_lane_id: f.open_lane_id,
        merged_lane_id: f.merged_lane_id, link_commits: f.link_commits,
      })
      qc.setQueryData(['gitlab', key], res)
      toast(t('gl.saved'))
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }

  const rotate = async () => {
    if (f.secret_set) {
      const ok = await confirmDialog({ title: t('gl.rotateTitle'), message: t('gl.rotateMessage'), confirmLabel: t('gl.secretRotate'), danger: true })
      if (!ok) return
    }
    try {
      const res = await post<{ secret: string; settings: Settings }>(`/projects/${key}/gitlab/secret`)
      setSecret(res.secret)
      qc.setQueryData(['gitlab', key], (old: Settings | undefined) => old ? { ...old, secret_set: true, secret_prefix: res.settings.secret_prefix } : res.settings)
      setF((x) => x && { ...x, secret_set: true, secret_prefix: res.settings.secret_prefix })
    } catch (err) {
      toast(errorText(t, err), 'err')
    }
  }

  const lanePicker = (field: 'open_lane_id' | 'merged_lane_id', label: string) => {
    const lane = laneLabel(f[field])
    return (
      <Field label={label}>
        <div>
          <Picker
            className="as-input"
            ariaLabel={label}
            disabled={!canManage}
            value={f[field] == null ? NONE : String(f[field])}
            options={laneOpts}
            onChange={(v) => setF({ ...f, [field]: v === NONE ? null : Number(v) })}
          >
            {lane ? <StatusDot tone={laneTone(lane, data.lanes)} /> : null}
            <span className="label">{lane ? lane.name : t('gl.noMove')}</span>
            <span className="caret"><IconChevronDown /></span>
          </Picker>
        </div>
      </Field>
    )
  }

  return (
    <section className="card-section gl-settings">
      <h2>{t('gl.title')}</h2>
      <p className="section-desc">{t('gl.intro', { key })}</p>
      {!canManage && <p className="muted small gl-readonly">{t('gl.readonly')}</p>}

      <form className="stack" onSubmit={save}>
        <label className="toggle">
          <input type="checkbox" disabled={!canManage} checked={f.enabled} onChange={(e) => setF({ ...f, enabled: e.target.checked })} />
          <span>
            <strong>{t('gl.enabled')}</strong>
            <span className="muted small">{t('gl.enabledHint')}</span>
          </span>
        </label>

        <div className={`gl-body ${f.enabled ? '' : 'gl-off'}`}>
          <Field label={t('gl.repoUrl')} hint={t('gl.repoUrlHint')}>
            <input className="input" type="url" inputMode="url" placeholder="https://gitlab.example.com/team/project" disabled={!canManage}
              value={f.repo_url} onChange={(e) => setF({ ...f, repo_url: e.target.value })} />
          </Field>
          <div className="grid2">
            {lanePicker('open_lane_id', t('gl.openLane'))}
            {lanePicker('merged_lane_id', t('gl.mergedLane'))}
          </div>
          <label className="toggle">
            <input type="checkbox" disabled={!canManage} checked={f.link_commits} onChange={(e) => setF({ ...f, link_commits: e.target.checked })} />
            <span>
              <strong>{t('gl.linkCommits')}</strong>
              <span className="muted small">{t('gl.linkCommitsHint')}</span>
            </span>
          </label>
        </div>

        <ErrorNote error={error} />
        {canManage && (
          <div className="row-end">
            <button className="btn btn-primary" disabled={busy || !dirty}>{t('app.save')}</button>
          </div>
        )}
      </form>

      <div className="gl-webhook">
        <h3>{t('gl.webhook')}</h3>
        {!f.enabled && q.data?.enabled === false && <p className="muted small">{t('gl.disabledNote')}</p>}
        <div className="field">
          <span className="field-label">{t('gl.webhookUrl')}</span>
          <CopyValue value={f.webhook_url} />
        </div>

        <div className="field">
          <span className="field-label">{t('gl.secret')}</span>
          {secret ? (
            <div className="token-reveal" role="status">
              <h3>{t('gl.secretCreated')}</h3>
              <p>{t('gl.secretOnce')}</p>
              <CopyValue value={secret} />
              <div className="row-end"><button type="button" className="btn btn-sm" onClick={() => setSecret(null)}>{t('gl.done')}</button></div>
            </div>
          ) : (
            <div className="gl-secret-row">
              <span className="gl-secret-state">
                <IconKey />
                {f.secret_set ? <span>{t('gl.secretSet', { prefix: f.secret_prefix })}</span> : <span className="muted">{t('gl.secretMissing')}</span>}
              </span>
              {canManage && (
                <button type="button" className="btn btn-sm" onClick={rotate}>
                  {f.secret_set ? t('gl.secretRotate') : t('gl.secretCreate')}
                </button>
              )}
            </div>
          )}
        </div>

        <p className="muted small gl-last">
          {f.last_event_at ? t('gl.lastEvent', { when: relativeTime(f.last_event_at, lang) }) : t('gl.noEvent')}
        </p>

        <details className="gl-steps disclosure">
          <summary>{t('gl.stepsTitle')}</summary>
          <ol>
            <li>{t('gl.step1')}</li>
            <li>{t('gl.step2')}</li>
            <li>{t('gl.step3')}</li>
            <li>{t('gl.step4')}</li>
          </ol>
        </details>
      </div>
    </section>
  )
}
