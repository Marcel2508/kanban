import { useBlockedMap } from '../features/links/hooks'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import { DragDropContext, Draggable, Droppable, type DropResult } from '@hello-pangea/dnd'
import type { Estimation, Issue, Sprint } from '../api'
import { byRank, neighbours, useIssues, useMeData, useMoveIssue, useProject, useProjectEvents } from '../hooks'
import { errorText, formatDate, useLang, useT } from '../i18n'
import { applyFilter, CreateIssueModal, FilterBar, IssueCard, QuickAdd, sanitizeFilter, useFilter } from '../components/IssueBits'
import { BoardSkeleton, Empty, EmptyState, fmtNum, formatEstimate, IconBoard, IconCalendar, IconGauge, IconInbox, IconPlus, IconTarget, laneTone, StatusDot, sumEstimates, toast } from '../components/ui'

const DONE_DAYS = 14

export function SprintMeta({ sprint, done, total, estDone = 0, estTotal = 0, estimation = 'none' }: { sprint: Sprint; done: number; total: number; estDone?: number; estTotal?: number; estimation?: Estimation }) {
  const t = useT()
  const lang = useLang()
  let days: number | null = null
  if (sprint.end_date) {
    const end = new Date(sprint.end_date + 'T23:59:59')
    days = Math.ceil((end.getTime() - Date.now()) / 86400_000)
  }
  return (
    <div className="sprint-meta">
      {sprint.goal && <span className="meta-item"><IconTarget />{sprint.goal}</span>}
      {sprint.end_date && (
        <span className={`meta-item ${days !== null && days < 0 ? 'overdue' : ''}`} title={`${formatDate(sprint.start_date, lang)} – ${formatDate(sprint.end_date, lang)}`}>
          <IconCalendar />
          {formatDate(sprint.end_date, lang)}
          {days !== null && <span className="muted">· {days < 0 ? t('board.overdue', { n: -days }) : days <= 1 ? t('board.lastDay') : t('board.daysLeft', { n: days })}</span>}
        </span>
      )}
      {total > 0 && (
        <span className="progress-line meta-item">
          <span className="bar"><span style={{ width: `${(done / total) * 100}%` }} /></span>
          <span className="muted">{t('board.progress', { d: done, n: total })}</span>
        </span>
      )}
      {estimation !== 'none' && estTotal > 0 && (
        <span className="meta-item" title={t('est.sum')}>
          <IconGauge />
          <span className="muted">{t('est.progress', { d: fmtNum(estDone), n: fmtNum(estTotal), u: estimation === 'hours' ? 'h' : 'SP' })}</span>
        </span>
      )}
    </div>
  )
}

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
  const project = useProject(projectKey)
  const issues = useIssues(projectKey)
  const move = useMoveIssue(projectKey)
  const [filter, setFilter] = useFilter(`filter:board:${projectKey}`)
  const [creating, setCreating] = useState(false)
  const [quickLane, setQuickLane] = useState<number | null>(null)
  const [expandedDone, setExpandedDone] = useState<Set<number>>(new Set())

  useProjectEvents(projectKey, useCallback(() => navigate('/'), [navigate]))

  const data = project.data
  const blocked = useBlockedMap(projectKey, issues.data, data?.lanes)
  const canEdit = !!data && data.project.role !== 'viewer'
  useEffect(() => {
    const h = () => { if (canEdit) setCreating(true) }
    window.addEventListener('kanban:create', h)
    return () => window.removeEventListener('kanban:create', h)
  }, [canEdit])

  useEffect(() => {
    if (!data) return
    const clean = sanitizeFilter(filter, data.members, data.versions)
    if (clean !== filter) setFilter(clean)
  }, [data, filter, setFilter])

  const activeSprint = data?.sprints.find((s) => s.state === 'active')
  const useSprints = !!data?.project.use_sprints

  const scoped = useMemo(() => {
    const all = issues.data ?? []
    if (!useSprints) return all
    if (!activeSprint) return []
    return all.filter((i) => i.sprint_id === activeSprint.id)
  }, [issues.data, useSprints, activeSprint])

  const visible = useMemo(() => applyFilter(scoped, filter, me.user.id), [scoped, filter, me.user.id])

  const columns = useMemo(() => {
    const cutoff = Date.now() - DONE_DAYS * 86400_000
    const map = new Map<number, { shown: Issue[]; hidden: number; total: number }>()
    for (const lane of data?.lanes ?? []) {
      const inLane = visible.filter((i) => i.lane_id === lane.id).sort(byRank)
      const total = scoped.filter((i) => i.lane_id === lane.id).length
      if (lane.is_done && !useSprints && !expandedDone.has(lane.id)) {
        const recent = inLane.filter((i) => new Date(i.updated_at).getTime() >= cutoff)
        map.set(lane.id, { shown: recent, hidden: inLane.length - recent.length, total })
      } else {
        map.set(lane.id, { shown: inLane, hidden: 0, total })
      }
    }
    return map
  }, [data?.lanes, visible, scoped, useSprints, expandedDone])

  if (project.isError) return <div className="page"><Empty>{errorText(t, project.error)}</Empty></div>
  if (!data || !issues.data) return <BoardSkeleton />

  const open = (i: Issue) => setParams({ issue: i.key })
  const doneLaneIds = new Set(data.lanes.filter((l) => l.is_done).map((l) => l.id))
  const doneCount = scoped.filter((i) => doneLaneIds.has(i.lane_id)).length
  const estimation = data.project.estimation
  const estTotal = sumEstimates(scoped)
  const estDone = sumEstimates(scoped.filter((i) => doneLaneIds.has(i.lane_id)))

  const onDragEnd = (r: DropResult) => {
    if (!r.destination || !canEdit) return
    const issue = scoped.find((i) => i.key === r.draggableId)
    if (!issue) return
    const laneId = Number(r.destination.droppableId.replace('lane-', ''))
    if (r.source.droppableId === r.destination.droppableId && r.source.index === r.destination.index) return
    const list = (columns.get(laneId)?.shown ?? []).filter((i) => i.id !== issue.id)
    const { prev, next } = neighbours(list, r.destination.index)
    move.mutate({ issue, lane_id: laneId, prev, next }, { onError: (e) => toast(errorText(t, e), 'err') })
  }

  const newIssueBtn = canEdit && (
    <button className="btn btn-primary" onClick={() => setCreating(true)} title={`${t('issue.new')} (C)`}>
      <IconPlus /> <span className="btn-label">{t('issue.new')}</span> <kbd>C</kbd>
    </button>
  )

  return (
    <div className="page page-board">
      <header className="page-head">
        <div className="page-head-main">
          <div className="crumb">{data.project.name}</div>
          <h1>{useSprints && activeSprint ? activeSprint.name : t('nav.board')}</h1>
          {useSprints && activeSprint && <SprintMeta sprint={activeSprint} done={doneCount} total={scoped.length} estDone={estDone} estTotal={estTotal} estimation={estimation} />}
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
        <EmptyState
          icon={<IconInbox />}
          title={t('empty.boardTitle')}
          hint={canEdit ? t('empty.boardHint') : undefined}
          action={newIssueBtn}
        />
      ) : (
        <>
          <FilterBar filter={filter} onChange={setFilter} members={data.members} versions={data.versions} shown={visible.length} total={scoped.length} />
          <DragDropContext onDragEnd={onDragEnd}>
            <div className="board">
              {data.lanes.map((lane) => {
                const col = columns.get(lane.id)!
                const over = lane.wip_limit > 0 && col.total > lane.wip_limit
                const laneEst = estimation !== 'none' ? sumEstimates(col.shown) : 0
                return (
                  <section key={lane.id} className={`column ${over ? 'column-over' : ''} ${lane.is_done ? 'column-done' : ''}`} aria-label={lane.name}>
                    <div className="column-head">
                      <StatusDot tone={laneTone(lane, data.lanes)} />
                      <span className="column-name">{lane.name}</span>
                      <span className={`column-count ${over ? 'over' : ''}`} title={over ? t('board.wipExceeded') : undefined}>
                        {col.total}{lane.wip_limit > 0 && ` / ${lane.wip_limit}`}
                      </span>
                      {laneEst > 0 && <span className="column-sum" title={t('est.sum')}>{formatEstimate(laneEst, estimation)}</span>}
                      {canEdit && (
                        <button className="icon-btn" title={t('issue.new')} aria-label={`${t('issue.new')}: ${lane.name}`} onClick={() => setQuickLane(lane.id)}><IconPlus /></button>
                      )}
                    </div>
                    {quickLane === lane.id && (
                      <div className="column-quick">
                        <QuickAdd
                          autoFocus
                          projectKey={projectKey}
                          defaults={{ lane_id: lane.id, sprint_id: activeSprint?.id ?? null, position: 'top' }}
                          onDone={() => setQuickLane(null)}
                        />
                      </div>
                    )}
                    <Droppable droppableId={`lane-${lane.id}`} isDropDisabled={!canEdit}>
                      {(dp, snap) => (
                        <div ref={dp.innerRef} {...dp.droppableProps} className={`column-body ${snap.isDraggingOver ? 'drop-over' : ''}`}>
                          {col.shown.map((issue, idx) => (
                            <Draggable key={issue.key} draggableId={issue.key} index={idx} isDragDisabled={!canEdit}>
                              {(p, s) => (
                                <div
                                  ref={p.innerRef}
                                  {...p.draggableProps}
                                  {...p.dragHandleProps}
                                  style={p.draggableProps.style}
                                  aria-label={`${issue.key} ${issue.title}`}
                                  onKeyDown={(e) => { if (e.key === 'Enter') open(issue) }}
                                >
                                  <IssueCard issue={issue} members={data.members} versions={data.versions} estimation={estimation} onOpen={() => open(issue)} dragging={s.isDragging} blockedBy={blocked.get(issue.id)} />
                                </div>
                              )}
                            </Draggable>
                          ))}
                          {dp.placeholder}
                          {col.shown.length === 0 && !snap.isDraggingOver && quickLane !== lane.id && (
                            <div className="column-empty">{visible.length < scoped.length ? t('empty.filtered') : t('board.empty')}</div>
                          )}
                          {col.hidden > 0 && (
                            <button className="btn btn-ghost btn-sm btn-block" onClick={() => setExpandedDone(new Set(expandedDone).add(lane.id))}>
                              {t('board.olderDone', { n: col.hidden })}
                            </button>
                          )}
                          {lane.is_done && expandedDone.has(lane.id) && (
                            <button className="btn btn-ghost btn-sm btn-block" onClick={() => { const n = new Set(expandedDone); n.delete(lane.id); setExpandedDone(n) }}>
                              {t('board.hideOlderDone')}
                            </button>
                          )}
                        </div>
                      )}
                    </Droppable>
                  </section>
                )
              })}
            </div>
          </DragDropContext>
        </>
      )}

      {creating && (
        <CreateIssueModal
          data={data}
          defaults={{ sprint_id: useSprints ? activeSprint?.id ?? null : null }}
          onClose={() => setCreating(false)}
        />
      )}
    </div>
  )
}
