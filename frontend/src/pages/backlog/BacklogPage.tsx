import { useEffect, useMemo, useState } from 'react'
import { flushSync } from 'react-dom'
import { useQueryClient } from '@tanstack/react-query'
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { DragDropContext, type BeforeCapture, type DragStart, type DropResult } from '@hello-pangea/dnd'
import { endPanelDrag, startPanelDrag } from '../../features/panel-drop/panelDrop'
import { createSprint, deleteSprint, qk, type Estimation, type Issue, type Sprint } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { confirmDetach, detachSubtask } from '../../components/issue/detachSubtask'
import { FilterBar } from '../../components/issue/FilterBar'
import { LazyCreateIssueModal } from '../../components/issue/LazyCreateIssueModal'
import { QuickAdd } from '../../components/issue/QuickAdd'
import { useCreateIssueDialog } from '../../components/issue/useCreateIssueShortcut'
import { useDropMissingEpic, useIssueFilter } from '../../components/issue/useIssueFilter'
import { SprintMeta } from '../../components/sprint/SprintMeta'
import { confirmJoinActiveSprint, joinsActiveSprint } from '../../components/sprint/joinActiveSprint'
import { Empty, IconPlus, IconSub, ListSkeleton, toast } from '../../components/ui'
import { useBlockedMap } from '../../features/links/hooks'
import { useInvalidate, useIssues, useIssuesWithClosed, useMeData, useMoveIssue, useProject, useProjectEvents, useRun, type MoveArgs } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { sumEstimates } from '../../lib/estimates'
import { epicIndex } from '../../lib/epics'
import { applyFilter, isFiltered, showsEpics } from '../../lib/filters'
import { localRank } from '../../lib/ranking'
import { doneLaneIds } from '../../lib/lanes'
import { BacklogSection } from './BacklogSection'
import { BACKLOG, buildSections, flatRows, resolveDrop, sectionSprintId, sprintSectionId, subtasksByParent } from './sections'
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
  const qc = useQueryClient()
  const data = project.data
  const [filter, setFilter] = useIssueFilter(`filter:backlog:${projectKey}`, data)
  // Status "open" (default) hides done issues in the backlog; any other status filter shows them,
  // including those of closed sprints (where most finished work lives, e.g. after a Jira import).
  const includeDone = (filter.status ?? 'open') !== 'open'
  const current = useIssues(projectKey)
  const withClosed = useIssuesWithClosed(includeDone ? projectKey : undefined)
  const fetched = includeDone && withClosed.data ? withClosed : current
  const issuesKey = includeDone && withClosed.data ? qk.issuesWithClosed(projectKey) : qk.issues(projectKey)
  // A subtask dropped outside its parent shows at the drop position while the detach dialog is open
  // and until the server's data has it there (this client only; cancelling puts it back).
  const [detaching, setDetaching] = useState<Detaching | null>(null)
  const issues = useMemo(() => ({ data: fetched.data && detaching ? withDetached(fetched.data, detaching, doneLaneIds(project.data?.lanes ?? [])) : fetched.data }), [fetched.data, detaching, project.data?.lanes])
  const canEdit = !!data && data.project.role !== 'viewer'
  const [creating, setCreating] = useCreateIssueDialog(canEdit)
  const [sprintModal, setSprintModal] = useState<{ sprint: Sprint; mode: 'edit' | 'start' } | null>(null)
  const [completing, setCompleting] = useState<Sprint | null>(null)
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set())
  const [expanded, setExpanded] = useExpanded(projectKey)
  // An expanded parent being dragged hides its subtasks, so it moves as one block.
  const [dragParent, setDragParent] = useState<number | null>(null)

  useProjectEvents(projectKey, () => navigate('/'))
  const blocked = useBlockedMap(projectKey, current.data, data?.lanes)

  const doneLanes = useMemo(() => doneLaneIds(data?.lanes ?? []), [data?.lanes])
  const useSprints = !!data?.project.use_sprints
  const support = !!data?.project.is_support
  const withEpics = showsEpics(filter, support)
  const openSprints = useMemo(() => (data?.sprints ?? []).filter((s) => s.state !== 'closed'), [data?.sprints])
  // Issues of closed sprints are shown (done filter) but stay where they are: moving them would rewrite sprint history.
  const pinned = useMemo(() => {
    const closed = new Set((data?.sprints ?? []).filter((s) => s.state === 'closed').map((s) => s.id))
    return new Set((issues.data ?? []).filter((i) => i.sprint_id !== null && closed.has(i.sprint_id)).map((i) => i.id))
  }, [data?.sprints, issues.data])
  // Subtasks are listed under their parent (indented, when expanded), never as rows of their own.
  const epics = useMemo(() => epicIndex(issues.data ?? [], data?.issue_types ?? []), [issues.data, data?.issue_types])
  useDropMissingEpic(filter, setFilter, issues.data && data && (!includeDone || withClosed.data) ? epics.epics : undefined)
  // Epics are listed on request, on support boards by default (they never join a sprint; the roadmap
  // is their place).
  const topLevel = useMemo(() => (issues.data ?? []).filter((i) => i.parent_id === null && (withEpics || !epics.isEpic(i))), [issues.data, withEpics, epics])
  const subs = useMemo(() => subtasksByParent(issues.data ?? []), [issues.data])
  // Filters (other than the default "open" status) also search subtasks: a hit shows up under its
  // parent, which is listed even if it doesn't match itself. Done subtasks count unless the status filter says otherwise.
  // The epic alone doesn't search subtasks (they inherit their parent's, so every one would match and unfold), nor does "Show epics".
  const subHits = useMemo(() => {
    if (!isFiltered({ ...filter, status: 'open', epic: 'all', showEpics: undefined })) return new Set<number>()
    const subFilter = (filter.status ?? 'open') === 'open' ? { ...filter, status: 'all' } : filter
    const all = (issues.data ?? []).filter((i) => i.parent_id !== null)
    return new Set(applyFilter(all, subFilter, me.user.id, { doneLanes, blocked, epicOf: epics.epicOf }).map((i) => i.id))
  }, [issues.data, filter, me.user.id, doneLanes, blocked, epics])
  const visible = useMemo(() => {
    const own = new Set(applyFilter(topLevel, filter, me.user.id, { doneLanes, blocked, epicOf: epics.epicOf }).map((i) => i.id))
    const parents = new Set((issues.data ?? []).filter((i) => subHits.has(i.id)).map((i) => i.parent_id))
    return topLevel.filter((i) => own.has(i.id) || parents.has(i.id))
  }, [topLevel, issues.data, filter, me.user.id, doneLanes, blocked, subHits, epics])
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

  const rowsOf = (sectionId: string) => flatRows(sections.get(sectionId) ?? [], subs, expanded, dragParent, subHits)
  const parentsWithSubs = topLevel.filter((i) => subs.has(i.id))
  const allExpanded = parentsWithSubs.length > 0 && parentsWithSubs.every((i) => expanded.has(i.id))
  const expand = (id: number) => {
    const n = new Set(expanded)
    if (n.has(id)) n.delete(id)
    else n.add(id)
    setExpanded(n)
  }

  const onBeforeCapture = (b: BeforeCapture) => {
    const parent = topLevel.find((i) => i.key === b.draggableId)
    if (parent && expanded.has(parent.id) && subs.has(parent.id)) flushSync(() => setDragParent(parent.id))
  }

  // a row let go over the open issue's panel goes into the section under it (or nowhere), not into a list
  const onDragStart = (s: DragStart) => startPanelDrag((issues.data ?? []).find((i) => i.key === s.draggableId), s.mode)
  const onDragEnd = async (r: DropResult) => {
    setDragParent(null)
    if (endPanelDrag(r.reason === 'DROP') || !r.destination || !canEdit) return
    const issue = (issues.data ?? []).find((i) => i.key === r.draggableId)
    if (!issue || pinned.has(issue.id)) return
    if (r.source.droppableId === r.destination.droppableId && r.source.index === r.destination.index) return
    const destId = r.destination.droppableId
    const rows = rowsOf(destId).filter((x) => x.issue.id !== issue.id)
    const drop = resolveDrop(rows, r.destination.index, issue, destId === r.source.droppableId)
    const onError = (e: unknown) => toast(errorText(t, e), 'err')
    if (drop.kind === 'reorder') {
      move.mutate({ issue, prev: drop.prev, next: drop.next }, { onError })
      return
    }
    const sprint = useSprints ? sectionSprintId(destId) : undefined
    if (sprint != null && epics.isEpic(issue)) return toast(t('err.epic_sprint'), 'err') // epics never join a sprint (shown with "Show epics")
    const joining = sprint === undefined ? null : joinsActiveSprint(openSprints, issue.sprint_id, sprint)
    if (drop.kind === 'detach') {
      // A subtask dragged out of its parent's block becomes an issue of its own there. It shows at
      // the drop position right away (only here) and goes back if the dialog is cancelled.
      const parentKey = issue.parent_key ?? ''
      const epic = epics.epicOf(issue)
      setDetaching({ id: issue.id, parentId: issue.parent_id!, rank: localRank(issues.data ?? [], issue, drop.prev, drop.next), sprint, epic })
      if (!(await confirmDetach(t, issue.key, parentKey, joining))) return setDetaching(null)
      const res = await run(() => detachSubtask(issue.key, parentKey, sprint, epic))
      if (res.ok) {
        toast(t('issue.detached', { key: issue.key }))
        try {
          await move.mutateAsync({ issue: { ...issue, parent_id: null }, prev: drop.prev, next: drop.next })
        } catch (e) {
          onError(e)
        }
        invalidate.issueChanged(projectKey, issue.key, parentKey)
        const epicKey = epics.epicFor.get(issue.id)?.key
        if (epicKey) invalidate.issue(epicKey) // a new direct member
        await qc.refetchQueries({ queryKey: issuesKey, exact: true })
      }
      setDetaching(null)
      return
    }
    const args: MoveArgs = { issue, prev: drop.prev, next: drop.next }
    if (sprint !== undefined) {
      args.sprint_id = sprint
      if (joining && !(await confirmJoinActiveSprint(t, joining))) return
    }
    move.mutate(args, { onError })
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

  const common = { blocked, lanes: data.lanes, members: data.members, versions: data.versions, labels: data.labels, types: data.issue_types, estimation: data.project.estimation, onOpen: open, canEdit, muteDone: includeDone, pinned, expanded, onExpand: expand, epics: epics.epicFor }

  return (
    <div className="page page-backlog">
      <header className="page-head">
        <div>
          <div className="crumb">{data.project.name}</div>
          <h1>{t('backlog.title')}</h1>
        </div>
        <div className="head-actions">
          {parentsWithSubs.length > 0 && (
            <button className="btn btn-ghost bl-subs-toggle" aria-pressed={allExpanded} title={allExpanded ? t('backlog.hideSubtasks') : t('backlog.showSubtasks')} onClick={() => setExpanded(allExpanded ? new Set() : new Set(parentsWithSubs.map((i) => i.id)))}>
              <IconSub /> <span className="btn-label">{allExpanded ? t('backlog.hideSubtasks') : t('backlog.showSubtasks')}</span>
            </button>
          )}
          {!canEdit && <span className="badge">{t('app.readonly')}</span>}
          {canEdit && useSprints && <button className="btn" onClick={addSprint} title={t('backlog.createSprint')}><IconPlus /> <span className="btn-label">{t('backlog.createSprint')}</span></button>}
          {canEdit && <button className="btn btn-primary" onClick={() => setCreating(true)} title={`${t('issue.new')} (C)`}><IconPlus /> <span className="btn-label">{t('issue.new')}</span> <kbd>C</kbd></button>}
        </div>
      </header>

      {!useSprints && <p className="muted small hint-line">{t('backlog.noSprintsHint')}</p>}

      <FilterBar filter={filter} onChange={setFilter} members={data.members} versions={data.versions} labels={data.labels} types={data.issue_types} epics={epics.epics} epicsByDefault={support} lanes={data.lanes} shown={shown} total={total} />

      <DragDropContext onBeforeCapture={onBeforeCapture} onDragStart={onDragStart} onDragEnd={onDragEnd}>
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
                rows={rowsOf(id)}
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
            rows={rowsOf(BACKLOG)}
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

/** Parents whose subtasks are shown, remembered per project on this device. */
function useExpanded(projectKey: string): [Set<number>, (s: Set<number>) => void] {
  const storageKey = `kanban.backlog.expanded.${projectKey}`
  const [expanded, setExpanded] = useState<Set<number>>(() => {
    try {
      const v = JSON.parse(localStorage.getItem(storageKey) ?? '[]')
      return new Set(Array.isArray(v) ? v.filter((x) => typeof x === 'number') : [])
    } catch {
      return new Set()
    }
  })
  useEffect(() => {
    try {
      localStorage.setItem(storageKey, JSON.stringify([...expanded]))
    } catch {
      // storage full or blocked: the state just isn't remembered
    }
  }, [storageKey, expanded])
  return [expanded, setExpanded]
}

interface Detaching {
  id: number
  parentId: number
  rank: number
  /** new sprint, undefined: unchanged */
  sprint: number | null | undefined
  /** the parent's epic, which the issue keeps */
  epic: number | null
}

/** The issue list as if the subtask were already detached (and its parent had one subtask less). */
function withDetached(list: Issue[], d: Detaching, doneLanes: Set<number>): Issue[] {
  const sub = list.find((i) => i.id === d.id)
  const stillSub = sub?.parent_id === d.parentId
  const done = !!sub && doneLanes.has(sub.lane_id)
  return list.map((i) => {
    if (i.id === d.id) return { ...i, parent_id: null, parent_key: null, rank: d.rank, sprint_id: d.sprint === undefined ? i.sprint_id : d.sprint, epic_id: d.epic ?? i.epic_id }
    if (stillSub && i.id === d.parentId) return { ...i, subtask_count: i.subtask_count - 1, subtask_done: i.subtask_done - (done ? 1 : 0) }
    return i
  })
}
