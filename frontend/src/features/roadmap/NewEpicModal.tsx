import { useState } from 'react'
import { createIssue, type Issue, type IssueType } from '../../api'
import { ErrorNote, Field, Modal } from '../../components/ui'
import { useInvalidate, useSubmit } from '../../hooks'
import { useT } from '../../i18n'

/** Quick "new epic" dialog of the roadmap: title, optional start and target date (the rest in the panel). */
export function NewEpicModal({ projectKey, epicType, onClose, onCreated }: { projectKey: string; epicType: IssueType; onClose: () => void; onCreated: (i: Issue) => void }) {
  const t = useT()
  const invalidate = useInvalidate()
  const { busy, error, submit } = useSubmit()
  const [title, setTitle] = useState('')
  const [start, setStart] = useState('')
  const [target, setTarget] = useState('')

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!title.trim()) return
    let created: Issue | undefined
    const ok = await submit(async () => {
      created = await createIssue(projectKey, { title: title.trim(), type_id: epicType.id, start_date: start || null, target_date: target || null })
    })
    if (!ok || !created) return
    invalidate.issues(projectKey)
    onCreated(created)
  }

  return (
    <Modal title={t('roadmap.newEpic')} onClose={onClose} width={460}>
      <form className="rm-epic-form" onSubmit={save}>
        <Field label={t('roadmap.epicTitle')}>
          <input className="input" autoFocus value={title} onChange={(e) => setTitle(e.target.value)} maxLength={300} />
        </Field>
        <div className="rm-pdf-range">
          <Field label={t('roadmap.start')}>
            <input className="input" type="date" value={start} max={target || undefined} onChange={(e) => setStart(e.target.value)} />
          </Field>
          <Field label={t('roadmap.target')}>
            <input className="input" type="date" value={target} min={start || undefined} onChange={(e) => setTarget(e.target.value)} />
          </Field>
        </div>
        <ErrorNote error={error} />
        <div className="row-end">
          <button type="button" className="btn btn-ghost" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary" disabled={!title.trim() || busy}>{t('app.create')}</button>
        </div>
      </form>
    </Modal>
  )
}
