import { useMemo, useState } from 'react'
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { DragDropContext, type DropResult } from '@hello-pangea/dnd'
import { createSprint, deleteSprint, type Estimation, type Issue, type Sprint } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { FilterBar } from '../../components/issue/FilterBar'
import { LazyCreateIssueModal } from '../../components/issue/LazyCreateIssueModal'
import { QuickAdd } from '../../components/issue/QuickAdd'
import { useCreateIssueDialog } from '../../components/issue/useCreateIssueShortcut'
import { useIssueFilter } from '../../components/issue/useIssueFilter'
import { SprintMeta } from '../../components/sprint/SprintMeta'
import { confirmJoinActiveSprint, joinsActiveSprint } from '../../components/sprint/joinActiveSprint'
import { Empty, IconPlus, ListSkeleton, toast } from '../../components/ui'
import { useBlockedMap } from '../../features/links/hooks'
import { useInvalidate, useIssues, useIssuesWithClosed, useMeData, useMoveIssue, useProject, useProjectEvents, useRun, type MoveArgs } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { sumEstimates } from '../../lib/estimates'
import { applyFilter } from '../../lib/filters'
import { doneLaneIds } from '../../lib/lanes'
import { neighbours } from '../../lib/ranking'
import { BacklogSection } from './BacklogSection'
import { BACKLOG, buildSections, sectionSprintId, sprintSectionId } from './sections'
import { CompleteSprintModal, SprintModal } from './SprintModals'
import { nextPanelState } from '../../components/layout/panelHistory'

/** Remount per project so local state never leaks across projects. */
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
  const run = useRun()
  const invalidate = useInvalidate()
  const [, setParams] = useSearchParams()
  const location = useLocation()
  const project = useProject(projectKey)
  const move = useMoveIssue(projectKey)
  const data = project.data
  const [filter, setFilter] = useIssueFilter(`filter:backlog:${projectKey}`, data)
  // Status "open" (default) hides done issues in the backlog; any other status filter shows them,
  // including those of closed sprints (where most finished work lives, e.g. after a Jira import).
  const includeDone = (filter.status ?? 'open') !== 'open'
  const current = useIssues(projectKey)
  const withClosed = useIssuesWithClosed(includeDone ? projectKey : undefined)
  const issues = includeDone && withClosed.data ? withClosed : current
  const canEdit = !!data && data.project.role !== 'viewer'
  const [creating, setCreating] = useCreateIssueDialog(canEdit)
  const [sprintModal, setSprintModal] = useState<{ sprint: Sprint; mode: 'edit' | 'start' } | null>(null)
  const [completing, setCompleting] = useState<Sprint | null>(null)
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set())

  useProjectEvents(projectKey, () => navigate('/'))
  const blocked = useBlockedMap(projectKey, current.data, data?.lanes)

  const doneLanes = useMemo(() => doneLaneIds(data?.lanes ?? []), [data?.lanes])
  const useSprints = !!data?.project.use_sprints
  const openSprints = useMemo(() => (data?.sprints ?? []).filter((s) => s.state !== 'closed'), [data?.sprints])
  // Issues of closed sprints are shown (done filter) but stay where they are: moving them would rewrite sprint history.
  const pinned = useMemo(() => {
    const closed = new Set((data?.sprints ?? []).filter((s) => s.state === 'closed').map((s) => s.id))
    return new Set((issues.data ?? []).filter((i) => i.sprint_id !== null && closed.has(i.sprint_id)).map((i) => i.id))
  }, [data?.sprints, issues.data])
  // Subtasks are shown under their parent (count/progress), not as backlog rows.
  const topLevel = useMemo(() => (issues.data ?? []).filter((i) => i.parent_id === null), [issues.data])
  const visible = useMemo(() => applyFilter(topLevel, filter, me.user.id, { doneLanes, blocked }), [topLevel, filter, me.user.id, doneLanes, blocked])
  const sections = useMemo(() => buildSections(visible, openSprints, doneLanes, useSprints, includeDone), [visible, openSprints, doneLanes, useSprints, includeDone])
  // "x of y" counts what the sections show, with and without the other filters.
  const countRows = (m: Map<string, Issue[]>) => [...m.values()].reduce((n, l) => n + l.length, 0)
  const shown = countRows(sections)
  const total = useMemo(() => countRows(buildSections(topLevel, openSprints, doneLanes, useSprints, includeDone)), [topLevel, openSprints, doneLanes, useSprints, includeDone])

  if (project.isError) return <div className="page"><Empty>{errorText(t, project.error)}</Empty></div>
  if (!data || !issues.data) return <ListSkeleton />

  const hasActive = openSprints.some((s) => s.state === 'active')
  const open = (i: Issue) => setParams({ issue: i.key }, { state: nextPanelState(location.state) })
  const backlogIssues = sections.get(BACKLOG) ?? []

  const onDragEnd = async (r: DropResult) => {
    if (!r.destination || !canEdit) return
    const issue = topLevel.find((i) => i.key === r.draggableId)
    if (!issue || pinned.has(issue.id)) return
    if (r.source.droppableId === r.destination.droppableId && r.source.index === r.destination.index) return
    const destId = r.destination.droppableId
    const list = (sections.get(destId) ?? []).filter((i) => i.id !== issue.id)
    const { prev, next } = neighbours(list, r.destination.index)
    const args: MoveArgs = { issue, prev, next }
    if (useSprints) {
      args.sprint_id = sectionSprintId(destId)
      const joining = joinsActiveSprint(openSprints, issue.sprint_id, args.sprint_id)
      if (joining && !(await confirmJoinActiveSprint(t, joining))) return
    }
    move.mutate(args, { onError: (e) => toast(errorText(t, e), 'err') })
  }

  const addSprint = async () => {
    if ((await run(() => createSprint(projectKey))).ok) invalidate.project(projectKey)
  }

  const removeSprint = async (s: Sprint) => {
    const ok = await confirmDialog({ title: t('backlog.deleteSprintTitle'), message: t('backlog.deleteSprintConfirm'), confirmLabel: t('app.delete'), danger: true })
    if (!ok || !(await run(() => deleteSprint(s.id))).ok) return
    invalidate.project(projectKey)
    invalidate.issues(projectKey)
  }

  const toggle = (id: string) => {
    const n = new Set(collapsed)
    if (n.has(id)) n.delete(id)
    else n.add(id)
    setCollapsed(n)
  }

  const common = { blocked, lanes: data.lanes, members: data.members, versions: data.versions, labels: data.labels, types: data.issue_types, estimation: data.project.estimation, onOpen: open, canEdit, muteDone: includeDone, pinned }

  return (
    <div className="page page-backlog">
      <header className="page-head">
        <div>
          <div className="crumb">{data.project.name}</div>
          <h1>{t('backlog.title')}</h1>
        </div>
        <div className="head-actions">
          {!canEdit && <span className="badge">{t('app.readonly')}</span>}
          {canEdit && useSprints && <button className="btn" onClick={addSprint} title={t('backlog.createSprint')}><IconPlus /> <span className="btn-label">{t('backlog.createSprint')}</span></button>}
          {canEdit && <button className="btn btn-primary" onClick={() => setCreating(true)} title={`${t('issue.new')} (C)`}><IconPlus /> <span className="btn-label">{t('issue.new')}</span> <kbd>C</kbd></button>}
        </div>
      </header>

      {!useSprints && <p className="muted small hint-line">{t('backlog.noSprintsHint')}</p>}

      <FilterBar filter={filter} onChange={setFilter} members={data.members} versions={data.versions} labels={data.labels} types={data.issue_types} lanes={data.lanes} shown={shown} total={total} />

      <DragDropContext onDragEnd={onDragEnd}>
        <div className="backlog">
          {useSprints && openSprints.map((s) => {
            const id = sprintSectionId(s.id)
            return (
              <BacklogSection
                {...common}
                key={id}
                id={id}
                active={s.state === 'active'}
                collapsed={collapsed.has(id)}
                onToggle={() => toggle(id)}
                title={<SprintTitle sprint={s} issues={topLevel.filter((i) => i.sprint_id === s.id)} doneLanes={doneLanes} estimation={data.project.estimation} />}
                actions={canEdit && (
                  <>
                    {s.state === 'planned' && (
                      <button className="btn btn-sm" disabled={hasActive} title={hasActive ? t('backlog.otherActive') : undefined} onClick={() => setSprintModal({ sprint: s, mode: 'start' })}>
                        {t('backlog.startSprint')}
                      </button>
                    )}
                    {s.state === 'active' && <button className="btn btn-sm btn-primary" onClick={() => setCompleting(s)}>{t('backlog.completeSprint')}</button>}
                    <button className="btn btn-sm btn-ghost" onClick={() => setSprintModal({ sprint: s, mode: 'edit' })}>{t('app.edit')}</button>
                    {s.state === 'planned' && <button className="btn btn-sm btn-ghost" onClick={() => removeSprint(s)}>{t('app.delete')}</button>}
                  </>
                )}
                issues={sections.get(id) ?? []}
                emptyText={t('backlog.sprintEmpty')}
                // A running sprint gets issues only on purpose (drag & drop, with a warning), not by quick typing.
                quickAdd={canEdit && s.state !== 'active' ? <QuickAdd projectKey={projectKey} defaults={{ sprint_id: s.id }} /> : null}
              />
            )
          })}
          <BacklogSection
            {...common}
            id={BACKLOG}
            collapsed={collapsed.has(BACKLOG)}
            onToggle={() => toggle(BACKLOG)}
            title={<span className="section-name">{t('backlog.title')}</span>}
            count={backlogIssues.length}
            issues={backlogIssues}
            showSum
            emptyText={t('backlog.empty')}
            quickAdd={canEdit ? <QuickAdd projectKey={projectKey} defaults={{ sprint_id: null }} /> : null}
          />
        </div>
      </DragDropContext>

      {creating && <LazyCreateIssueModal data={data} defaults={{ sprint_id: null }} onClose={() => setCreating(false)} />}
      {sprintModal && <SprintModal {...sprintModal} projectKey={projectKey} onClose={() => setSprintModal(null)} />}
      {completing && <CompleteSprintModal sprint={completing} data={data} issues={issues.data} onClose={() => setCompleting(null)} />}
    </div>
  )
}

/** Sprint section title: name, state badge and progress (all top-level issues of the sprint, unfiltered). */
function SprintTitle({ sprint, issues, doneLanes, estimation }: { sprint: Sprint; issues: Issue[]; doneLanes: Set<number>; estimation: Estimation }) {
  const t = useT()
  const doneIssues = issues.filter((i) => doneLanes.has(i.lane_id))
  return (
    <span className="stack-sm bl-title-block" style={{ gap: 0 }}>
      <span className="sprint-title">
        <span className="section-name">{sprint.name}</span>
        <span className={`badge ${sprint.state === 'active' ? 'badge-active badge-live' : ''}`}>{sprint.state === 'active' ? t('backlog.active') : t('backlog.planned')}</span>
      </span>
      {(sprint.end_date || sprint.goal || issues.length > 0) && (
        <SprintMeta sprint={sprint} done={doneIssues.length} total={issues.length} estDone={sumEstimates(doneIssues)} estTotal={sumEstimates(issues)} estimation={estimation} />
      )}
    </span>
  )
}
