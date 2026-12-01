import { useState } from 'react'
import { completeSprint, startSprint, updateSprint, type Issue, type ProjectData, type Sprint } from '../../api'
import { Select } from '../../components/Picker'
import { ErrorNote, Field, Modal } from '../../components/ui'
import { useInvalidate, useSubmit } from '../../hooks'
import { useT } from '../../i18n'
import { localDatePlus } from '../../lib/dates'
import { doneLaneIds } from '../../lib/lanes'
import { DatePicker } from '../../components/DatePicker'

/** Default sprint length when starting a sprint without dates. */
const DEFAULT_SPRINT_DAYS = 14

/** Edit a sprint, or start it (with editable name/goal/dates). */
export function SprintModal({ sprint, mode, projectKey, onClose }: { sprint: Sprint; mode: 'edit' | 'start'; projectKey: string; onClose: () => void }) {
  const t = useT()
  const invalidate = useInvalidate()
  const { error, submit } = useSubmit()
  const [f, setF] = useState({
    name: sprint.name,
    goal: sprint.goal,
    start_date: sprint.start_date ?? (mode === 'start' ? localDatePlus(0) : ''),
    end_date: sprint.end_date ?? (mode === 'start' ? localDatePlus(DEFAULT_SPRINT_DAYS) : ''),
  })
  const onSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    const dates = { start_date: f.start_date || null, end_date: f.end_date || null }
    const ok = await submit(async () => {
      await updateSprint(sprint.id, { name: f.name, goal: f.goal, ...dates })
      if (mode === 'start') await startSprint(sprint.id, dates)
    })
    if (!ok) return
    invalidate.project(projectKey)
    onClose()
  }
  return (
    <Modal title={mode === 'start' ? t('backlog.startSprint') : t('backlog.editSprint')} onClose={onClose}>
      <form className="stack" onSubmit={onSubmit}>
        <Field label={t('backlog.sprintName')}><input className="input" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required /></Field>
        <Field label={t('backlog.sprintGoal')}><textarea className="input" rows={2} value={f.goal} onChange={(e) => setF({ ...f, goal: e.target.value })} /></Field>
        <div className="grid2">
          <Field label={t('backlog.startDate')}><DatePicker ariaLabel={t('backlog.startDate')} value={f.start_date} max={f.end_date || undefined} onChange={(v) => setF({ ...f, start_date: v })} /></Field>
          <Field label={t('backlog.endDate')}><DatePicker ariaLabel={t('backlog.endDate')} value={f.end_date} min={f.start_date || undefined} onChange={(v) => setF({ ...f, end_date: v })} /></Field>
        </div>
        <ErrorNote error={error} />
        <div className="row-end">
          <button type="button" className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary">{mode === 'start' ? t('backlog.startSprint') : t('app.save')}</button>
        </div>
      </form>
    </Modal>
  )
}

/** Complete the active sprint; unfinished issues move to the backlog or a planned sprint. */
export function CompleteSprintModal({ sprint, data, issues, onClose }: { sprint: Sprint; data: ProjectData; issues: Issue[]; onClose: () => void }) {
  const t = useT()
  const invalidate = useInvalidate()
  const { error, submit } = useSubmit()
  const done = doneLaneIds(data.lanes)
  const inSprint = issues.filter((i) => i.sprint_id === sprint.id)
  const doneCount = inSprint.filter((i) => done.has(i.lane_id)).length
  const openCount = inSprint.length - doneCount
  const planned = data.sprints.filter((s) => s.state === 'planned')
  const [target, setTarget] = useState('')
  const onSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!(await submit(() => completeSprint(sprint.id, target ? Number(target) : null)))) return
    invalidate.project(data.project.key)
    invalidate.issues(data.project.key)
    onClose()
  }
  return (
    <Modal title={t('backlog.completeTitle', { name: sprint.name })} onClose={onClose}>
      <form className="stack" onSubmit={onSubmit}>
        <p>{t('backlog.completeInfo', { done: doneCount, open: openCount })}</p>
        {openCount > 0 && (
          <Field label={t('backlog.moveOpenTo')}>
            <Select
              ariaLabel={t('backlog.moveOpenTo')}
              value={target}
              onChange={setTarget}
              options={[{ value: '', label: t('backlog.title') }, ...planned.map((s) => ({ value: String(s.id), label: s.name }))]}
            />
          </Field>
        )}
        <ErrorNote error={error} />
        <div className="row-end">
          <button type="button" className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary">{t('backlog.completeSprint')}</button>
        </div>
      </form>
    </Modal>
  )
}
