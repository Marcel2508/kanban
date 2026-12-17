import { useRef, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'
import { withIssue } from '../../lib/issueLink'
import { nextPanelState } from '../layout/panelHistory'
import { createIssue, updateIssue, type Issue, type IssueDetail, type ProjectData } from '../../api'
import { useDropZone } from '../../features/panel-drop/panelDrop'
import { issueMenuProps } from '../../features/issue-menu/IssueMenu'
import { takesSubtask } from '../../features/panel-drop/rules'
import { useInvalidate, useRun } from '../../hooks'
import { useT } from '../../i18n'
import { memberName } from '../../lib/format'
import { laneTone } from '../../lib/lanes'
import { SubtaskProgress } from '../issue/SubtaskProgress'
import { Avatar, PriorityIcon, StatusDot, toast } from '../ui'
import { useDetachSubtask } from '../issue/detachSubtask'
import { SortableRows, usePanelReorder } from './SortableRows'

/**
 * Subtask list with progress and an inline "add subtask" input (top-level issues only). Subtasks can be
 * reordered by dragging and detached by pulling them out of the list; a card dragged here from the board
 * or backlog becomes a subtask (moving from another parent, if it has one).
 */
export function Subtasks({ issue, data, canEdit, onChange }: { issue: IssueDetail; data: ProjectData; canEdit: boolean; onChange: () => void }) {
  const t = useT()
  const location = useLocation()
  const navigate = useNavigate()
  const run = useRun()
  const invalidate = useInvalidate()
  const ref = useRef<HTMLDivElement>(null)
  const adopt = async (d: Issue) => {
    if (!(await run(() => updateIssue(d.key, { parent_id: issue.id }))).ok) return
    toast(t('drop.subtask', { key: d.key, parent: issue.key }))
    invalidate.issueChanged(issue.project_key, d.key, d.parent_key)
    onChange()
  }
  const drop = useDropZone(ref, canEdit && issue.parent_id === null, (d) => takesSubtask(issue, d, data.issue_types), adopt)
  const reorder = usePanelReorder(issue, 'subtasks')
  const detachFromPanel = useDetachSubtask()
  // pulled out of the list: like the parent's other subtasks it belonged to the parent's epic, it keeps it
  const detach = (s: Issue) => void detachFromPanel({ key: s.key, project_key: issue.project_key }, issue.key, issue.epic_id)
  if (issue.parent_id !== null) return null
  return (
    <div ref={ref} className={`drop-zone ${drop ? `drop-${drop}` : ''}`}>
      <h3 className="panel-h">
        {t('issue.subtasks')}
        {issue.subtask_count > 0 && <SubtaskProgress done={issue.subtask_done} total={issue.subtask_count} />}
      </h3>
      {(issue.subtasks.length > 0 || canEdit) && (
        <SortableRows
          id="subtasks"
          className="subtasks"
          items={issue.subtasks}
          canDrag={canEdit}
          onReorder={reorder}
          onDragOut={detach}
          row={(s) => {
            const lane = data.lanes.find((l) => l.id === s.lane_id)
            return (
              <Link to={withIssue(location.search, s.key)} state={nextPanelState(location.state)} className="subtask"
                {...issueMenuProps(s, { open: () => navigate(withIssue(location.search, s.key), { state: nextPanelState(location.state) }), siblings: issue.subtasks })}>
                {lane && <span title={lane.name}><StatusDot tone={laneTone(lane, data.lanes)} /></span>}
                <span className="issue-key">{s.key}</span>
                <span className={`subtask-title ${lane?.is_done ? 'done' : ''}`}>{s.title}</span>
                <PriorityIcon p={s.priority} />
                <Avatar id={s.assignee_id} name={memberName(data.members, s.assignee_id)} size={20} />
              </Link>
            )
          }}
        >
          {canEdit && <SubtaskAdd projectKey={issue.project_key} parentId={issue.id} onAdded={onChange} />}
        </SortableRows>
      )}
    </div>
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
