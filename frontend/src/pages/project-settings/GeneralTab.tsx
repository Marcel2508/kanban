import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router'
import { deleteProject, updateProject, type Estimation, type ProjectData, type ProjectUpdate } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { forgetLastProject } from '../../components/layout/useCurrentProject'
import { Picker, Select } from '../../components/Picker'
import { ErrorNote, Field, IconChevronDown, IconGauge, toast, Toggle } from '../../components/ui'
import { useInvalidate, useMeData, useRun, useSubmit } from '../../hooks'
import { useT } from '../../i18n'

const ESTIMATION_MODES: Estimation[] = ['points', 'hours', 'none']

// the project's address while it is still one of the public addresses ('' = the main one)
const addressOf = (d: ProjectData) => (d.public_urls?.slice(1).includes(d.project.base_url) ? d.project.base_url : '')

const fromProject = (d: ProjectData): ProjectUpdate => ({
  name: d.project.name,
  description: d.project.description,
  use_sprints: d.project.use_sprints,
  estimation: d.project.estimation,
  base_url: addressOf(d),
  is_support: !!d.project.is_support,
})

/** Name, description, sprints on/off, estimation mode and (with several public addresses) the address of links. */
export function GeneralTab({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const invalidate = useInvalidate()
  const { error, submit } = useSubmit()
  const [f, setF] = useState(() => fromProject(data))
  const urls = data.public_urls ?? []
  useEffect(() => setF(fromProject(data)), [data])

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    // the address only when changed: a project keeps a choice the admin removed for now
    const body = f.base_url === addressOf(data) ? { ...f, base_url: undefined } : f
    if (f.is_support !== !!data.project.is_support) {
      const on = !!f.is_support
      const hasEpicType = data.issue_types.some((x) => x.is_epic)
      const ok = await confirmDialog({
        title: t(on ? 'support.onTitle' : 'support.offTitle'),
        message: t(on ? (hasEpicType ? 'support.onMessage' : 'support.onMessageType') : 'support.offMessage'),
        confirmLabel: t(on ? 'support.onConfirm' : 'support.offConfirm'),
        danger: !on,
      })
      if (!ok) return
    }
    if (!(await submit(() => updateProject(data.project.key, body)))) return
    invalidate.project(data.project.key)
    invalidate.me()
    toast(t('app.saved'))
  }

  return (
    <section className="card-section">
      <h2>{t('settings.general')}</h2>
      <form className="stack" onSubmit={save}>
        <div className="grid2">
          <Field label={t('settings.projectName')}><input className="input" disabled={!canManage} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required /></Field>
          <Field label={t('settings.projectKey')}><input className="input mono" value={data.project.key} disabled /></Field>
        </div>
        <Field label={t('settings.description')}><textarea className="input" rows={3} disabled={!canManage} value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} /></Field>
        <Toggle disabled={!canManage} checked={!!f.is_support} onChange={(is_support) => setF({ ...f, is_support, use_sprints: is_support ? false : f.use_sprints })}
          title={t('support.board')} hint={t('support.boardHint')} />
        <Toggle disabled={!canManage || f.is_support} checked={f.use_sprints && !f.is_support} onChange={(use_sprints) => setF({ ...f, use_sprints })} title={t('settings.useSprints')}
          hint={f.is_support ? t('support.sprintsOff') : t('settings.useSprintsHint')} />
        <Field label={t('est.mode')} hint={t('est.modeHint')}>
          <div>
            <Picker
              className="as-input"
              ariaLabel={t('est.mode')}
              disabled={!canManage}
              value={f.estimation}
              onChange={(v) => setF({ ...f, estimation: v as Estimation })}
              options={ESTIMATION_MODES.map((m) => ({ value: m, label: t(`est.mode.${m}`) }))}
            >
              <IconGauge /><span className="label">{t(`est.mode.${f.estimation}`)}</span><span className="caret"><IconChevronDown /></span>
            </Picker>
          </div>
        </Field>
        {canManage && urls.length > 1 && (
          <Field label={t('settings.baseUrl')} hint={t('settings.baseUrlHint')}>
            <div>
              <Select
                ariaLabel={t('settings.baseUrl')}
                value={f.base_url ?? ''}
                onChange={(base_url) => setF({ ...f, base_url })}
                options={urls.map((u, i) => (i === 0 ? { value: '', label: u, hint: t('settings.baseUrlMain') } : { value: u, label: u }))}
              />
            </div>
          </Field>
        )}
        <ErrorNote error={error} />
        {canManage && <div className="row-end"><button className="btn btn-primary">{t('app.save')}</button></div>}
      </form>
    </section>
  )
}

/** Project deletion (admins only), confirmed by typing the project key. */
export function DangerZone({ data }: { data: ProjectData }) {
  const t = useT()
  const me = useMeData()
  const run = useRun()
  const invalidate = useInvalidate()
  const navigate = useNavigate()
  if (!me.user.is_admin) return null
  const remove = async () => {
    const ok = await confirmDialog({
      title: t('settings.deleteProjectTitle', { key: data.project.key }),
      message: t('settings.deleteProjectMessage'),
      confirmLabel: t('settings.deleteProject'),
      danger: true,
      expect: data.project.key,
    })
    if (!ok || !(await run(() => deleteProject(data.project.key))).ok) return
    forgetLastProject()
    await invalidate.me()
    navigate('/')
  }
  return (
    <section className="card-section danger-zone">
      <h2>{t('settings.dangerZone')}</h2>
      <p>{t('settings.deleteProjectMessage')}</p>
      <button className="btn btn-danger" onClick={remove}>{t('settings.deleteProject')}</button>
    </section>
  )
}
