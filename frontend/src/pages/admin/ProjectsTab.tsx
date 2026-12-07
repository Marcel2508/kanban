import { useState } from 'react'
import { Link } from 'react-router'
import { createProject, type Project, type ProjectCreate } from '../../api'
import { SettingsSection } from '../../components/Settings'
import { ErrorNote, Field, IconGear, IconPlus, ListSkeleton, Modal, Toggle } from '../../components/ui'
import { ImportProjectModal } from '../../features/transfer/ProjectTransfer'
import { useInvalidate, useProjects, useSubmit } from '../../hooks'
import { useT } from '../../i18n'
import { projectBadge } from '../../lib/format'
import { suggestKey } from '../../lib/projectKey'

export function ProjectsTab() {
  const t = useT()
  const projects = useProjects()
  const [creating, setCreating] = useState(false)
  const [importing, setImporting] = useState(false)
  if (!projects.data) return <ListSkeleton />
  return (
    <SettingsSection
      title={t('admin.projects')}
      description={t('admin.projectsDesc')}
      actions={
        <>
          <button className="btn btn-sm" onClick={() => setImporting(true)}>{t('transfer.import')}</button>
          <button className="btn btn-primary btn-sm" onClick={() => setCreating(true)}><IconPlus /> {t('admin.newProject')}</button>
        </>
      }
    >
      <table className="table project-table">
        <tbody>
          {projects.data.map((p) => (
            <tr key={p.id}>
              <td className="cell-badge"><span className="project-badge">{projectBadge(p.key)}</span></td>
              <td className="cell-project">
                <Link to={`/p/${p.key}/board`} className="strong" style={{ color: 'var(--text)' }}>{p.name}</Link> <span className="issue-key">{p.key}</span>
                <span className="sprints-inline"><KindBadges p={p} /></span>
                <div className="muted small">{p.description}</div>
              </td>
              <td className="cell-sprints"><KindBadges p={p} /></td>
              <td className="cell-link">
                <Link className="btn btn-sm btn-ghost" to={`/p/${p.key}/settings`} aria-label={t('nav.settings')}><IconGear /><span className="link-text">{t('nav.settings')}</span></Link>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {creating && <NewProjectModal onClose={() => setCreating(false)} />}
      {importing && <ImportProjectModal onClose={() => setImporting(false)} />}
    </SettingsSection>
  )
}

/** What kind of project it is: sprints, support board. */
function KindBadges({ p }: { p: Project }) {
  const t = useT()
  return (
    <>
      {p.is_support && <span className="badge">{t('support.board')}</span>}
      {p.use_sprints && <span className="badge">{t('admin.usesSprints')}</span>}
    </>
  )
}

function NewProjectModal({ onClose }: { onClose: () => void }) {
  const t = useT()
  const invalidate = useInvalidate()
  const { busy, error, submit } = useSubmit()
  const [f, setF] = useState<ProjectCreate>({ name: '', key: '', description: '', use_sprints: false, is_support: false })
  const [keyTouched, setKeyTouched] = useState(false)
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!(await submit(() => createProject(f)))) return
    invalidate.projects()
    invalidate.me()
    onClose()
  }
  return (
    <Modal title={t('admin.newProject')} onClose={onClose}>
      <form className="stack" onSubmit={save}>
        <div className="grid2">
          <Field label={t('settings.projectName')}>
            <input className="input" autoFocus required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value, key: keyTouched ? f.key : suggestKey(e.target.value) })} />
          </Field>
          <Field label={t('settings.projectKey')}>
            <input className="input mono" required maxLength={10} value={f.key} onChange={(e) => { setKeyTouched(true); setF({ ...f, key: e.target.value.toUpperCase() }) }} />
          </Field>
        </div>
        <p className="muted small">{t('settings.projectKeyHint')}</p>
        <Field label={t('settings.description')}><textarea className="input" rows={2} value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} /></Field>
        {/* as in the project settings: a support board runs without sprints */}
        <Toggle checked={!!f.is_support} onChange={(is_support) => setF({ ...f, is_support, use_sprints: is_support ? false : f.use_sprints })}
          title={t('support.board')} hint={t('support.boardHint')} />
        <Toggle disabled={f.is_support} checked={f.use_sprints && !f.is_support} onChange={(use_sprints) => setF({ ...f, use_sprints })} title={t('settings.useSprints')}
          hint={f.is_support ? t('support.sprintsOff') : t('settings.useSprintsHint')} />
        <ErrorNote error={error} />
        <div className="row-end">
          <button type="button" className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary" disabled={busy}>{t('app.create')}</button>
        </div>
      </form>
    </Modal>
  )
}
