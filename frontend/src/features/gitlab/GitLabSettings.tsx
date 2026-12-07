import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { qk, type Lane, type ProjectData } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { statusOptions } from '../../components/issue/options'
import { Picker, type PickerOption } from '../../components/Picker'
import { CopyField, ErrorNote, Field, IconChevronDown, IconKey, StatusDot, toast, Toggle } from '../../components/ui'
import { useRun, useSubmit } from '../../hooks'
import { relativeTime, useLang, useT } from '../../i18n'
import { laneTone } from '../../lib/lanes'
import { getGitLabSettings, rotateGitLabSecret, saveGitLabSettings, type GitLabSettings as Settings } from './api'
import './gitlab.css'

/** Picker value for "don't move the issue". */
const NONE = ''


/** True when the editable fields differ from the stored settings (or nothing is stored yet). */
function isDirty(f: Settings, saved: Settings | undefined) {
  if (!saved) return false
  return !saved.configured || f.enabled !== saved.enabled || f.repo_url !== saved.repo_url || f.open_lane_id !== saved.open_lane_id ||
    f.merged_lane_id !== saved.merged_lane_id || f.link_commits !== saved.link_commits
}

/** Project settings section for the optional GitLab integration. */
export default function GitLabSettings({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const lang = useLang()
  const qc = useQueryClient()
  const run = useRun()
  const { busy, error, submit } = useSubmit()
  const key = data.project.key
  const q = useQuery({ queryKey: qk.gitlab(key), queryFn: () => getGitLabSettings(key) })
  const [f, setF] = useState<Settings | null>(null)
  const [secret, setSecret] = useState<string | null>(null)

  useEffect(() => { if (q.data) setF(q.data) }, [q.data])
  if (!f) return null

  const save = (e: React.FormEvent) => {
    e.preventDefault()
    submit(async () => {
      const res = await saveGitLabSettings(key, {
        enabled: f.enabled, repo_url: f.repo_url, open_lane_id: f.open_lane_id, merged_lane_id: f.merged_lane_id, link_commits: f.link_commits,
      })
      qc.setQueryData(qk.gitlab(key), res)
      toast(t('gl.saved'))
    })
  }

  const rotate = async () => {
    if (f.secret_set && !(await confirmDialog({ title: t('gl.rotateTitle'), message: t('gl.rotateMessage'), confirmLabel: t('gl.secretRotate'), danger: true }))) return
    const res = await run(() => rotateGitLabSecret(key))
    if (!res.ok) return
    const prefix = res.value.settings.secret_prefix
    setSecret(res.value.secret)
    qc.setQueryData(qk.gitlab(key), (old: Settings | undefined) => (old ? { ...old, secret_set: true, secret_prefix: prefix } : res.value.settings))
    setF((x) => x && { ...x, secret_set: true, secret_prefix: prefix })
  }

  return (
    <section className="card-section gl-settings">
      <h2>{t('gl.title')}</h2>
      <p className="section-desc">{t('gl.intro', { key })}</p>
      {!canManage && <p className="muted small gl-readonly">{t('gl.readonly')}</p>}

      <form className="stack" onSubmit={save}>
        <Toggle disabled={!canManage} checked={f.enabled} onChange={(enabled) => setF({ ...f, enabled })} title={t('gl.enabled')} hint={t('gl.enabledHint')} />

        <div className={`gl-body ${f.enabled ? '' : 'gl-off'}`}>
          <Field label={t('gl.repoUrl')} hint={t('gl.repoUrlHint')}>
            <input className="input" type="url" inputMode="url" placeholder="https://gitlab.example.com/team/project" disabled={!canManage}
              value={f.repo_url} onChange={(e) => setF({ ...f, repo_url: e.target.value })} />
          </Field>
          <div className="grid2">
            <LanePicker label={t('gl.openLane')} lanes={data.lanes} disabled={!canManage} value={f.open_lane_id} onChange={(v) => setF({ ...f, open_lane_id: v })} />
            <LanePicker label={t('gl.mergedLane')} lanes={data.lanes} disabled={!canManage} value={f.merged_lane_id} onChange={(v) => setF({ ...f, merged_lane_id: v })} />
          </div>
          <Toggle disabled={!canManage} checked={f.link_commits} onChange={(link_commits) => setF({ ...f, link_commits })} title={t('gl.linkCommits')} hint={t('gl.linkCommitsHint')} />
        </div>

        <ErrorNote error={error} />
        {canManage && (
          <div className="row-end">
            <button className="btn btn-primary" disabled={busy || !isDirty(f, q.data)}>{t('app.save')}</button>
          </div>
        )}
      </form>

      <div className="gl-webhook">
        <h3>{t('gl.webhook')}</h3>
        {!f.enabled && q.data?.enabled === false && <p className="muted small">{t('gl.disabledNote')}</p>}
        <div className="field">
          <span className="field-label">{t('gl.webhookUrl')}</span>
          <CopyField value={f.webhook_url} />
        </div>

        <div className="field">
          <span className="field-label">{t('gl.secret')}</span>
          {secret ? (
            <div className="token-reveal" role="status">
              <h3>{t('gl.secretCreated')}</h3>
              <p>{t('gl.secretOnce')}</p>
              <CopyField value={secret} />
              <div className="row-end"><button type="button" className="btn btn-sm" onClick={() => setSecret(null)}>{t('gl.done')}</button></div>
            </div>
          ) : (
            <div className="gl-secret-row">
              <span className="gl-secret-state">
                <IconKey />
                {f.secret_set ? <span>{f.secret_prefix ? t('gl.secretSet', { prefix: f.secret_prefix }) : t('gl.secretSetHidden')}</span> : <span className="muted">{t('gl.secretMissing')}</span>}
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

/** Lane picker with a "don't move" option (MR opened / merged automation). */
function LanePicker({ label, lanes, value, onChange, disabled }: { label: string; lanes: Lane[]; value: number | null; onChange: (v: number | null) => void; disabled: boolean }) {
  const t = useT()
  const lane = lanes.find((l) => l.id === value)
  const options: PickerOption[] = [{ value: NONE, label: t('gl.noMove') }, ...statusOptions(lanes)]
  return (
    <Field label={label}>
      <div>
        <Picker className="as-input" ariaLabel={label} disabled={disabled} value={value == null ? NONE : String(value)} options={options} onChange={(v) => onChange(v === NONE ? null : Number(v))}>
          {lane ? <StatusDot tone={laneTone(lane, lanes)} /> : null}
          <span className="label">{lane ? lane.name : t('gl.noMove')}</span>
          <span className="caret"><IconChevronDown /></span>
        </Picker>
      </div>
    </Field>
  )
}

