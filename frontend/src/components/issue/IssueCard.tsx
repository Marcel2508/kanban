import type { Estimation, Issue, IssueType, Label, Member, Version } from '../../api'
import { BlockedBadge } from '../../features/links/BlockedBadge'
import { memberName } from '../../lib/format'
import { Avatar, IconClip, IconComment, IconSub, PriorityIcon } from '../ui'
import { EstimateChip, VersionChip } from './IssueFields'
import { LabelChips, labelsOf } from './Labels'
import { EpicChip } from './EpicChip'
import { TypeIcon, typeOf } from './Types'
import { SubtaskProgress } from './SubtaskProgress'
import { useT } from '../../i18n'
import { issueClickProps } from '../../lib/issueLink'
import '../../features/support/support.css'

export interface IssueCardProps {
  issue: Issue
  members: Member[]
  versions?: Version[]
  labels?: Label[]
  types?: IssueType[]
  estimation?: Estimation
  onOpen: () => void
  dragging?: boolean
  /** keys of unfinished issues blocking this one (shows a lock) */
  blockedBy?: string[]
  /** the epic the issue belongs to (shown as a tag) */
  epic?: Issue
  /** the customer of a customer ticket (support boards) */
  customer?: string
}

/** Board card. */
export function IssueCard({ issue, members, versions = [], labels = [], types = [], estimation = 'none', onOpen, dragging, blockedBy, epic, customer }: IssueCardProps) {
  const t = useT()
  return (
    <div
      className={`card prio-${issue.priority} ${dragging ? 'dragging' : ''} ${blockedBy?.length ? 'card-blocked' : ''}`}
      {...issueClickProps(issue.key, onOpen)}
      onKeyDown={(e) => { if (e.key === 'Enter') onOpen() }}
    >
      <div className="card-top">
        <TypeIcon type={typeOf(types, issue.type_id)} />
        <span className="issue-key">{issue.key}</span>
        {issue.parent_key && <span className="parent-ref" title={issue.parent_key}><IconSub />{issue.parent_key}</span>}
        <BlockedBadge blockedBy={blockedBy} />
        <PriorityIcon p={issue.priority} />
      </div>
      {epic && <div className="card-epic"><EpicChip epic={epic} type={typeOf(types, epic.type_id)} /></div>}
      {customer && <div className="card-epic"><span className="card-customer" title={`${t('support.customer')}: ${customer}`}>{customer}</span></div>}
      <div className="card-title">{issue.title}</div>
      {labelsOf(labels, issue.label_ids).length > 0 && <div className="card-labels"><LabelChips labels={labels} ids={issue.label_ids} max={4} /></div>}
      <div className="card-foot">
        <span className="meta">
          <EstimateChip value={issue.estimate} mode={estimation} />
          <VersionChip version={versions.find((v) => v.id === issue.version_id)} />
          <SubtaskProgress done={issue.subtask_done} total={issue.subtask_count} />
          {issue.comment_count > 0 && <span className="meta-ico"><IconComment /> {issue.comment_count}</span>}
          {issue.attachment_count > 0 && <span className="meta-ico"><IconClip /> {issue.attachment_count}</span>}
        </span>
        <Avatar id={issue.assignee_id} name={memberName(members, issue.assignee_id)} size={22} />
      </div>
    </div>
  )
}
