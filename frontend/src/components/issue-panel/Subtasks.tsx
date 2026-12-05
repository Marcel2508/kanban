import { useState } from 'react'
import { Link, useLocation } from 'react-router'
import { withIssue } from '../../lib/issueLink'
import { nextPanelState } from '../layout/panelHistory'
import { createIssue, type IssueDetail, type ProjectData } from '../../api'
import { useRun } from '../../hooks'
import { useT } from '../../i18n'
import { memberName } from '../../lib/format'
import { laneTone } from '../../lib/lanes'
import { SubtaskProgress } from '../issue/SubtaskProgress'
import { Avatar, PriorityIcon, StatusDot } from '../ui'

/** Subtask list with progress and an inline "add subtask" input (top-level issues only). */
export function Subtasks({ issue, data, canEdit, onChange }: { issue: IssueDetail; data: ProjectData; canEdit: boolean; onChange: () => void }) {
  const t = useT()
  const location = useLocation()
  if (issue.parent_id !== null) return null
  return (
    <>
      <h3 className="panel-h">
        {t('issue.subtasks')}
        {issue.subtask_count > 0 && <SubtaskProgress done={issue.subtask_done} total={issue.subtask_count} />}
      </h3>
      {(issue.subtasks.length > 0 || canEdit) && (
        <div className="subtasks">
          {issue.subtasks.map((s) => {
            const lane = data.lanes.find((l) => l.id === s.lane_id)
            return (
              <Link key={s.id} to={withIssue(location.search, s.key)} state={nextPanelState(location.state)} className="subtask">
                {lane && <span title={lane.name}><StatusDot tone={laneTone(lane, data.lanes)} /></span>}
                <span className="issue-key">{s.key}</span>
                <span className={`subtask-title ${lane?.is_done ? 'done' : ''}`}>{s.title}</span>
                <PriorityIcon p={s.priority} />
                <Avatar id={s.assignee_id} name={memberName(data.members, s.assignee_id)} size={20} />
              </Link>
            )
          })}
          {canEdit && <SubtaskAdd projectKey={issue.project_key} parentId={issue.id} onAdded={onChange} />}
        </div>
      )}
    </>
  )
}

function SubtaskAdd({ projectKey, parentId, onAdded }: { projectKey: string; parentId: number; onAdded: () => void }) {
  const t = useT()
  const run = useRun()
  const [title, setTitle] = useState('')
  const submit = async () => {
    if (!title.trim()) return
    if (!(await run(() => createIssue(projectKey, { title, parent_id: parentId }))).ok) return
    setTitle('')
    onAdded()
  }
  return (
    <input
      className="input input-sm subtask-add"
      placeholder={`+ ${t('issue.addSubtask')}`}
      aria-label={t('issue.addSubtask')}
      value={title}
      onChange={(e) => setTitle(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === 'Enter') submit()
        if (e.key === 'Escape') { setTitle(''); e.currentTarget.blur() }
      }}
    />
  )
}
