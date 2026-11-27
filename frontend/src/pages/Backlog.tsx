import { BlockedBadge } from '../features/links/BlockedBadge'
import { useBlockedMap } from '../features/links/hooks'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router'
import { DragDropContext, Draggable, Droppable, type DropResult } from '@hello-pangea/dnd'
import { useQueryClient } from '@tanstack/react-query'
import { del, patch, post, type Estimation, type Issue, type Lane, type Member, type ProjectData, type Sprint, type Version } from '../api'
import { byRank, neighbours, useIssues, useMeData, useMoveIssue, useProject, useProjectEvents } from '../hooks'
import { errorText, useT } from '../i18n'
import { Select } from '../components/Picker'
import { applyFilter, CreateIssueModal, FilterBar, QuickAdd, sanitizeFilter, useFilter } from '../components/IssueBits'
import { EstimateChip, VersionChip } from '../components/Fields'
import { Avatar, Empty, ErrorNote, Field, formatEstimate, IconChevron, IconPlus, laneTone, sumEstimates, ListSkeleton, memberName, Modal, PriorityIcon, StatusDot, toast } from '../components/ui'
import { confirmDialog } from '../components/Dialog'
import { SubtaskProgress } from '../components/IssueBits'
import { SprintMeta } from './Board'

export default function BacklogRoute() {
  const { key = '' } = useParams()
  return <Backlog key={key.toUpperCase()} />
}

function Backlog() {
  const { key = '' } = useParams()
  const projectKey = key.toUpperCase()
  const t = useT()
  const me = useMeData()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const [, setParams] = useSearchParams()
  const project = useProject(projectKey)
  const issues = useIssues(projectKey)
  const move = useMoveIssue(projectKey)
  const [filter, setFilter] = useFilter(`filter:backlog:${projectKey}`)
  const [creating, setCreating] = useState(false)
  const [sprintModal, setSprintModal] = useState<{ sprint: Sprint; mode: 'edit' | 'start' } | null>(null)
  const [completing, setCompleting] = useState<Sprint | null>(null)
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())

  useProjectEvents(projectKey, useCallback(() => navigate('/'), [navigate]))

  const data = project.data
  const blocked = useBlockedMap(projectKey, issues.data, data?.lanes)
  const canEditEarly = !!data && data.project.role !== 'viewer'
  useEffect(() => {
    if (!data) return
    const clean = sanitizeFilter(filter, data.members, data.versions)
    if (clean !== filter) setFilter(clean)
  }, [data, filter, setFilter])
  useEffect(() => {
    const h = () => { if (canEditEarly) setCreating(true) }
    window.addEventListener('kanban:create', h)
    return () => window.removeEventListener('kanban:create', h)
  }, [canEditEarly])
  const lanes = data?.lanes ?? []
  const doneLanes = useMemo(() => new Set(lanes.filter((l) => l.is_done).map((l) => l.id)), [lanes])
  const useSprints = !!data?.project.use_sprints
  const openSprints = useMemo(() => (data?.sprints ?? []).filter((s) => s.state !== 'closed'), [data?.sprints])

  const topLevel = useMemo(() => (issues.data ?? []).filter((i) => i.parent_id === null), [issues.data])
  const visible = useMemo(() => applyFilter(topLevel, filter, me.user.id), [topLevel, filter, me.user.id])

  // section id → issues
  const sections = useMemo(() => {
    const m = new Map<string, Issue[]>()
    if (useSprints) {
      for (const s of openSprints) m.set(`sprint-${s.id}`, visible.filter((i) => i.sprint_id === s.id).sort(byRank))
      m.set('backlog', visible.filter((i) => (i.sprint_id === null || !openSprints.some((s) => s.id === i.sprint_id)) && !doneLanes.has(i.lane_id)).sort(byRank))
    } else {
      m.set('backlog', visible.filter((i) => !doneLanes.has(i.lane_id)).sort(byRank))
    }
    return m
  }, [visible, useSprints, openSprints, doneLanes])

  if (project.isError) return <div className="page"><Empty>{errorText(t, project.error)}</Empty></div>
  if (!data || !issues.data) return <ListSkeleton />

  const canEdit = data.project.role !== 'viewer'
  const hasActive = openSprints.some((s) => s.state === 'active')
  const open = (i: Issue) => setParams({ issue: i.key })

  const onDragEnd = (r: DropResult) => {
    if (!r.destination || !canEdit) return
    const issue = topLevel.find((i) => i.key === r.draggableId)
    if (!issue) return
    if (r.source.droppableId === r.destination.droppableId && r.source.index === r.destination.index) return
    const destId = r.destination.droppableId
    const list = (sections.get(destId) ?? []).filter((i) => i.id !== issue.id)
    const { prev, next } = neighbours(list, r.destination.index)
    const args: Parameters<typeof move.mutate>[0] = { issue, prev, next }
    if (useSprints) args.sprint_id = destId === 'backlog' ? null : Number(destId.replace('sprint-', ''))
    move.mutate(args, { onError: (e) => toast(errorText(t, e), 'err') })
  }

  const createSprint = async () => {
    try {
      await post(`/projects/${projectKey}/sprints`, { name: '' })
      qc.invalidateQueries({ queryKey: ['project', projectKey] })
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  const deleteSprint = async (s: Sprint) => {
    const ok = await confirmDialog({ title: t('backlog.deleteSprintTitle'), message: t('backlog.deleteSprintConfirm'), confirmLabel: t('app.delete'), danger: true })
    if (!ok) return
    try {
      await del(`/sprints/${s.id}`)
      qc.invalidateQueries({ queryKey: ['project', projectKey] })
      qc.invalidateQueries({ queryKey: ['issues', projectKey] })
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  const toggle = (id: string) => {
    const n = new Set(collapsed)
    if (n.has(id)) n.delete(id)
    else n.add(id)
    setCollapsed(n)
  }

  return (
    <div className="page">
      <header className="page-head">
        <div>
          <div className="crumb">{data.project.name}</div>
          <h1>{t('backlog.title')}</h1>
        </div>
        <div className="head-actions">
          {!canEdit && <span className="badge">{t('app.readonly')}</span>}
          {canEdit && useSprints && <button className="btn" onClick={createSprint} title={t('backlog.createSprint')}><IconPlus /> <span className="btn-label">{t('backlog.createSprint')}</span></button>}
          {canEdit && <button className="btn btn-primary" onClick={() => setCreating(true)} title={`${t('issue.new')} (C)`}><IconPlus /> <span className="btn-label">{t('issue.new')}</span> <kbd>C</kbd></button>}
        </div>
      </header>

      {!useSprints && <p className="muted small hint-line">{t('backlog.noSprintsHint')}</p>}

      <FilterBar filter={filter} onChange={setFilter} members={data.members} versions={data.versions} shown={visible.length} total={topLevel.length} />

      <DragDropContext onDragEnd={onDragEnd}>
        <div className="backlog">
          {useSprints && openSprints.map((s) => {
            const id = `sprint-${s.id}`
            const list = sections.get(id) ?? []
            return (
              <BacklogSection
                blocked={blocked}
                key={id}
                id={id}
                active={s.state === 'active'}
                collapsed={collapsed.has(id)}
                onToggle={() => toggle(id)}
                title={<SprintTitle sprint={s} issues={(issues.data ?? []).filter((i) => i.sprint_id === s.id && i.parent_id === null)} doneLanes={doneLanes} estimation={data.project.estimation} />}
                actions={canEdit && (
                  <>
                    {s.state === 'planned' && (
                      <button className="btn btn-sm" disabled={hasActive} title={hasActive ? t('backlog.otherActive') : undefined} onClick={() => setSprintModal({ sprint: s, mode: 'start' })}>
                        {t('backlog.startSprint')}
                      </button>
                    )}
                    {s.state === 'active' && <button className="btn btn-sm btn-primary" onClick={() => setCompleting(s)}>{t('backlog.completeSprint')}</button>}
                    <button className="btn btn-sm btn-ghost" onClick={() => setSprintModal({ sprint: s, mode: 'edit' })}>{t('app.edit')}</button>
                    {s.state === 'planned' && <button className="btn btn-sm btn-ghost" onClick={() => deleteSprint(s)}>{t('app.delete')}</button>}
                  </>
                )}
                issues={list}
                lanes={lanes}
                members={data.members}
                versions={data.versions}
                estimation={data.project.estimation}
                onOpen={open}
                canEdit={canEdit}
                emptyText={t('backlog.sprintEmpty')}
                quickAdd={canEdit ? <QuickAdd projectKey={projectKey} defaults={{ sprint_id: s.id }} /> : null}
              />
            )
          })}
          <BacklogSection
            blocked={blocked}
            id="backlog"
            collapsed={collapsed.has('backlog')}
            onToggle={() => toggle('backlog')}
            title={<span className="section-name">{t('backlog.title')}</span>}
            count={(sections.get('backlog') ?? []).length}
            issues={sections.get('backlog') ?? []}
            lanes={lanes}
            members={data.members}
            versions={data.versions}
            estimation={data.project.estimation}
            showSum
            onOpen={open}
            canEdit={canEdit}
            emptyText={t('backlog.empty')}
            quickAdd={canEdit ? <QuickAdd projectKey={projectKey} defaults={{ sprint_id: null }} /> : null}
          />
        </div>
      </DragDropContext>

      {creating && <CreateIssueModal data={data} defaults={{ sprint_id: null }} onClose={() => setCreating(false)} />}
      {sprintModal && <SprintModal {...sprintModal} projectKey={projectKey} onClose={() => setSprintModal(null)} />}
      {completing && <CompleteSprintModal sprint={completing} data={data} issues={issues.data} onClose={() => setCompleting(null)} />}
    </div>
  )
}

function SprintTitle({ sprint, issues, doneLanes, estimation }: { sprint: Sprint; issues: Issue[]; doneLanes: Set<number>; estimation: Estimation }) {
  const t = useT()
  const doneIssues = issues.filter((i) => doneLanes.has(i.lane_id))
  const done = doneIssues.length
  const total = issues.length
  return (
    <span className="stack-sm bl-title-block" style={{ gap: 0 }}>
      <span className="sprint-title">
        <span className="section-name">{sprint.name}</span>
        <span className={`badge ${sprint.state === 'active' ? 'badge-active badge-live' : ''}`}>{sprint.state === 'active' ? t('backlog.active') : t('backlog.planned')}</span>
      </span>
      {(sprint.end_date || sprint.goal || total > 0) && <SprintMeta sprint={sprint} done={done} total={total} estDone={sumEstimates(doneIssues)} estTotal={sumEstimates(issues)} estimation={estimation} />}
    </span>
  )
}

function BacklogSection(props: {
  id: string
  active?: boolean
  title: React.ReactNode
  count?: number
  actions?: React.ReactNode
  issues: Issue[]
  lanes: Lane[]
  members: Member[]
  versions: Version[]
  estimation: Estimation
  showSum?: boolean
  blocked?: Map<number, string[]>
  onOpen: (i: Issue) => void
  canEdit: boolean
  emptyText: string
  quickAdd: React.ReactNode
  collapsed: boolean
  onToggle: () => void
}) {
  const t = useT()
  return (
    <section className={`bl-section ${props.active ? 'is-active' : ''}`}>
      <div className="bl-head">
        <button className={`icon-btn chevron ${props.collapsed ? 'closed' : ''}`} onClick={props.onToggle}><IconChevron /></button>
        {props.title}
        {props.count !== undefined && <span className="muted small">{t('backlog.issues', { n: props.count })}</span>}
        {props.showSum && props.estimation !== 'none' && sumEstimates(props.issues) > 0 && (
          <span className="section-sum" title={t('est.sum')}>· {formatEstimate(sumEstimates(props.issues), props.estimation)}</span>
        )}
        <span className="bl-actions">{props.actions}</span>
      </div>
      {!props.collapsed && (
        <Droppable droppableId={props.id} isDropDisabled={!props.canEdit}>
          {(dp, snap) => (
            <div ref={dp.innerRef} {...dp.droppableProps} className={`bl-list ${snap.isDraggingOver ? 'drop-over' : ''}`}>
              {props.issues.map((issue, idx) => (
                <Draggable key={issue.key} draggableId={issue.key} index={idx} isDragDisabled={!props.canEdit}>
                  {(p, s) => (
                    <div ref={p.innerRef} {...p.draggableProps} {...p.dragHandleProps} style={p.draggableProps.style}
                      className={`bl-row ${s.isDragging ? 'dragging' : ''}`} onClick={() => props.onOpen(issue)}
                      onKeyDown={(e) => { if (e.key === 'Enter') props.onOpen(issue) }}>
                      <PriorityIcon p={issue.priority} />
                      <span className="issue-key">{issue.key}</span>
                      <span className="bl-title">{issue.title}</span>
                      <BlockedBadge blockedBy={props.blocked?.get(issue.id)} />
                      <VersionChip version={props.versions.find((v) => v.id === issue.version_id)} />
                      <EstimateChip value={issue.estimate} mode={props.estimation} />
                      <span className="chip" style={{ background: 'none', padding: 0 }}><SubtaskProgress done={issue.subtask_done} total={issue.subtask_count} /></span>
                      <LanePill lane={props.lanes.find((l) => l.id === issue.lane_id)} lanes={props.lanes} />
                      <Avatar id={issue.assignee_id} name={memberName(props.members, issue.assignee_id)} size={22} />
                    </div>
                  )}
                </Draggable>
              ))}
              {dp.placeholder}
              {props.issues.length === 0 && !snap.isDraggingOver && <div className="bl-empty">{props.emptyText}</div>}
            </div>
          )}
        </Droppable>
      )}
      {!props.collapsed && props.quickAdd && <div className="bl-quick">{props.quickAdd}</div>}
    </section>
  )
}

export function LanePill({ lane, lanes }: { lane?: Lane; lanes: Lane[] }) {
  if (!lane) return null
  return <span className="lane-pill"><StatusDot tone={laneTone(lane, lanes)} />{lane.name}</span>
}

function addDays(d: Date, n: number) {
  const x = new Date(d)
  x.setDate(x.getDate() + n)
  return x.toISOString().slice(0, 10)
}

function SprintModal({ sprint, mode, projectKey, onClose }: { sprint: Sprint; mode: 'edit' | 'start'; projectKey: string; onClose: () => void }) {
  const t = useT()
  const qc = useQueryClient()
  const [f, setF] = useState({
    name: sprint.name,
    goal: sprint.goal,
    start_date: sprint.start_date ?? (mode === 'start' ? addDays(new Date(), 0) : ''),
    end_date: sprint.end_date ?? (mode === 'start' ? addDays(new Date(), 14) : ''),
  })
  const [error, setError] = useState<string | null>(null)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    try {
      await patch(`/sprints/${sprint.id}`, { name: f.name, goal: f.goal, start_date: f.start_date || null, end_date: f.end_date || null })
      if (mode === 'start') await post(`/sprints/${sprint.id}/start`, { start_date: f.start_date || null, end_date: f.end_date || null })
      qc.invalidateQueries({ queryKey: ['project', projectKey] })
      onClose()
    } catch (err) {
      setError(errorText(t, err))
    }
  }
  return (
    <Modal title={mode === 'start' ? t('backlog.startSprint') : t('backlog.editSprint')} onClose={onClose}>
      <form className="stack" onSubmit={submit}>
        <Field label={t('backlog.sprintName')}><input className="input" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required /></Field>
        <Field label={t('backlog.sprintGoal')}><textarea className="input" rows={2} value={f.goal} onChange={(e) => setF({ ...f, goal: e.target.value })} /></Field>
        <div className="grid2">
          <Field label={t('backlog.startDate')}><input className="input" type="date" value={f.start_date} onChange={(e) => setF({ ...f, start_date: e.target.value })} /></Field>
          <Field label={t('backlog.endDate')}><input className="input" type="date" value={f.end_date} onChange={(e) => setF({ ...f, end_date: e.target.value })} /></Field>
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

function CompleteSprintModal({ sprint, data, issues, onClose }: { sprint: Sprint; data: ProjectData; issues: Issue[]; onClose: () => void }) {
  const t = useT()
  const qc = useQueryClient()
  const done = new Set(data.lanes.filter((l) => l.is_done).map((l) => l.id))
  const inSprint = issues.filter((i) => i.sprint_id === sprint.id)
  const doneCount = inSprint.filter((i) => done.has(i.lane_id)).length
  const planned = data.sprints.filter((s) => s.state === 'planned')
  const [target, setTarget] = useState('')
  const [error, setError] = useState<string | null>(null)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    try {
      await post(`/sprints/${sprint.id}/complete`, { move_to: target ? Number(target) : null })
      qc.invalidateQueries({ queryKey: ['project', data.project.key] })
      qc.invalidateQueries({ queryKey: ['issues', data.project.key] })
      onClose()
    } catch (err) {
      setError(errorText(t, err))
    }
  }
  return (
    <Modal title={t('backlog.completeTitle', { name: sprint.name })} onClose={onClose}>
      <form className="stack" onSubmit={submit}>
        <p>{t('backlog.completeInfo', { done: doneCount, open: inSprint.length - doneCount })}</p>
        {inSprint.length - doneCount > 0 && (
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
