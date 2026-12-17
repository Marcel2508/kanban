import { Draggable, Droppable } from '@hello-pangea/dnd'
import { usePanelDragOver } from '../../features/panel-drop/panelDrop'
import { issueMenuProps } from '../../features/issue-menu/IssueMenu'
import type { Estimation, Issue, IssueType, Label, Lane, Member, Version } from '../../api'
import { IssueCard } from '../../components/issue/IssueCard'
import { QuickAdd } from '../../components/issue/QuickAdd'
import { IconPlus, StatusDot } from '../../components/ui'
import { useT } from '../../i18n'
import { formatEstimate, sumEstimates } from '../../lib/estimates'
import { laneTone } from '../../lib/lanes'
import type { Column } from './useBoardColumns'

interface Props {
  lane: Lane
  lanes: Lane[]
  col: Column
  projectKey: string
  members: Member[]
  versions: Version[]
  labels: Label[]
  types: IssueType[]
  estimation: Estimation
  canEdit: boolean
  /** active sprint id for quick-added issues (null without sprints) */
  sprintId: number | null
  blocked: Map<number, string[]>
  /** issue id → its epic (tags on the cards) */
  epics: Map<number, Issue>
  /** customer id → name (support boards: customer tickets show their customer) */
  customers?: Map<number, string>
  /** true when a filter hides issues (changes the empty text) */
  filtered: boolean
  quickAdd: boolean
  setQuickAdd: (open: boolean) => void
  expanded: boolean
  setExpanded: (on: boolean) => void
  onOpen: (i: Issue) => void
}

/** One lane of the board: header with counters/WIP/sum, quick add, droppable card list. */
export function BoardColumn({ lane, lanes, col, projectKey, members, versions, labels, types, estimation, canEdit, sprintId, blocked, epics, customers, filtered, quickAdd, setQuickAdd, expanded, setExpanded, onOpen }: Props) {
  const t = useT()
  // no drop into the list while the pointer is over the issue panel on top of it
  const overPanel = usePanelDragOver()
  const over = lane.wip_limit > 0 && col.total > lane.wip_limit
  const laneEst = estimation !== 'none' ? sumEstimates(col.shown) : 0
  return (
    <section className={`column ${over ? 'column-over' : ''} ${lane.is_done ? 'column-done' : ''}`} aria-label={lane.name}>
      <div className="column-head">
        <StatusDot tone={laneTone(lane, lanes)} />
        <span className="column-name">{lane.name}</span>
        <span className={`column-count ${over ? 'over' : ''}`} title={over ? t('board.wipExceeded') : undefined}>
          {col.total}{lane.wip_limit > 0 && ` / ${lane.wip_limit}`}
        </span>
        {laneEst > 0 && <span className="column-sum" title={t('est.sum')}>{formatEstimate(laneEst, estimation)}</span>}
        {canEdit && (
          <button className="icon-btn" title={t('issue.new')} aria-label={`${t('issue.new')}: ${lane.name}`} onClick={() => setQuickAdd(true)}><IconPlus /></button>
        )}
      </div>
      {quickAdd && (
        // Outside the droppable so it doesn't shift drop indexes.
        <div className="column-quick">
          <QuickAdd autoFocus projectKey={projectKey} defaults={{ lane_id: lane.id, sprint_id: sprintId, position: 'top' }} onDone={() => setQuickAdd(false)} />
        </div>
      )}
      <Droppable droppableId={`lane-${lane.id}`} isDropDisabled={!canEdit || overPanel}>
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
                    onKeyDown={(e) => { if (e.key === 'Enter') onOpen(issue) }}
                    {...issueMenuProps(issue, { open: () => onOpen(issue), siblings: col.shown })}
                  >
                    <IssueCard issue={issue} members={members} versions={versions} labels={labels} types={types} estimation={estimation} onOpen={() => onOpen(issue)} dragging={s.isDragging} blockedBy={blocked.get(issue.id)} epic={epics.get(issue.id)}
                      customer={issue.customer_id ? customers?.get(issue.customer_id) : undefined} />
                  </div>
                )}
              </Draggable>
            ))}
            {dp.placeholder}
            {col.shown.length === 0 && !snap.isDraggingOver && !quickAdd && (
              <div className="column-empty">{filtered ? t('empty.filtered') : t('board.empty')}</div>
            )}
            {col.hidden > 0 && (
              <button className="btn btn-ghost btn-sm btn-block" onClick={() => setExpanded(true)}>{t('board.olderDone', { n: col.hidden })}</button>
            )}
            {lane.is_done && expanded && (
              <button className="btn btn-ghost btn-sm btn-block" onClick={() => setExpanded(false)}>{t('board.hideOlderDone')}</button>
            )}
          </div>
        )}
      </Droppable>
    </section>
  )
}
