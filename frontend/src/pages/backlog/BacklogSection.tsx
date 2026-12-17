import type { ReactNode } from 'react'
import { Draggable, Droppable } from '@hello-pangea/dnd'
import { usePanelDragOver } from '../../features/panel-drop/panelDrop'
import { issueMenuProps } from '../../features/issue-menu/IssueMenu'
import type { Estimation, Issue, IssueType, Label, Lane, Member, Version } from '../../api'
import { EpicChip } from '../../components/issue/EpicChip'
import { EstimateChip, VersionChip } from '../../components/issue/IssueFields'
import { LabelChips } from '../../components/issue/Labels'
import { LanePill } from '../../components/issue/LanePill'
import { TypeIcon, typeOf } from '../../components/issue/Types'
import { SubtaskProgress } from '../../components/issue/SubtaskProgress'
import { Avatar, IconChevron, PriorityIcon } from '../../components/ui'
import { BlockedBadge } from '../../features/links/BlockedBadge'
import { useT } from '../../i18n'
import { formatEstimate, sumEstimates } from '../../lib/estimates'
import { memberName } from '../../lib/format'
import { issueClickProps } from '../../lib/issueLink'
import { BACKLOG, moveSiblings, type Row } from './sections'

interface Props {
  id: string
  active?: boolean
  title: ReactNode
  count?: number
  actions?: ReactNode
  /** top-level issues of the section (count and estimate sum) */
  issues: Issue[]
  /** what the list shows: the issues plus the subtasks of expanded ones */
  rows: Row[]
  expanded: Set<number>
  onExpand: (id: number) => void
  lanes: Lane[]
  members: Member[]
  versions: Version[]
  labels: Label[]
  types: IssueType[]
  estimation: Estimation
  /** show the estimate sum in the header */
  showSum?: boolean
  blocked?: Map<number, string[]>
  /** mute done rows (only while the status filter shows done issues) */
  muteDone?: boolean
  /** ids of issues that can't be dragged (issues of closed sprints) */
  pinned?: Set<number>
  /** issue id → its epic (tag on top-level rows) */
  epics?: Map<number, Issue>
  onOpen: (i: Issue) => void
  canEdit: boolean
  emptyText: string
  quickAdd: ReactNode
  collapsed: boolean
  onToggle: () => void
}

/** Collapsible backlog/sprint section with a droppable list of issue rows. */
export function BacklogSection(props: Props) {
  const t = useT()
  // no drop into the list while the pointer is over the issue panel on top of it
  const overPanel = usePanelDragOver()
  const doneLanes = new Set(props.lanes.filter((l) => l.is_done).map((l) => l.id))
  const sum = props.showSum && props.estimation !== 'none' ? sumEstimates(props.issues) : 0
  return (
    <section className={`bl-section ${props.active ? 'is-active' : ''}`}>
      <div className="bl-head">
        <button className={`icon-btn chevron ${props.collapsed ? 'closed' : ''}`} onClick={props.onToggle} aria-expanded={!props.collapsed} aria-label={t('backlog.toggleSection')} title={t('backlog.toggleSection')}><IconChevron /></button>
        {props.title}
        {props.count !== undefined && <span className="muted small">{props.count === 1 ? t('version.oneIssue') : t('backlog.issues', { n: props.count })}</span>}
        {sum > 0 && <span className="section-sum" title={t('est.sum')}>· {formatEstimate(sum, props.estimation)}</span>}
        <span className="bl-actions">{props.actions}</span>
      </div>
      {!props.collapsed && (
        <Droppable droppableId={props.id} isDropDisabled={!props.canEdit || overPanel}>
          {(dp, snap) => (
            <div ref={dp.innerRef} {...dp.droppableProps} className={`bl-list ${snap.isDraggingOver ? 'drop-over' : ''}`}>
              {props.rows.map(({ issue, sub }, idx) => {
                const done = !!props.lanes.find((l) => l.id === issue.lane_id)?.is_done
                const open = props.expanded.has(issue.id)
                return (
                  <Draggable key={issue.key} draggableId={issue.key} index={idx} isDragDisabled={!props.canEdit || !!props.pinned?.has(issue.id)}>
                    {(p, s) => (
                      <div
                        ref={p.innerRef}
                        {...p.draggableProps}
                        {...p.dragHandleProps}
                        style={p.draggableProps.style}
                        className={`bl-row ${sub ? 'is-sub' : ''} ${s.isDragging ? 'dragging' : ''} ${(sub || props.muteDone) && done ? 'is-done' : ''}`}
                        {...issueClickProps(issue.key, () => props.onOpen(issue))}
                        onKeyDown={(e) => { if (e.key === 'Enter') props.onOpen(issue) }}
                        {...issueMenuProps(issue, {
                          open: () => props.onOpen(issue),
                          siblings: moveSiblings({ issue, sub }, props.rows, props.issues, doneLanes, !!props.muteDone && props.id === BACKLOG),
                          fixed: !!props.pinned?.has(issue.id),
                        })}
                      >
                        {sub ? <span className="bl-sub-line" aria-hidden /> : issue.subtask_count > 0 ? (
                          <button
                            type="button"
                            className={`icon-btn bl-expand ${open ? '' : 'closed'}`}
                            aria-expanded={open}
                            aria-label={open ? t('backlog.hideSubtasks') : t('backlog.showSubtasks')}
                            title={open ? t('backlog.hideSubtasks') : t('backlog.showSubtasks')}
                            onClick={(e) => { e.stopPropagation(); props.onExpand(issue.id) }}
                            onKeyDown={(e) => e.stopPropagation()}
                          >
                            <IconChevron />
                          </button>
                        ) : <span className="bl-expand-space" aria-hidden />}
                        <PriorityIcon p={issue.priority} />
                        <TypeIcon type={typeOf(props.types, issue.type_id)} keepSpace={props.types.length > 0} />
                        <span className="issue-key">{issue.key}</span>
                        {/* title + epic: one line on wide screens, stacked on phones so the epic never squeezes the title */}
                        <span className="bl-main">
                          <span className="bl-title">{issue.title}</span>
                          {!sub && <EpicChip epic={props.epics?.get(issue.id)} type={props.types.find((x) => x.is_epic)} />}
                        </span>
                        <BlockedBadge blockedBy={props.blocked?.get(issue.id)} />
                        <LabelChips labels={props.labels} ids={issue.label_ids} max={3} />
                        <VersionChip version={props.versions.find((v) => v.id === issue.version_id)} />
                        <EstimateChip value={issue.estimate} mode={props.estimation} />
                        {!sub && <span className="chip" style={{ background: 'none', padding: 0 }}><SubtaskProgress done={issue.subtask_done} total={issue.subtask_count} /></span>}
                        <LanePill lane={props.lanes.find((l) => l.id === issue.lane_id)} lanes={props.lanes} />
                        <Avatar id={issue.assignee_id} name={memberName(props.members, issue.assignee_id)} size={22} />
                      </div>
                    )}
                  </Draggable>
                )
              })}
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
