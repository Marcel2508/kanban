import { useMemo, useRef, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'
import { withIssue } from '../../lib/issueLink'
import { nextPanelState } from '../layout/panelHistory'
import { createIssue, updateIssue, type Issue, type IssueDetail, type ProjectData } from '../../api'
import { useDropZone } from '../../features/panel-drop/panelDrop'
import { issueMenuProps } from '../../features/issue-menu/IssueMenu'
import { takesEpicIssue } from '../../features/panel-drop/rules'
import { useInvalidate, useIssues, useRun } from '../../hooks'
import { useT } from '../../i18n'
import { epicCandidates, epicProgress, toneCounts } from '../../lib/epics'
import { memberName } from '../../lib/format'
import { laneTone } from '../../lib/lanes'
import { Picker } from '../Picker'
import { SubtaskProgress } from '../issue/SubtaskProgress'
import { SortableRows, usePanelReorder } from './SortableRows'
import { Avatar, IconPlus, IconX, PriorityIcon, StatusDot, toast } from '../ui'

/**
 * An epic's issues: progress, list (reorder by dragging, pull an issue out to take it out of the epic), add
 * an existing issue (from the list, or by dragging its card here from the board or backlog), create a new
 * one in the epic.
 */
export function EpicChildren({ issue, data, canEdit }: { issue: IssueDetail; data: ProjectData; canEdit: boolean }) {
  const t = useT()
  const location = useLocation()
  const navigate = useNavigate()
  const run = useRun()
  const invalidate = useInvalidate()
  const issues = useIssues(issue.project_key)
  const children = issue.children ?? []
  const progress = epicProgress(issue)
  const tones = toneCounts(children, data.lanes)
  const epicTitles = useMemo(() => new Map((issues.data ?? []).map((i) => [i.id, i.title])), [issues.data])
  const candidates = useMemo(() => epicCandidates(issues.data ?? [], data.issue_types, issue.id), [issues.data, data.issue_types, issue.id])

  const refresh = (...otherKeys: (string | null | undefined)[]) => {
    invalidate.issueChanged(issue.project_key, issue.key)
    for (const k of otherKeys) if (k) invalidate.issue(k)
  }
  /** `fromEpic`: the epic the issue leaves (its list and progress change too) */
  const setEpic = async (key: string, epicId: number | null, fromEpic?: string | null) => {
    const ok = (await run(() => updateIssue(key, { epic_id: epicId }))).ok
    if (ok) refresh(key, fromEpic)
    return ok
  }
  const pct = (n: number) => (children.length ? `${(n / children.length) * 100}%` : '0')
  const ref = useRef<HTMLDivElement>(null)
  const dropIn = async (d: Issue) => {
    if (await setEpic(d.key, issue.id, d.epic_key)) toast(t('drop.epic', { key: d.key, epic: issue.key }))
  }
  const drop = useDropZone(ref, canEdit, (d) => takesEpicIssue(issue, d, data.issue_types), dropIn)
  const reorder = usePanelReorder(issue, 'children')
  // pulled out of the list: leaves the epic, like ✕; the message can put it back
  const dragOut = async (c: Issue) => {
    if (!(await setEpic(c.key, null))) return
    toast(t('epic.removed', { key: c.key, epic: issue.key }), 'ok', { label: t('app.undo'), run: () => void setEpic(c.key, issue.id) })
  }

  return (
    <div ref={ref} className={`drop-zone ${drop ? `drop-${drop}` : ''}`}>
      <h3 className="panel-h">
        {t('epic.children')} {progress.total > 0 && <span className="count">{progress.total}</span>}
      </h3>
      {progress.total > 0 && (
        <div className="epic-prog">
          <div className="epic-prog-bar" aria-hidden>
            <b style={{ width: pct(tones.done) }} /><i style={{ width: pct(tones.active) }} />
          </div>
          <span>
            {t('epic.progress', { done: progress.done, total: progress.total })}
            {tones.active > 0 && <> · {t('epic.progressActive', { n: tones.active })}</>}
          </span>
        </div>
      )}
      {children.length === 0 && !canEdit && <p className="muted small">{t('epic.empty')}</p>}
      {(children.length > 0 || canEdit) && (
        <SortableRows
          id="epic-children"
          className="subtasks epic-children"
          items={children}
          canDrag={canEdit}
          onReorder={reorder}
          onDragOut={dragOut}
          row={(c) => {
            const lane = data.lanes.find((l) => l.id === c.lane_id)
            return (
              <div className="epic-child">
                <Link to={withIssue(location.search, c.key)} state={nextPanelState(location.state)} className="subtask"
                {...issueMenuProps(c, { open: () => navigate(withIssue(location.search, c.key), { state: nextPanelState(location.state) }), siblings: children })}>
                  {lane && <span title={lane.name}><StatusDot tone={laneTone(lane, data.lanes)} /></span>}
                  <span className="issue-key">{c.key}</span>
                  <span className={`subtask-title ${lane?.is_done ? 'done' : ''}`}>{c.title}</span>
                  <SubtaskProgress done={c.subtask_done} total={c.subtask_count} />
                  <span className="epic-child-status">{lane?.name}</span>
                  <PriorityIcon p={c.priority} />
                  <Avatar id={c.assignee_id} name={memberName(data.members, c.assignee_id)} size={20} />
                </Link>
                {canEdit && (
                  <button className="icon-btn" title={t('epic.remove')} aria-label={`${t('epic.remove')}: ${c.key}`} onClick={() => setEpic(c.key, null)}>
                    <IconX />
                  </button>
                )}
              </div>
            )
          }}
        >
          {canEdit && <EpicAdd projectKey={issue.project_key} epicId={issue.id} onAdded={() => refresh()} />}
        </SortableRows>
      )}
      {canEdit && (
        <div className="epic-actions">
          <Picker
            className="btn btn-sm"
            ariaLabel={t('epic.add')}
            searchable
            width={380}
            value=""
            options={candidates.map((c) => ({
              value: c.key,
              label: c.title,
              hint: c.epic_id ? `${t('epic.inOther', { e: epicTitles.get(c.epic_id) ?? '' })} · ${c.key}` : c.key,
              keywords: c.key,
            }))}
            onChange={(key) => key && setEpic(key, issue.id, candidates.find((c) => c.key === key)?.epic_key)}
          >
            <IconPlus /> {t('epic.add')}
          </Picker>
        </div>
      )}
    </div>
  )
}

/** Inline input that creates a new issue in the epic. */
function EpicAdd({ projectKey, epicId, onAdded }: { projectKey: string; epicId: number; onAdded: () => void }) {
  const t = useT()
  const run = useRun()
  const [title, setTitle] = useState('')
  const busy = useRef(false)
  const submit = async () => {
    if (!title.trim() || busy.current) return // e.g. Enter pressed twice: one issue
    busy.current = true
    const ok = (await run(() => createIssue(projectKey, { title, epic_id: epicId }))).ok
    busy.current = false
    if (!ok) return
    setTitle('')
    onAdded()
  }
  return (
    <input
      className="input input-sm subtask-add"
      placeholder={`+ ${t('epic.new')}`}
      aria-label={t('epic.new')}
      value={title}
      onChange={(e) => setTitle(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === 'Enter') submit()
        if (e.key === 'Escape') { setTitle(''); e.currentTarget.blur() }
      }}
    />
  )
}
