import { useEffect, useState } from 'react'
import { createLabel, deleteLabel, LABEL_COLORS, updateLabel, type Label, type LabelColor, type ProjectData } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { LabelDot } from '../../components/issue/Labels'
import { Picker } from '../../components/Picker'
import { IconChevronDown, IconTrash } from '../../components/ui'
import { useInvalidate, useIssues, useRun } from '../../hooks'
import { useT, type TKey } from '../../i18n'
import { canEditRole, canManageRole } from '../../lib/roles'

/** Labels: rename, recolour, issue count, delete (owners); new ones can also be created in an issue. */
export function LabelsTab({ data }: { data: ProjectData }) {
  const t = useT()
  const run = useRun()
  const invalidate = useInvalidate()
  const issues = useIssues(data.project.key)
  const canEdit = canEditRole(data.project.role)
  const canDelete = canManageRole(data.project.role)
  const [name, setName] = useState('')
  const [color, setColor] = useState<LabelColor | ''>('')
  const key = data.project.key
  const refresh = () => invalidate.project(key)

  const save = async (l: Label, body: Partial<Pick<Label, 'name' | 'color'>>) => {
    if ((await run(() => updateLabel(l.id, body))).ok) refresh()
  }
  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    if (!(await run(() => createLabel(key, name.trim(), color || undefined))).ok) return
    setName('')
    setColor('')
    refresh()
  }
  const remove = async (l: Label) => {
    const ok = await confirmDialog({ title: t('label.deleteTitle', { name: l.name }), message: t('label.deleteMessage'), confirmLabel: t('app.delete'), danger: true })
    if (!ok || !(await run(() => deleteLabel(l.id))).ok) return
    refresh()
    invalidate.issues(key)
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
            <LabelRow key={l.id} l={l} count={count(l.id)} canEdit={canEdit} canDelete={canDelete} onSave={(b) => save(l, b)} onDelete={() => remove(l)} />
          ))}
        </div>
      )}
      {canEdit && (
        <form className="inline-form label-add" onSubmit={add}>
          <ColorPicker value={color || 'gray'} auto={!color} onChange={setColor} />
          <input className="input input-sm" placeholder={t('label.name')} maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
          <button className="btn btn-sm" disabled={!name.trim()}>{t('label.add')}</button>
        </form>
      )}
    </section>
  )
}

export function ColorPicker({ value, onChange, disabled, auto }: { value: LabelColor; onChange: (c: LabelColor) => void; disabled?: boolean; auto?: boolean }) {
  const t = useT()
  return (
    <Picker
      className="as-input-sm color-picker"
      ariaLabel={t('label.color')}
      width={180}
      disabled={disabled}
      value={auto ? '' : value}
      options={LABEL_COLORS.map((c) => ({ value: c, label: t(`label.c.${c}` as TKey), icon: <LabelDot color={c} /> }))}
      onChange={(c) => onChange(c as LabelColor)}
    >
      {auto ? <span className="label-dot auto" aria-hidden /> : <LabelDot color={value} />}
      <span className="caret"><IconChevronDown /></span>
    </Picker>
  )
}

function LabelRow({ l, count, canEdit, canDelete, onSave, onDelete }: {
  l: Label
  count: number
  canEdit: boolean
  canDelete: boolean
  onSave: (b: Partial<Pick<Label, 'name' | 'color'>>) => void
  onDelete: () => void
}) {
  const t = useT()
  const [name, setName] = useState(l.name)
  useEffect(() => setName(l.name), [l.name])
  return (
    <div className="label-row">
      <ColorPicker value={l.color} disabled={!canEdit} onChange={(color) => color !== l.color && onSave({ color })} />
      <input className="input input-sm" disabled={!canEdit} value={name} maxLength={40} aria-label={t('label.name')}
        onChange={(e) => setName(e.target.value)}
        onBlur={() => { if (name.trim() && name !== l.name) onSave({ name: name.trim() }); else setName(l.name) }}
        onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()} />
      <span className={`label-chip lc-${l.color} l-preview`}>{name.trim() || l.name}</span>
      <span className="muted small l-count">{count === 1 ? t('version.oneIssue') : t('version.issues', { n: count })}</span>
      {canDelete ? <button className="icon-btn danger" title={t('app.delete')} aria-label={t('app.delete')} onClick={onDelete}><IconTrash /></button> : <span />}
    </div>
  )
}
