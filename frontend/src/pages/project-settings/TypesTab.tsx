import { useEffect, useState } from 'react'
import { createIssueType, deleteIssueType, updateIssueType, type IssueType, type ProjectData, type TypeIcon as TypeIconName } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { TYPE_ICONS, TypeIcon } from '../../components/issue/Types'
import { Picker } from '../../components/Picker'
import { IconChevronDown, IconTrash } from '../../components/ui'
import { useInvalidate, useIssues, useRun } from '../../hooks'
import { useT, type TKey } from '../../i18n'
import { canManageRole } from '../../lib/roles'
import { ColorPicker } from './LabelsTab'

type TypeFields = Partial<Pick<IssueType, 'name' | 'icon' | 'color' | 'is_default'>>

/** Issue types of the project (owners): name, icon, colour, default for new issues, delete. */
export function TypesTab({ data }: { data: ProjectData }) {
  const t = useT()
  const run = useRun()
  const invalidate = useInvalidate()
  const issues = useIssues(data.project.key)
  const canManage = canManageRole(data.project.role)
  const [name, setName] = useState('')
  const key = data.project.key
  const refresh = () => invalidate.project(key)

  const save = async (x: IssueType, body: TypeFields) => {
    if ((await run(() => updateIssueType(x.id, body))).ok) refresh()
  }
  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    if (!(await run(() => createIssueType(key, { name: name.trim() }))).ok) return
    setName('')
    refresh()
  }
  const remove = async (x: IssueType) => {
    const ok = await confirmDialog({ title: t('type.deleteTitle', { name: x.name }), message: t('type.deleteMessage'), confirmLabel: t('app.delete'), danger: true })
    if (!ok || !(await run(() => deleteIssueType(x.id))).ok) return
    refresh()
    invalidate.issues(key)
  }
  const count = (id: number) => (issues.data ?? []).filter((i) => i.type_id === id).length

  return (
    <section className="card-section">
      <h2>{t('type.title')}</h2>
      <p className="section-desc">{t('type.hint')}</p>
      {data.issue_types.length === 0 ? (
        <p className="muted small">{t('type.empty')}</p>
      ) : (
        <div className="label-list">
          {data.issue_types.map((x) => (
            <TypeRow key={x.id} x={x} count={count(x.id)} canManage={canManage} onSave={(b) => save(x, b)} onDelete={() => remove(x)} />
          ))}
        </div>
      )}
      {canManage && (
        <form className="inline-form" onSubmit={add}>
          <input className="input input-sm" placeholder={t('type.name')} maxLength={30} value={name} onChange={(e) => setName(e.target.value)} />
          <button className="btn btn-sm" disabled={!name.trim()}>{t('type.add')}</button>
        </form>
      )}
    </section>
  )
}

function IconPicker({ value, color, onChange, disabled }: { value: TypeIconName; color: string; onChange: (i: TypeIconName) => void; disabled?: boolean }) {
  const t = useT()
  return (
    <Picker
      className="as-input-sm color-picker"
      ariaLabel={t('type.icon')}
      width={200}
      disabled={disabled}
      value={value}
      options={TYPE_ICONS.map((i) => ({ value: i, label: t(`type.i.${i}` as TKey), icon: <TypeIcon icon={i} color={color} /> }))}
      onChange={(i) => onChange(i as TypeIconName)}
    >
      <TypeIcon icon={value} color={color} title="" />
      <span className="caret"><IconChevronDown /></span>
    </Picker>
  )
}

function TypeRow({ x, count, canManage, onSave, onDelete }: {
  x: IssueType
  count: number
  canManage: boolean
  onSave: (b: TypeFields) => void
  onDelete: () => void
}) {
  const t = useT()
  const [name, setName] = useState(x.name)
  useEffect(() => setName(x.name), [x.name])
  return (
    <div className="type-row">
      <IconPicker value={x.icon} color={x.color} disabled={!canManage} onChange={(icon) => icon !== x.icon && onSave({ icon })} />
      <ColorPicker value={x.color} disabled={!canManage} onChange={(color) => color !== x.color && onSave({ color })} />
      <input className="input input-sm" disabled={!canManage} value={name} maxLength={30} aria-label={t('type.name')}
        onChange={(e) => setName(e.target.value)}
        onBlur={() => { if (name.trim() && name !== x.name) onSave({ name: name.trim() }); else setName(x.name) }}
        onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()} />
      <label className="check t-default" title={t('type.defaultHint')}>
        <input type="radio" name="default-type" disabled={!canManage} checked={x.is_default} onChange={() => onSave({ is_default: true })} /> {t('type.default')}
      </label>
      <span className="muted small l-count">{count === 1 ? t('version.oneIssue') : t('version.issues', { n: count })}</span>
      {canManage ? <button className="icon-btn danger" title={t('app.delete')} aria-label={t('app.delete')} onClick={onDelete}><IconTrash /></button> : <span />}
    </div>
  )
}
