import { useState } from 'react'
import { createVersion, deleteVersion, updateVersion, type ProjectData, type Version } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { sortVersions } from '../../components/issue/IssueFields'
import { IconTag, IconTrash } from '../../components/ui'
import { useInvalidate, useIssuesWithClosed, useRun } from '../../hooks'
import { useT } from '../../i18n'
import { canEditRole, canManageRole } from '../../lib/roles'
import { NameInput } from './fields'
import { DatePicker } from '../../components/DatePicker'

/** Versions (release targets): rename, release date, released flag, issue count, delete (owners). */
export function VersionsTab({ data }: { data: ProjectData }) {
  const t = useT()
  const run = useRun()
  const invalidate = useInvalidate()
  const issues = useIssuesWithClosed(data.project.key)
  const canEdit = canEditRole(data.project.role)
  const canDelete = canManageRole(data.project.role)
  const [name, setName] = useState('')
  const [date, setDate] = useState('')
  const key = data.project.key
  const refresh = () => invalidate.project(key)

  const save = async (v: Version, body: Partial<Pick<Version, 'name' | 'release_date' | 'released'>>) => {
    if ((await run(() => updateVersion(v.id, body))).ok) refresh()
  }
  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    if (!(await run(() => createVersion(key, name.trim(), date || null))).ok) return
    setName('')
    setDate('')
    refresh()
  }
  const remove = async (v: Version) => {
    const ok = await confirmDialog({ title: t('version.deleteTitle', { name: v.name }), message: t('version.deleteMessage'), confirmLabel: t('app.delete'), danger: true })
    if (!ok || !(await run(() => deleteVersion(v.id))).ok) return
    refresh()
    invalidate.issues(key)
  }
  const count = (id: number) => (issues.data ?? []).filter((i) => i.version_id === id).length
  const sorted = sortVersions(data.versions)

  return (
    <section className="card-section">
      <h2>{t('version.title')}</h2>
      <p className="section-desc">{t('version.hint')}</p>
      {sorted.length === 0 ? (
        <p className="muted small">{t('version.empty')}</p>
      ) : (
        <div className="version-list">
          <div className="version-row version-head muted small">
            <span>{t('version.name')}</span><span className="v-date">{t('version.releaseDate')}</span><span>{t('version.released')}</span><span className="v-count" /><span />
          </div>
          {sorted.map((v) => (
            <VersionRow key={v.id} v={v} count={issues.data ? count(v.id) : undefined} canEdit={canEdit} canDelete={canDelete} onSave={(b) => save(v, b)} onDelete={() => remove(v)} />
          ))}
        </div>
      )}
      {canEdit && (
        <form className="inline-form" onSubmit={add}>
          <input className="input input-sm" placeholder={t('version.name')} value={name} onChange={(e) => setName(e.target.value)} />
          <DatePicker className="as-input as-input-sm" placeholder={t('version.releaseDate')} ariaLabel={t('version.releaseDate')} value={date} onChange={setDate} />
          <button className="btn btn-sm" disabled={!name.trim()}>{t('version.add')}</button>
        </form>
      )}
    </section>
  )
}

function VersionRow({ v, count, canEdit, canDelete, onSave, onDelete }: {
  v: Version
  /** undefined while the issues are loading */
  count: number | undefined
  canEdit: boolean
  canDelete: boolean
  onSave: (b: Partial<Pick<Version, 'name' | 'release_date' | 'released'>>) => void
  onDelete: () => void
}) {
  const t = useT()
  return (
    <div className={`version-row ${v.released ? 'released' : ''}`}>
      <span className="row-gap v-name" style={{ gap: 8, minWidth: 0 }}>
        <span className="muted"><IconTag /></span>
        <NameInput value={v.name} disabled={!canEdit} ariaLabel={t('version.name')} onSave={(name) => onSave({ name })} />
      </span>
      <span className="v-date"><DatePicker className="as-input as-input-sm" disabled={!canEdit} placeholder={t('version.releaseDate')} ariaLabel={t('version.releaseDate')} value={v.release_date ?? ''}
        onChange={(d) => onSave({ release_date: d || null })} /></span>
      <label className="check v-rel"><input type="checkbox" disabled={!canEdit} checked={v.released} onChange={(e) => onSave({ released: e.target.checked })} /> {t('version.released')}</label>
      <span className="muted small v-count">{count === undefined ? '' : count === 1 ? t('version.oneIssue') : t('version.issues', { n: count })}</span>
      {canDelete ? <button className="icon-btn danger v-del" title={t('app.delete')} aria-label={t('app.delete')} onClick={onDelete}><IconTrash /></button> : <span className="v-del" />}
    </div>
  )
}
