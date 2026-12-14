import { useMemo, useState } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { DragDropContext, type DragStart, type DropResult } from '@hello-pangea/dnd'
import { endPanelDrag, startPanelDrag } from '../../features/panel-drop/panelDrop'
import type { Issue } from '../../api'
import { FilterBar } from '../../components/issue/FilterBar'
import { LazyCreateIssueModal } from '../../components/issue/LazyCreateIssueModal'
import { useCreateIssueDialog } from '../../components/issue/useCreateIssueShortcut'
import { useDropMissingEpic, useIssueFilter } from '../../components/issue/useIssueFilter'
import { SprintMeta } from '../../components/sprint/SprintMeta'
import { BoardSkeleton, Empty, EmptyState, IconBoard, IconInbox, IconPlus, toast } from '../../components/ui'
import { useBlockedMap } from '../../features/links/hooks'
import { useIssues, useMeData, useMoveIssue, useProject, useProjectEvents } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { sumEstimates } from '../../lib/estimates'
import { epicIndex } from '../../lib/epics'
import { applyFilter, showsEpics } from '../../lib/filters'
import { doneLaneIds } from '../../lib/lanes'
import { neighbours } from '../../lib/ranking'
import { BoardColumn } from './BoardColumn'
import { DEFAULT_DONE_DAYS, useBoardColumns } from './useBoardColumns'
import { nextPanelState } from '../../components/layout/panelHistory'

/** Remount per project so local state (filters, expanded lanes, quick-add) never leaks across projects. */
export default function BoardRoute() {
  const { key = '' } = useParams()
  return <Board key={key.toUpperCase()} />
}

function Board() {
  const { key = '' } = useParams()
  const projectKey = key.toUpperCase()
  const t = useT()
  const me = useMeData()
  const navigate = useNavigate()
  const [, setParams] = useSearchParams()
  const location = useLocation()
  const project = useProject(projectKey)
  const issues = useIssues(projectKey)
  const move = useMoveIssue(projectKey)
  const data = project.data
  const [filter, setFilter] = useIssueFilter(`filter:board:${projectKey}`, data)
  const [quickLane, setQuickLane] = useState<number | null>(null)
  const [expandedDone, setExpandedDone] = useState<Set<number>>(() => new Set())
  const canEdit = !!data && data.project.role !== 'viewer'
  const [creating, setCreating] = useCreateIssueDialog(canEdit)

  useProjectEvents(projectKey, () => navigate('/'))
  const blocked = useBlockedMap(projectKey, issues.data, data?.lanes)

  const activeSprint = data?.sprints.find((s) => s.state === 'active')
  const useSprints = !!data?.project.use_sprints
  // support boards list their epics (the customers' tickets) unless the filter hides them
  const support = !!data?.project.is_support
  const withEpics = showsEpics(filter, support)
  const customerNames = useMemo(() => new Map((data?.customers ?? []).map((c) => [c.id, c.name])), [data?.customers])

  const epics = useMemo(() => epicIndex(issues.data ?? [], data?.issue_types ?? []), [issues.data, data?.issue_types])
  useDropMissingEpic(filter, setFilter, issues.data && data ? epics.epics : undefined)
  // Issues in board scope: all of them, or only the active sprint's. Epics (never in a sprint) only when
  // shown: on request, on support boards by default.
  const scoped = useMemo(() => {
    const all = (issues.data ?? []).filter((i) => withEpics || !epics.isEpic(i))
    if (!useSprints) return all
    if (!activeSprint) return []
    return all.filter((i) => i.sprint_id === activeSprint.id)
  }, [issues.data, useSprints, activeSprint, epics, withEpics])
  const visible = useMemo(() => applyFilter(scoped, filter, me.user.id, { blocked, epicOf: epics.epicOf }), [scoped, filter, me.user.id, blocked, epics])
  // With sprints the done lane shows the sprint's issues; without, only recently finished ones (per-user setting).
  const doneDays = useSprints ? 0 : (me.user.done_days ?? DEFAULT_DONE_DAYS)
  const columns = useBoardColumns(data?.lanes, visible, scoped, doneDays, expandedDone)

  if (project.isError) return <div className="page"><Empty>{errorText(t, project.error)}</Empty></div>
  if (!data || !issues.data) return <BoardSkeleton />

  const open = (i: Issue) => setParams({ issue: i.key }, { state: nextPanelState(location.state) })
  const doneLanes = doneLaneIds(data.lanes)
  const doneIssues = scoped.filter((i) => doneLanes.has(i.lane_id))
  const estimation = data.project.estimation

  // a card let go over the open issue's panel goes into the section under it (or nowhere), not into a lane
  const onDragStart = (s: DragStart) => startPanelDrag(scoped.find((i) => i.key === s.draggableId), s.mode)
  const onDragEnd = (r: DropResult) => {
    if (endPanelDrag(r.reason === 'DROP') || !r.destination || !canEdit) return
    const issue = scoped.find((i) => i.key === r.draggableId)
    if (!issue) return
    if (r.source.droppableId === r.destination.droppableId && r.source.index === r.destination.index) return
    const laneId = Number(r.destination.droppableId.replace('lane-', ''))
    const list = (columns.get(laneId)?.shown ?? []).filter((i) => i.id !== issue.id)
    const { prev, next } = neighbours(list, r.destination.index)
    move.mutate({ issue, lane_id: laneId, prev, next }, { onError: (e) => toast(errorText(t, e), 'err') })
  }

  const setExpanded = (laneId: number, on: boolean) => {
    const n = new Set(expandedDone)
    if (on) n.add(laneId)
    else n.delete(laneId)
    setExpandedDone(n)
  }

  const newIssueBtn = canEdit && (
    <button className="btn btn-primary" onClick={() => setCreating(true)} title={`${t('issue.new')} (C)`}>
      <IconPlus /> <span className="btn-label">{t('issue.new')}</span> <kbd>C</kbd>
    </button>
  )

  return (
    // --lanes caps header and filter bar at the columns' total width (wide screens).
    <div className="page page-board" style={{ '--lanes': data.lanes.length } as React.CSSProperties}>
      <header className="page-head">
        <div className="page-head-main">
          <div className="crumb">{data.project.name}</div>
          <h1>{useSprints && activeSprint ? activeSprint.name : t('nav.board')}</h1>
          {useSprints && activeSprint && (
            <SprintMeta sprint={activeSprint} done={doneIssues.length} total={scoped.length} estDone={sumEstimates(doneIssues)} estTotal={sumEstimates(scoped)} estimation={estimation} />
          )}
        </div>
        <div className="head-actions">
          {!canEdit && <span className="badge">{t('app.readonly')}</span>}
          {newIssueBtn}
        </div>
      </header>

      {useSprints && !activeSprint ? (
        <EmptyState
          icon={<IconBoard />}
          title={t('board.noActiveSprint')}
          hint={t('board.noActiveSprintHint')}
          action={<Link className="btn btn-primary" to={`/p/${projectKey}/backlog`}>{t('board.toBacklog')}</Link>}
        />
      ) : issues.data.length === 0 ? (
        <EmptyState icon={<IconInbox />} title={t('empty.boardTitle')} hint={canEdit ? t('empty.boardHint') : undefined} action={newIssueBtn} />
      ) : (
        <>
          <FilterBar filter={filter} onChange={setFilter} members={data.members} versions={data.versions} labels={data.labels} types={data.issue_types} epics={epics.epics} canShowEpics={!useSprints} epicsByDefault={support} shown={visible.length} total={scoped.length} />
          <DragDropContext onDragStart={onDragStart} onDragEnd={onDragEnd}>
            <div className="board">
              {data.lanes.map((lane) => (
                <BoardColumn
                  key={lane.id}
                  lane={lane}
                  lanes={data.lanes}
                  col={columns.get(lane.id) ?? { shown: [], hidden: 0, total: 0 }}
                  projectKey={projectKey}
                  members={data.members}
                  versions={data.versions}
                  labels={data.labels}
                  types={data.issue_types}
                  estimation={estimation}
                  canEdit={canEdit}
                  sprintId={activeSprint?.id ?? null}
                  blocked={blocked}
                  epics={epics.epicFor}
                  customers={customerNames}
                  filtered={visible.length < scoped.length}
                  quickAdd={quickLane === lane.id}
                  setQuickAdd={(on) => setQuickLane(on ? lane.id : null)}
                  expanded={expandedDone.has(lane.id)}
                  setExpanded={(on) => setExpanded(lane.id, on)}
                  onOpen={open}
                />
              ))}
            </div>
          </DragDropContext>
        </>
      )}

      {creating && <LazyCreateIssueModal data={data} defaults={{ sprint_id: useSprints ? activeSprint?.id ?? null : null }} onClose={() => setCreating(false)} />}
    </div>
  )
}
