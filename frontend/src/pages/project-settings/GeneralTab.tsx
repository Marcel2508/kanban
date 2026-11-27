import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router'
import { deleteProject, updateProject, type Estimation, type ProjectData, type ProjectUpdate } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { forgetLastProject } from '../../components/layout/useCurrentProject'
import { Picker } from '../../components/Picker'
import { ErrorNote, Field, IconChevronDown, IconGauge, toast, Toggle } from '../../components/ui'
import { useInvalidate, useMeData, useRun, useSubmit } from '../../hooks'
import { useT } from '../../i18n'

const ESTIMATION_MODES: Estimation[] = ['points', 'hours', 'none']

const fromProject = (d: ProjectData): ProjectUpdate => ({
  name: d.project.name,
  description: d.project.description,
  use_sprints: d.project.use_sprints,
  estimation: d.project.estimation,
})

/** Name, description, sprints on/off and estimation mode. */
export function GeneralTab({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const invalidate = useInvalidate()
  const { error, submit } = useSubmit()
  const [f, setF] = useState(() => fromProject(data))
  useEffect(() => setF(fromProject(data)), [data])

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!(await submit(() => updateProject(data.project.key, f)))) return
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
        <Toggle disabled={!canManage} checked={f.use_sprints} onChange={(use_sprints) => setF({ ...f, use_sprints })} title={t('settings.useSprints')} hint={t('settings.useSprintsHint')} />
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
