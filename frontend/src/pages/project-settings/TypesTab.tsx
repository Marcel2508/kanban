import { useState } from 'react'
import { createIssueType, deleteIssueType, updateIssueType, type IssueType, type ProjectData, type TypeIcon as TypeIconName } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { TYPE_ICONS, TypeIcon } from '../../components/issue/Types'
import { Picker } from '../../components/Picker'
import { IconChevronDown, IconTrash } from '../../components/ui'
import { useInvalidate, useIssuesWithClosed, useRun } from '../../hooks'
import { useT, type TKey } from '../../i18n'
import { adoptableCount, epicType } from '../../lib/epics'
import { canManageRole } from '../../lib/roles'
import { useProjectLinks } from '../../features/links/hooks'
import { ColorPicker, NameInput } from './fields'

type TypeFields = Partial<Pick<IssueType, 'name' | 'icon' | 'color' | 'is_default'>>

/** Longest type name the server accepts (planning.CleanTypeName). */
const MAX_TYPE_NAME = 30

/** Issue types of the project (owners): name, icon, colour, default for new issues, delete. */
export function TypesTab({ data }: { data: ProjectData }) {
  const t = useT()
  const run = useRun()
  const invalidate = useInvalidate()
  const issues = useIssuesWithClosed(data.project.key)
  const links = useProjectLinks(data.project.key)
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
    // Deleting the epic type also ends every epic: say so, like unsetting it.
    const message = x.is_epic ? `${t('type.deleteMessage')} ${t('type.epicUnsetMessage', { n: epicMembers() })}` : t('type.deleteMessage')
    const ok = await confirmDialog({ title: t('type.deleteTitle', { name: x.name }), message, confirmLabel: t('app.delete'), danger: true })
    if (!ok || !(await run(() => deleteIssueType(x.id))).ok) return
    refresh()
    invalidate.issues(key)
    invalidate.allIssues()
  }
  const count = (id: number) => (issues.data ?? []).filter((i) => i.type_id === id).length
  const current = epicType(data.issue_types)
  /** issues in the epics of the current epic type */
  const epicMembers = () => (issues.data ?? []).filter((i) => i.epic_id !== null).length

  // The epic type changes what issues of that type are (and releases the old epics' issues), so ask first.
  const makeEpic = async (x: IssueType) => {
    const n = current ? epicMembers() : 0
    const ok = await confirmDialog({
      title: t('type.epicSetTitle', { t: x.name }),
      message: t('type.epicSetMessage') + (n > 0 ? t('type.epicMoveMessage', { n }) : ''),
      confirmLabel: t('type.epicSetConfirm'),
    })
    if (!ok) return
    const adoptable = adoptableCount(links.data ?? [], issues.data ?? [], x.id)
    const adopt = adoptable > 0 && await confirmDialog({
      title: t('type.adoptTitle'),
      message: t('type.adoptMessage', { n: adoptable }),
      confirmLabel: t('type.adoptConfirm'),
      cancelLabel: t('type.adoptSkip'),
    })
    if (!(await run(() => updateIssueType(x.id, { is_epic: true, adopt_links: adopt }))).ok) return
    refresh()
    invalidate.issues(key)
    invalidate.allIssues() // open or cached issues gain or lose their epic
  }
  const noEpic = async () => {
    if (!current) return
    const ok = await confirmDialog({ title: t('type.epicUnsetTitle'), message: t('type.epicUnsetMessage', { n: epicMembers() }), confirmLabel: t('type.epicUnsetConfirm'), danger: true })
    if (!ok || !(await run(() => updateIssueType(current.id, { is_epic: false }))).ok) return
    refresh()
    invalidate.issues(key)
    invalidate.allIssues()
  }

  return (
    <section className="card-section">
      <h2>{t('type.title')}</h2>
      <p className="section-desc">{t('type.hint')}</p>
      <p className="section-desc">{t('type.epicExplain')}</p>
      {data.issue_types.length === 0 ? (
        <p className="muted small">{t('type.empty')}</p>
      ) : (
        <div className="label-list">
          {data.issue_types.map((x) => (
            <TypeRow key={x.id} x={x} count={issues.data ? count(x.id) : undefined} canManage={canManage} onSave={(b) => save(x, b)} onEpic={() => makeEpic(x)} onDelete={() => remove(x)} />
          ))}
          <label className="check t-epic-none">
            <input type="radio" name="epic-type" disabled={!canManage} checked={!current} onChange={noEpic} /> {t('type.epicNone')}
          </label>
        </div>
      )}
      {canManage && (
        <form className="inline-form" onSubmit={add}>
          <input className="input input-sm" placeholder={t('type.name')} aria-label={t('type.name')} maxLength={MAX_TYPE_NAME} value={name} onChange={(e) => setName(e.target.value)} />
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

function TypeRow({ x, count, canManage, onSave, onEpic, onDelete }: {
  x: IssueType
  /** undefined while the issues are loading */
  count: number | undefined
  canManage: boolean
  onSave: (b: TypeFields) => void
  onEpic: () => void
  onDelete: () => void
}) {
  const t = useT()
  return (
    <div className="type-row">
      <IconPicker value={x.icon} color={x.color} disabled={!canManage} onChange={(icon) => icon !== x.icon && onSave({ icon })} />
      <ColorPicker value={x.color} disabled={!canManage} onChange={(color) => color !== x.color && onSave({ color })} />
      <NameInput value={x.name} disabled={!canManage} maxLength={MAX_TYPE_NAME} ariaLabel={t('type.name')} onSave={(name) => onSave({ name })} />
      <label className="check t-default" title={t('type.defaultHint')}>
        <input type="radio" name="default-type" disabled={!canManage || x.is_epic} checked={x.is_default} onChange={() => onSave({ is_default: true })} /> {t('type.default')}
      </label>
      {/* The default type cannot be the epic type (and vice versa). */}
      <label className={`check t-epic ${x.is_epic ? 'on' : ''}`} title={t('type.epicHint')}>
        <input type="radio" name="epic-type" disabled={!canManage || x.is_default} checked={x.is_epic} onChange={onEpic} /> {t('type.epic')}
      </label>
      <span className="muted small l-count">{count === undefined ? '' : count === 1 ? t('version.oneIssue') : t('version.issues', { n: count })}</span>
      {canManage ? <button className="icon-btn danger" title={t('app.delete')} aria-label={t('app.delete')} onClick={onDelete}><IconTrash /></button> : <span />}
    </div>
  )
}
