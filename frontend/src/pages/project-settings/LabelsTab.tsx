import { useState } from 'react'
import { createLabel, deleteLabel, updateLabel, type Label, type LabelColor, type ProjectData } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { cleanLabelName, MAX_LABEL_NAME } from '../../components/issue/Labels'
import { IconTrash } from '../../components/ui'
import { useInvalidate, useIssuesWithClosed, useRun } from '../../hooks'
import { useT } from '../../i18n'
import { canEditRole, canManageRole } from '../../lib/roles'
import { ColorPicker, NameInput } from './fields'

type LabelFields = Partial<Pick<Label, 'name' | 'color'>>

/** Labels: rename, recolour, issue count, delete (owners); new ones can also be created in an issue. */
export function LabelsTab({ data }: { data: ProjectData }) {
  const t = useT()
  const run = useRun()
  const invalidate = useInvalidate()
  const issues = useIssuesWithClosed(data.project.key)
  const canEdit = canEditRole(data.project.role)
  const canDelete = canManageRole(data.project.role)
  const [name, setName] = useState('')
  const [color, setColor] = useState<LabelColor | ''>('')
  const key = data.project.key
  const refresh = () => invalidate.project(key)

  const save = async (l: Label, body: LabelFields) => {
    if ((await run(() => updateLabel(l.id, body))).ok) refresh()
  }
  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    const clean = cleanLabelName(name)
    if (!clean) return
    if (!(await run(() => createLabel(key, clean, color || undefined))).ok) return
    setName('')
    setColor('')
    refresh()
  }
  const remove = async (l: Label) => {
    const ok = await confirmDialog({ title: t('label.deleteTitle', { name: l.name }), message: t('label.deleteMessage'), confirmLabel: t('app.delete'), danger: true })
    if (!ok || !(await run(() => deleteLabel(l.id))).ok) return
    refresh()
    invalidate.issues(key)
    invalidate.allIssues()
  }
  const count = (id: number) => (issues.data ?? []).filter((i) => i.label_ids?.includes(id)).length

  return (
    <section className="card-section">
      <h2>{t('label.title')}</h2>
      <p className="section-desc">{t('label.hint')}</p>
      {data.labels.length === 0 ? (
        <p className="muted small">{t('label.empty')}</p>
      ) : (
        <div className="label-list">
          {data.labels.map((l) => (
            <LabelRow key={l.id} l={l} count={issues.data ? count(l.id) : undefined} canEdit={canEdit} canDelete={canDelete} onSave={(b) => save(l, b)} onDelete={() => remove(l)} />
          ))}
        </div>
      )}
      {canEdit && (
        <form className="inline-form label-add" onSubmit={add}>
          <ColorPicker value={color || 'gray'} auto={!color} onChange={setColor} />
          <input className="input input-sm" placeholder={t('label.name')} aria-label={t('label.name')} maxLength={MAX_LABEL_NAME} value={name} onChange={(e) => setName(e.target.value)} />
          <button className="btn btn-sm" disabled={!name.trim()}>{t('label.add')}</button>
        </form>
      )}
    </section>
  )
}

function LabelRow({ l, count, canEdit, canDelete, onSave, onDelete }: {
  l: Label
  /** undefined while the issues are loading */
  count: number | undefined
  canEdit: boolean
  canDelete: boolean
  onSave: (b: LabelFields) => void
  onDelete: () => void
}) {
  const t = useT()
  return (
    <div className="label-row">
      <ColorPicker value={l.color} disabled={!canEdit} onChange={(color) => color !== l.color && onSave({ color })} />
      <NameInput value={l.name} disabled={!canEdit} maxLength={MAX_LABEL_NAME} ariaLabel={t('label.name')} onSave={(name) => onSave({ name })}
        preview={(draft) => <span className={`label-chip lc-${l.color} l-preview`}>{draft}</span>} />
      <span className="muted small l-count">{count === undefined ? '' : count === 1 ? t('version.oneIssue') : t('version.issues', { n: count })}</span>
      {canDelete ? <button className="icon-btn danger" title={t('app.delete')} aria-label={t('app.delete')} onClick={onDelete}><IconTrash /></button> : <span />}
    </div>
  )
}
