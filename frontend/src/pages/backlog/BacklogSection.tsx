import type { ReactNode } from 'react'
import { Draggable, Droppable } from '@hello-pangea/dnd'
import type { Estimation, Issue, IssueType, Label, Lane, Member, Version } from '../../api'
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

interface Props {
  id: string
  active?: boolean
  title: ReactNode
  count?: number
  actions?: ReactNode
  issues: Issue[]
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
  const sum = props.showSum && props.estimation !== 'none' ? sumEstimates(props.issues) : 0
  return (
    <section className={`bl-section ${props.active ? 'is-active' : ''}`}>
      <div className="bl-head">
        <button className={`icon-btn chevron ${props.collapsed ? 'closed' : ''}`} onClick={props.onToggle} aria-expanded={!props.collapsed}><IconChevron /></button>
        {props.title}
        {props.count !== undefined && <span className="muted small">{props.count === 1 ? t('version.oneIssue') : t('backlog.issues', { n: props.count })}</span>}
        {sum > 0 && <span className="section-sum" title={t('est.sum')}>· {formatEstimate(sum, props.estimation)}</span>}
        <span className="bl-actions">{props.actions}</span>
      </div>
      {!props.collapsed && (
        <Droppable droppableId={props.id} isDropDisabled={!props.canEdit}>
          {(dp, snap) => (
            <div ref={dp.innerRef} {...dp.droppableProps} className={`bl-list ${snap.isDraggingOver ? 'drop-over' : ''}`}>
              {props.issues.map((issue, idx) => (
                <Draggable key={issue.key} draggableId={issue.key} index={idx} isDragDisabled={!props.canEdit || !!props.pinned?.has(issue.id)}>
                  {(p, s) => (
                    <div
                      ref={p.innerRef}
                      {...p.draggableProps}
                      {...p.dragHandleProps}
                      style={p.draggableProps.style}
                      className={`bl-row ${s.isDragging ? 'dragging' : ''} ${props.muteDone && props.lanes.find((l) => l.id === issue.lane_id)?.is_done ? 'is-done' : ''}`}
                      onClick={() => props.onOpen(issue)}
                      onKeyDown={(e) => { if (e.key === 'Enter') props.onOpen(issue) }}
                    >
                      <PriorityIcon p={issue.priority} />
                      <TypeIcon type={typeOf(props.types, issue.type_id)} keepSpace={props.types.length > 0} />
                      <span className="issue-key">{issue.key}</span>
                      <span className="bl-title">{issue.title}</span>
                      <BlockedBadge blockedBy={props.blocked?.get(issue.id)} />
                      <LabelChips labels={props.labels} ids={issue.label_ids} max={3} />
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
