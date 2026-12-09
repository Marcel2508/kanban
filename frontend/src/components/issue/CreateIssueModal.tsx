import { useMemo, useRef, useState } from 'react'
import { createIssue, updateIssue, type Issue, type Priority, type ProjectData } from '../../api'
import MarkdownEditor from '../../features/editor/MarkdownEditor'
import { flushDeferredUploads } from '../../features/editor/uploads'
import { useInvalidate, useIssues, useMeData, useSubmit } from '../../hooks'
import { useT } from '../../i18n'
import { modKeyLabel } from '../../lib/keyboard'
import { epicsOf } from '../../lib/epics'
import { laneTone } from '../../lib/lanes'
import { projectBadge } from '../../lib/format'
import { Picker } from '../Picker'
import { Avatar, ErrorNote, IconCalendar, IconTarget, Modal, PriorityIcon, StatusDot, toast } from '../ui'
import { EstimatePicker, VersionPicker } from './IssueFields'
import { LabelPicker } from './Labels'
import { TypeIcon, TypePicker } from './Types'
import { confirmJoinActiveSprint, joinsActiveSprint } from '../sprint/joinActiveSprint'
import { assigneeOptions, priorityOptions, sprintOptions, statusOptions } from './options'
import { DatePicker } from '../DatePicker'

export interface CreateIssueDefaults {
  lane_id?: number
  /** null = backlog */
  sprint_id?: number | null
  /** creates a subtask */
  parent_id?: number
  /** creates an issue in this epic */
  epic_id?: number
  /** preselected issue type (e.g. the epic type on the roadmap) */
  type_id?: number
}

interface Draft {
  title: string
  description: string
  lane_id: number | undefined
  priority: Priority
  assignee_id: string
  sprint_id: string
  estimate: number | null
  version_id: number | null
  label_ids: number[]
  type_id: number | null
  epic_id: number | null
  /** epics only (YYYY-MM-DD or '') */
  start_date: string
  target_date: string
}

/** "New issue" dialog (Linear-style: big title, description editor, property pills). Lazy-loaded. */
export default function CreateIssueModal({ data, defaults, onClose, onCreated }: {
  data: ProjectData
  defaults?: CreateIssueDefaults
  onClose: () => void
  onCreated?: (i: Issue) => void
}) {
  const t = useT()
  const me = useMeData()
  const invalidate = useInvalidate()
  const { busy, error, submit } = useSubmit()
  const { project, lanes, members, sprints } = data
  const [f, setF] = useState<Draft>({
    title: '',
    description: '',
    lane_id: defaults?.lane_id ?? lanes[0]?.id,
    priority: 'medium',
    assignee_id: '',
    sprint_id: defaults?.sprint_id == null ? '' : String(defaults.sprint_id),
    estimate: null,
    version_id: null,
    label_ids: [],
    type_id: defaults?.type_id ?? (data.issue_types.find((x) => x.is_default) ?? data.issue_types[0])?.id ?? null,
    epic_id: defaults?.epic_id ?? null,
    start_date: '',
    target_date: '',
  })
  const [another, setAnother] = useState(false)
  // Images pasted before the issue exists are uploaded right after creation.
  const pendingUploads = useRef(new Map<string, File>())

  const lane = lanes.find((l) => l.id === f.lane_id)
  const assignee = members.find((m) => String(m.user_id) === f.assignee_id)
  const sprint = sprints.find((s) => String(s.id) === f.sprint_id)
  const issues = useIssues(project.key)
  const epicType = data.issue_types.find((x) => x.is_epic)
  // An epic gets dates instead of a sprint and never an epic of its own; subtasks follow their parent's epic.
  const epicMode = !!epicType && f.type_id === epicType.id && !defaults?.parent_id
  const epics = useMemo(() => epicsOf(issues.data ?? [], data.issue_types), [issues.data, data.issue_types])
  const epic = epics.find((e) => e.id === f.epic_id)

  const send = async () => {
    if (!f.title.trim() || busy) return
    // Opened from the board the running sprint is the expected target; chosen by hand it changes the sprint's scope.
    const joining = defaults?.parent_id || epicMode ? null : joinsActiveSprint(sprints, defaults?.sprint_id ?? null, f.sprint_id ? Number(f.sprint_id) : null)
    if (joining && !(await confirmJoinActiveSprint(t, joining))) return
    let created: Issue | undefined
    const ok = await submit(async () => {
      created = await createIssue(project.key, {
        title: f.title,
        description: f.description,
        lane_id: f.lane_id,
        priority: f.priority,
        assignee_id: f.assignee_id ? Number(f.assignee_id) : null,
        sprint_id: f.sprint_id && !epicMode ? Number(f.sprint_id) : null,
        parent_id: defaults?.parent_id ?? null,
        estimate: epicMode ? null : f.estimate, // an epic is estimated by its issues
        version_id: f.version_id,
        label_ids: f.label_ids,
        type_id: f.type_id,
        ...(epicMode
          ? { start_date: f.start_date || null, target_date: f.target_date || null }
          : { epic_id: defaults?.parent_id ? null : f.epic_id }),
      })
      if (pendingUploads.current.size > 0) {
        const r = await flushDeferredUploads(created.key, f.description, pendingUploads.current)
        pendingUploads.current.clear()
        if (r.text !== f.description) await updateIssue(created.key, { description: r.text }).catch(() => undefined)
        if (r.failed) toast(t('editor.uploadFailed', { m: created.key }), 'err')
      }
    })
    if (!ok || !created) return
    invalidate.issues(project.key)
    toast(`${created.key} ✓`)
    onCreated?.(created)
    if (another) setF((prev) => ({ ...prev, title: '', description: '' }))
    else onClose()
  }

  return (
    <Modal title={<span className="row-gap" style={{ gap: 8 }}><span className="project-badge project-badge-sm">{projectBadge(project.key)}</span>{t('issue.new')}</span>} onClose={onClose} width={640}>
      <form
        className="stack"
        onSubmit={(e) => { e.preventDefault(); send() }}
        onKeyDown={(e) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) send() }}
      >
        <input className="input create-title" autoFocus value={f.title} placeholder={t('issue.titlePlaceholder')} aria-label={t('issue.title')} onChange={(e) => setF({ ...f, title: e.target.value })} required />
        <MarkdownEditor
          variant="plain"
          value={f.description}
          onChange={(description) => setF((prev) => ({ ...prev, description }))}
          members={members}
          minRows={4}
          maxRows={14}
          placeholder={t('issue.descriptionPlaceholder')}
          ariaLabel={t('issue.description')}
          upload={{ defer: (token, file) => pendingUploads.current.set(token, file) }}
        />
        <div className="create-props">
          {data.issue_types.length > 0 && <TypePicker caret={false} types={data.issue_types} noEpic={!!defaults?.parent_id} value={f.type_id} onChange={(v) => setF({ ...f, type_id: v })} />}
          <Picker className="pill" ariaLabel={t('issue.status')} value={String(f.lane_id)} options={statusOptions(lanes)} onChange={(v) => setF({ ...f, lane_id: Number(v) })}>
            {lane && <StatusDot tone={laneTone(lane, lanes)} />}<span className="label">{lane?.name}</span>
          </Picker>
          <Picker className="pill" ariaLabel={t('issue.priority')} value={f.priority} options={priorityOptions(t)} onChange={(v) => setF({ ...f, priority: v as Priority })}>
            <PriorityIcon p={f.priority} /><span className="label">{t(`prio.${f.priority}`)}</span>
          </Picker>
          <Picker className="pill" ariaLabel={t('issue.assignee')} searchable value={f.assignee_id} options={assigneeOptions(members, t, null, me.user.id)} onChange={(v) => setF({ ...f, assignee_id: v })}>
            <Avatar id={assignee?.user_id} name={assignee?.name} size={18} /><span className="label">{assignee?.name ?? t('issue.unassigned')}</span>
          </Picker>
          {!epicMode && <EstimatePicker caret={false} mode={project.estimation} value={f.estimate} onChange={(v) => setF({ ...f, estimate: v })} />}
          <VersionPicker caret={false} projectKey={project.key} versions={data.versions} value={f.version_id} canCreate onChange={(v) => setF({ ...f, version_id: v })} />
          <LabelPicker className="pill" projectKey={project.key} labels={data.labels} value={f.label_ids} canCreate onChange={(label_ids) => setF((prev) => ({ ...prev, label_ids }))} />
          {epicMode && (
            <>
              <DatePicker className="pill" icon={<IconCalendar />} placeholder={t('issue.start')} ariaLabel={t('issue.start')} value={f.start_date} max={f.target_date || undefined} onChange={(v) => setF({ ...f, start_date: v })} />
              <DatePicker className="pill" icon={<IconTarget />} placeholder={t('issue.target')} ariaLabel={t('issue.target')} value={f.target_date} min={f.start_date || undefined} onChange={(v) => setF({ ...f, target_date: v })} />
            </>
          )}
          {!epicMode && epicType && !defaults?.parent_id && epics.length > 0 && (
            <Picker
              className="pill"
              ariaLabel={t('issue.epic')}
              searchable
              searchPlaceholder={t('issue.epicSearch')}
              width={320}
              value={f.epic_id ? String(f.epic_id) : ''}
              options={[{ value: '', label: t('issue.noEpic') }, ...epics.map((e) => ({ value: String(e.id), label: e.title, hint: e.key, keywords: e.key, icon: <TypeIcon type={epicType} /> }))]}
              onChange={(v) => setF({ ...f, epic_id: v ? Number(v) : null })}
            >
              <TypeIcon type={epicType} /><span className="label">{epic?.title ?? t('issue.noEpic')}</span>
            </Picker>
          )}
          {project.use_sprints && !defaults?.parent_id && !epicMode && (
            <Picker className="pill" ariaLabel={t('issue.sprint')} value={f.sprint_id} options={sprintOptions(sprints, t)} onChange={(v) => setF({ ...f, sprint_id: v })}>
              <IconTarget /><span className="label">{sprint?.name ?? t('issue.noSprint')}</span>
            </Picker>
          )}
        </div>
        <ErrorNote error={error} />
        <div className="create-foot">
          <label className="check"><input type="checkbox" checked={another} onChange={(e) => setAnother(e.target.checked)} /> {t('issue.createAnother')}</label>
          <button type="button" className="btn btn-ghost" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary" disabled={busy || !f.title.trim()}>{t('issue.create')} <kbd>{modKeyLabel} ↵</kbd></button>
        </div>
      </form>
    </Modal>
  )
}
