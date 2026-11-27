import GitLabSettings from '../features/gitlab/GitLabSettings'
import { useCallback, useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { DragDropContext, Draggable, Droppable, type DropResult } from '@hello-pangea/dnd'
import { del, get, patch, post, put, type Estimation, type Lane, type ProjectData, type Role, type User, type Version } from '../api'
import { useIssues, useMeData, useProject, useProjectEvents } from '../hooks'
import { errorText, formatDate, useLang, useT } from '../i18n'
import { Avatar, Empty, ErrorNote, Field, IconChevronDown, IconGauge, IconGrip, IconTag, IconTrash, laneTone, ListSkeleton, Modal, StatusDot, toast } from '../components/ui'
import { confirmDialog } from '../components/Dialog'
import { Picker, Select } from '../components/Picker'
import { PageTabs, useTabParam, type TabDef } from '../components/Settings'

export default function ProjectSettingsRoute() {
  const { key = '' } = useParams()
  return <ProjectSettings key={key.toUpperCase()} />
}

function ProjectSettings() {
  const { key = '' } = useParams()
  const projectKey = key.toUpperCase()
  const t = useT()
  const project = useProject(projectKey)
  const navigate = useNavigate()
  useProjectEvents(projectKey, useCallback(() => navigate('/'), [navigate]))

  if (project.isError) return <div className="page"><Empty>{errorText(t, project.error)}</Empty></div>
  if (!project.data) return <ListSkeleton />
  const data = project.data
  const canManage = data.project.role === 'owner'

  return (
    <div className="page page-narrow">
      <header className="page-head">
        <div className="page-head-main">
          <div className="crumb">{data.project.name}</div>
          <h1>{t('nav.settings')}</h1>
        </div>
      </header>
      <SettingsTabs data={data} canManage={canManage} />
    </div>
  )
}

type SettingsTab = 'general' | 'lanes' | 'versions' | 'members' | 'integrations'

function SettingsTabs({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const tabs: TabDef<SettingsTab>[] = [
    { id: 'general', label: t('settings.general') },
    { id: 'lanes', label: t('settings.lanes') },
    { id: 'versions', label: t('version.title') },
    { id: 'members', label: t('settings.members') },
    { id: 'integrations', label: t('settings.integrations') },
  ]
  const [tab, setTab] = useTabParam(tabs)
  return (
    <>
      <PageTabs tabs={tabs} current={tab} onChange={setTab} />
      {!canManage && <div className="note">{t('settings.noPermission')}</div>}
      {tab === 'general' && <><General data={data} canManage={canManage} /><Danger data={data} /></>}
      {tab === 'lanes' && <Lanes data={data} canManage={canManage} />}
      {tab === 'versions' && <Versions data={data} />}
      {tab === 'members' && <Members data={data} canManage={canManage} />}
      {tab === 'integrations' && <GitLabSettings data={data} canManage={canManage} />}
    </>
  )
}

function General({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const qc = useQueryClient()
  const fromProject = () => ({ name: data.project.name, description: data.project.description, use_sprints: data.project.use_sprints, estimation: data.project.estimation })
  const [f, setF] = useState(fromProject)
  useEffect(() => setF(fromProject()), [data.project])
  const [error, setError] = useState<string | null>(null)
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    try {
      await patch(`/projects/${data.project.key}`, f)
      qc.invalidateQueries({ queryKey: ['project', data.project.key] })
      qc.invalidateQueries({ queryKey: ['me'] })
      toast(t('app.saved'))
    } catch (err) {
      setError(errorText(t, err))
    }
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
        <label className="toggle">
          <input type="checkbox" disabled={!canManage} checked={f.use_sprints} onChange={(e) => setF({ ...f, use_sprints: e.target.checked })} />
          <span>
            <strong>{t('settings.useSprints')}</strong>
            <span className="muted small">{t('settings.useSprintsHint')}</span>
          </span>
        </label>
        <Field label={t('est.mode')} hint={t('est.modeHint')}>
          <div>
            <Picker
              className="as-input"
              ariaLabel={t('est.mode')}
              disabled={!canManage}
              value={f.estimation}
              onChange={(v) => setF({ ...f, estimation: v as Estimation })}
              options={(['points', 'hours', 'none'] as Estimation[]).map((m) => ({ value: m, label: t(`est.mode.${m}`) }))}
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

function Lanes({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const qc = useQueryClient()
  const issues = useIssues(data.project.key)
  const [lanes, setLanes] = useState(data.lanes)
  useEffect(() => setLanes(data.lanes), [data.lanes])
  const [newLane, setNewLane] = useState('')
  const [deleting, setDeleting] = useState<Lane | null>(null)
  const refresh = () => qc.invalidateQueries({ queryKey: ['project', data.project.key] })

  const saveLane = async (l: Lane, body: Partial<Lane>) => {
    try {
      await patch(`/lanes/${l.id}`, body)
      refresh()
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  const onDragEnd = async (r: DropResult) => {
    if (!r.destination || r.destination.index === r.source.index) return
    const next = [...lanes]
    const [moved] = next.splice(r.source.index, 1)
    next.splice(r.destination.index, 0, moved)
    setLanes(next)
    try {
      await put(`/projects/${data.project.key}/lanes/order`, { ids: next.map((l) => l.id) })
      refresh()
    } catch (e) {
      toast(errorText(t, e), 'err')
      setLanes(data.lanes)
    }
  }

  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newLane.trim()) return
    try {
      await post(`/projects/${data.project.key}/lanes`, { name: newLane })
      setNewLane('')
      refresh()
    } catch (err) {
      toast(errorText(t, err), 'err')
    }
  }

  const askDelete = async (l: Lane) => {
    const count = (issues.data ?? []).filter((i) => i.lane_id === l.id).length
    if (count > 0) { setDeleting(l); return }
    const ok = await confirmDialog({ title: t('settings.deleteLaneTitle', { name: l.name }), confirmLabel: t('app.delete'), danger: true })
    if (!ok) return
    try {
      await del(`/lanes/${l.id}`)
      refresh()
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  return (
    <section className="card-section">
      <h2>{t('settings.lanes')}</h2>
      <DragDropContext onDragEnd={onDragEnd}>
        <Droppable droppableId="lanes" isDropDisabled={!canManage}>
          {(dp) => (
            <div ref={dp.innerRef} {...dp.droppableProps} className="lane-list">
              <div className="lane-row lane-row-head muted small">
                <span />
                <span />
                <span>{t('settings.laneName')}</span>
                <span title={t('settings.laneDoneHint')}>{t('settings.laneDone')}</span>
                <span title={t('settings.wipHint')}>{t('settings.wip')}</span>
                <span />
              </div>
              {lanes.map((l, idx) => (
                <Draggable key={l.id} draggableId={String(l.id)} index={idx} isDragDisabled={!canManage}>
                  {(p) => (
                    <div ref={p.innerRef} {...p.draggableProps} className="lane-row">
                      <span {...p.dragHandleProps} className="grip" title={t('settings.dragToReorder')}><IconGrip /></span>
                      <StatusDot tone={laneTone(l, lanes)} />
                      <LaneName lane={l} disabled={!canManage} onSave={(name) => saveLane(l, { name })} />
                      <input type="checkbox" disabled={!canManage} checked={l.is_done} onChange={(e) => saveLane(l, { is_done: e.target.checked })} />
                      <WipInput lane={l} disabled={!canManage} onSave={(v) => saveLane(l, { wip_limit: v })} />
                      {canManage ? <button className="icon-btn danger" title={t('settings.deleteLane')} onClick={() => askDelete(l)}><IconTrash /></button> : <span />}
                    </div>
                  )}
                </Draggable>
              ))}
              {dp.placeholder}
            </div>
          )}
        </Droppable>
      </DragDropContext>
      {canManage && (
        <form className="inline-form" onSubmit={add}>
          <input className="input input-sm" placeholder={t('settings.laneName')} value={newLane} onChange={(e) => setNewLane(e.target.value)} />
          <button className="btn btn-sm">{t('settings.addLane')}</button>
        </form>
      )}
      {deleting && <DeleteLaneModal lane={deleting} lanes={lanes} onClose={() => setDeleting(null)} onDone={refresh} />}
    </section>
  )
}

/** Controlled WIP input that follows server updates (e.g. from other users). */
function WipInput({ lane, disabled, onSave }: { lane: Lane; disabled: boolean; onSave: (v: number) => void }) {
  const [v, setV] = useState(String(lane.wip_limit))
  useEffect(() => setV(String(lane.wip_limit)), [lane.wip_limit])
  const commit = () => {
    const n = Math.max(0, Math.floor(Number(v) || 0))
    setV(String(n))
    if (n !== lane.wip_limit) onSave(n)
  }
  return (
    <input className="input input-sm wip" type="number" min={0} disabled={disabled} value={v}
      onChange={(e) => setV(e.target.value)} onBlur={commit} onKeyDown={(e) => e.key === 'Enter' && (e.target as HTMLInputElement).blur()} />
  )
}

function LaneName({ lane, disabled, onSave }: { lane: Lane; disabled: boolean; onSave: (n: string) => void }) {
  const [v, setV] = useState(lane.name)
  useEffect(() => setV(lane.name), [lane.name])
  return (
    <input className="input input-sm" disabled={disabled} value={v} onChange={(e) => setV(e.target.value)}
      onBlur={() => { if (v.trim() && v !== lane.name) onSave(v.trim()); else setV(lane.name) }}
      onKeyDown={(e) => e.key === 'Enter' && (e.target as HTMLInputElement).blur()} />
  )
}

function DeleteLaneModal({ lane, lanes, onClose, onDone }: { lane: Lane; lanes: Lane[]; onClose: () => void; onDone: () => void }) {
  const t = useT()
  const qc = useQueryClient()
  const others = lanes.filter((l) => l.id !== lane.id)
  const [target, setTarget] = useState(others[0]?.id)
  const [error, setError] = useState<string | null>(null)
  const submit = async () => {
    try {
      await del(`/lanes/${lane.id}?move_to=${target}`)
      qc.invalidateQueries({ queryKey: ['issues'] })
      onDone()
      onClose()
    } catch (e) {
      setError(errorText(t, e))
    }
  }
  return (
    <Modal title={`${t('settings.deleteLane')}: ${lane.name}`} onClose={onClose}>
      <div className="stack">
        <Field label={t('settings.moveIssuesTo')}>
          <Select
            ariaLabel={t('settings.moveIssuesTo')}
            value={String(target)}
            onChange={(v) => setTarget(Number(v))}
            options={others.map((l) => ({ value: String(l.id), label: l.name, icon: <StatusDot tone={laneTone(l, lanes)} /> }))}
          />
        </Field>
        <ErrorNote error={error} />
        <div className="row-end">
          <button className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-danger" onClick={submit}>{t('app.delete')}</button>
        </div>
      </div>
    </Modal>
  )
}

const ROLES: Role[] = ['owner', 'member', 'viewer']

function Members({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const qc = useQueryClient()
  const me = useMeData()
  const users = useQuery({ queryKey: ['users'], queryFn: () => get<User[]>('/users'), enabled: canManage })
  const [addId, setAddId] = useState('')
  const [addRole, setAddRole] = useState<Role>('member')
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['project', data.project.key] })
  }
  const setRole = async (userId: number, role: Role) => {
    try {
      await put(`/projects/${data.project.key}/members/${userId}`, { role })
      refresh()
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }
  const remove = async (userId: number) => {
    const name = data.members.find((m) => m.user_id === userId)?.name ?? ''
    const ok = await confirmDialog({ title: t('settings.removeMemberTitle', { name }), confirmLabel: t('app.remove'), danger: true })
    if (!ok) return
    try {
      await del(`/projects/${data.project.key}/members/${userId}`)
      refresh()
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }
  const candidates = (users.data ?? []).filter((u) => u.is_active && !data.members.some((m) => m.user_id === u.id))

  return (
    <section className="card-section">
      <h2>{t('settings.members')}</h2>
      <table className="table">
        <tbody>
          {data.members.map((m) => (
            <tr key={m.user_id} className={m.is_active ? '' : 'inactive'}>
              <td className="cell-user"><Avatar id={m.user_id} name={m.name} size={26} /><div><div>{m.name}</div><div className="muted small">@{m.username} · {m.email}</div></div></td>
              <td style={{ width: 150, textAlign: 'right' }}>
                <Picker
                  className="pill"
                  align="right"
                  width={280}
                  ariaLabel={t('settings.role')}
                  disabled={!canManage || (m.user_id === me.user.id && !me.user.is_admin)}
                  value={m.role}
                  onChange={(v) => setRole(m.user_id, v as Role)}
                  options={ROLES.map((r) => ({ value: r, label: t(`role.${r}`), hint: t(`role.${r}Hint`) }))}
                >
                  <span className="label">{t(`role.${m.role}`)}</span><span className="caret"><IconChevronDown /></span>
                </Picker>
              </td>
              <td style={{ width: 40 }}>
                {canManage && (m.user_id !== me.user.id || me.user.is_admin) && <button className="icon-btn danger" title={t('app.remove')} onClick={() => remove(m.user_id)}><IconTrash /></button>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {canManage && candidates.length > 0 && (
        <form className="inline-form" onSubmit={(e) => { e.preventDefault(); if (addId) { setRole(Number(addId), addRole); setAddId('') } }}>
          <Select
            size="sm"
            className="w-wide"
            ariaLabel={t('settings.addMember')}
            placeholder={`${t('settings.addMember')} …`}
            value={addId}
            onChange={setAddId}
            width={300}
            options={candidates.map((u) => ({ value: String(u.id), label: u.name, hint: '@' + u.username, icon: <Avatar id={u.id} name={u.name} size={20} /> }))}
          />
          <Select
            size="sm"
            ariaLabel={t('settings.role')}
            value={addRole}
            onChange={(v) => setAddRole(v as Role)}
            options={ROLES.map((r) => ({ value: r, label: t(`role.${r}`) }))}
          />
          <button className="btn btn-sm" disabled={!addId}>{t('app.add')}</button>
        </form>
      )}
      <div className="role-hints">{ROLES.map((r) => <div key={r}><strong>{t(`role.${r}`)}</strong>{t(`role.${r}Hint`)}</div>)}</div>
    </section>
  )
}

function Danger({ data }: { data: ProjectData }) {
  const t = useT()
  const me = useMeData()
  const qc = useQueryClient()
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
    if (!ok) return
    try {
      await del(`/projects/${data.project.key}`)
      localStorage.removeItem('lastProject')
      await qc.invalidateQueries({ queryKey: ['me'] })
      navigate('/')
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }
  return (
    <section className="card-section danger-zone">
      <h2>{t('settings.dangerZone')}</h2>
      <p>{t('settings.deleteProjectMessage')}</p>
      <button className="btn btn-danger" onClick={remove}>{t('settings.deleteProject')}</button>
    </section>
  )
}

// ---------- versions ----------

function Versions({ data }: { data: ProjectData }) {
  const t = useT()
  const qc = useQueryClient()
  const issues = useIssues(data.project.key)
  const canEdit = data.project.role !== 'viewer'
  const canDelete = data.project.role === 'owner'
  const [name, setName] = useState('')
  const [date, setDate] = useState('')
  const refresh = () => qc.invalidateQueries({ queryKey: ['project', data.project.key] })

  const save = async (v: Version, body: Partial<Version>) => {
    try {
      await patch(`/versions/${v.id}`, body)
      refresh()
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }
  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    try {
      await post(`/projects/${data.project.key}/versions`, { name: name.trim(), release_date: date || null })
      setName('')
      setDate('')
      refresh()
    } catch (err) {
      toast(errorText(t, err), 'err')
    }
  }
  const remove = async (v: Version) => {
    const ok = await confirmDialog({ title: t('version.deleteTitle', { name: v.name }), message: t('version.deleteMessage'), confirmLabel: t('app.delete'), danger: true })
    if (!ok) return
    try {
      await del(`/versions/${v.id}`)
      refresh()
      qc.invalidateQueries({ queryKey: ['issues', data.project.key] })
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }
  const count = (id: number) => (issues.data ?? []).filter((i) => i.version_id === id).length
  const sorted = [...data.versions].sort((a, b) => Number(a.released) - Number(b.released))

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
            <VersionRow key={v.id} v={v} count={count(v.id)} canEdit={canEdit} canDelete={canDelete} onSave={(b) => save(v, b)} onDelete={() => remove(v)} />
          ))}
        </div>
      )}
      {canEdit && (
        <form className="inline-form" onSubmit={add}>
          <input className="input input-sm" placeholder={t('version.name')} value={name} onChange={(e) => setName(e.target.value)} />
          <input className="input input-sm" type="date" style={{ maxWidth: 170 }} aria-label={t('version.releaseDate')} value={date} onChange={(e) => setDate(e.target.value)} />
          <button className="btn btn-sm" disabled={!name.trim()}>{t('version.add')}</button>
        </form>
      )}
    </section>
  )
}

function VersionRow({ v, count, canEdit, canDelete, onSave, onDelete }: { v: Version; count: number; canEdit: boolean; canDelete: boolean; onSave: (b: Partial<Version>) => void; onDelete: () => void }) {
  const t = useT()
  const lang = useLang()
  const [name, setName] = useState(v.name)
  useEffect(() => setName(v.name), [v.name])
  return (
    <div className={`version-row ${v.released ? 'released' : ''}`}>
      <span className="row-gap" style={{ gap: 8, minWidth: 0 }}>
        <span className="muted"><IconTag /></span>
        <input className="input input-sm" disabled={!canEdit} value={name} aria-label={t('version.name')}
          onChange={(e) => setName(e.target.value)}
          onBlur={() => { if (name.trim() && name !== v.name) onSave({ name: name.trim() }); else setName(v.name) }}
          onKeyDown={(e) => e.key === 'Enter' && (e.target as HTMLInputElement).blur()} />
      </span>
      <input className="input input-sm v-date" type="date" disabled={!canEdit} value={v.release_date ?? ''} title={formatDate(v.release_date, lang)} aria-label={t('version.releaseDate')}
        onChange={(e) => onSave({ release_date: e.target.value || null })} />
      <label className="check"><input type="checkbox" disabled={!canEdit} checked={v.released} onChange={(e) => onSave({ released: e.target.checked })} /> {t('version.released')}</label>
      <span className="muted small v-count">{t('version.issues', { n: count })}</span>
      {canDelete ? <button className="icon-btn danger" title={t('app.delete')} onClick={onDelete}><IconTrash /></button> : <span />}
    </div>
  )
}
