import { BlockedBadge } from '../features/links/BlockedBadge'
import { useEffect, useRef, useState } from 'react'
import MarkdownEditor from '../features/editor/MarkdownEditor'
import { flushDeferredUploads } from '../features/editor/uploads'
import { useQueryClient } from '@tanstack/react-query'
import { patch, post, type Estimation, type Issue, type Member, type Priority, type ProjectData, type Version } from '../api'
import { EstimateChip, EstimatePicker, VersionChip, VersionPicker } from './Fields'
import { useMeData } from '../hooks'
import { errorText, useT } from '../i18n'
import { Picker } from './Picker'
import { assigneeOptions, priorityOptions, sprintOptions, statusOptions } from './options'
import { Avatar, ErrorNote, IconChevronDown, IconClip, IconComment, IconSearch, IconSub, IconTag, IconTarget, isMac, laneTone, memberName, Modal, PriorityIcon, StatusDot, toast } from './ui'

// ---------- filters ----------

export interface Filter {
  text: string
  assignee: string // 'all' | 'me' | 'none' | '<id>'
  priority: 'all' | Priority
  version?: string // 'all' | 'none' | '<id>'
}

export const emptyFilter: Filter = { text: '', assignee: 'all', priority: 'all', version: 'all' }

function loadFilter(storageKey: string): Filter {
  try {
    return { ...emptyFilter, ...JSON.parse(sessionStorage.getItem(storageKey) ?? '{}') }
  } catch {
    return emptyFilter
  }
}

/** Per-page filter persisted in sessionStorage; reloads when the storage key (project) changes. */
export function useFilter(storageKey: string): [Filter, (f: Filter) => void] {
  const [state, setState] = useState<{ key: string; f: Filter }>(() => ({ key: storageKey, f: loadFilter(storageKey) }))
  const f = state.key === storageKey ? state.f : loadFilter(storageKey)
  useEffect(() => {
    if (state.key !== storageKey) setState({ key: storageKey, f: loadFilter(storageKey) })
  }, [state.key, storageKey])
  const set = (nf: Filter) => {
    sessionStorage.setItem(storageKey, JSON.stringify(nf))
    setState({ key: storageKey, f: nf })
  }
  return [f, set]
}

/** Drops assignee/version filter values that no longer exist in the project. */
export function sanitizeFilter(f: Filter, members: Member[], versions: Version[]): Filter {
  let out = f
  if (/^\d+$/.test(f.assignee) && !members.some((m) => String(m.user_id) === f.assignee)) out = { ...out, assignee: 'all' }
  if (f.version && /^\d+$/.test(f.version) && !versions.some((v) => String(v.id) === f.version)) out = { ...out, version: 'all' }
  return out
}

export function isFiltered(f: Filter) {
  return f.text !== '' || f.assignee !== 'all' || f.priority !== 'all' || (f.version ?? 'all') !== 'all'
}

export function applyFilter(issues: Issue[], f: Filter, meId: number): Issue[] {
  const q = f.text.trim().toLowerCase()
  return issues.filter((i) => {
    if (q && !i.title.toLowerCase().includes(q) && !i.key.toLowerCase().includes(q)) return false
    if (f.assignee === 'me' && i.assignee_id !== meId) return false
    if (f.assignee === 'none' && i.assignee_id !== null) return false
    if (/^\d+$/.test(f.assignee) && i.assignee_id !== Number(f.assignee)) return false
    if (f.priority !== 'all' && i.priority !== f.priority) return false
    const v = f.version ?? 'all'
    if (v === 'none' && i.version_id !== null) return false
    if (/^\d+$/.test(v) && i.version_id !== Number(v)) return false
    return true
  })
}

export function FilterBar({ filter, onChange, members, versions = [], shown, total }: { filter: Filter; onChange: (f: Filter) => void; members: Member[]; versions?: Version[]; shown: number; total: number }) {
  const t = useT()
  const me = useMeData()
  const assigneeLabel =
    filter.assignee === 'all' ? `${t('filter.assignee')}: ${t('filter.all')}`
      : filter.assignee === 'me' ? t('filter.me')
        : filter.assignee === 'none' ? t('filter.unassigned')
          : memberName(members, Number(filter.assignee)) || t('filter.assignee')
  const active = members.filter((m) => m.is_active)
  return (
    <div className="filter-bar" role="search">
      <label className="filter-search">
        <IconSearch />
        <input
          className="input"
          data-filter-input
          placeholder={t('filter.search')}
          value={filter.text}
          onChange={(e) => onChange({ ...filter, text: e.target.value })}
          onKeyDown={(e) => { if (e.key === 'Escape') { onChange({ ...filter, text: '' }); (e.target as HTMLInputElement).blur() } }}
          aria-label={t('filter.search')}
        />
        <kbd>/</kbd>
      </label>
      {active.length > 1 && (
        <div className="avatar-filter">
          {active.slice(0, 7).map((m) => (
            <button
              key={m.user_id}
              className={`avatar-btn ${filter.assignee === String(m.user_id) ? 'on' : ''}`}
              onClick={() => onChange({ ...filter, assignee: filter.assignee === String(m.user_id) ? 'all' : String(m.user_id) })}
              title={m.name}
              aria-pressed={filter.assignee === String(m.user_id)}
            >
              <Avatar id={m.user_id} name={m.name} size={26} />
            </button>
          ))}
        </div>
      )}
      <Picker
        className={`pill ${filter.assignee !== 'all' ? 'active' : ''}`}
        ariaLabel={t('filter.assignee')}
        searchable={members.length > 6}
        value={filter.assignee}
        onChange={(v) => onChange({ ...filter, assignee: v })}
        options={[
          { value: 'all', label: t('filter.all') },
          { value: 'me', label: t('filter.me'), icon: <Avatar id={me.user.id} name={me.user.name} size={20} /> },
          { value: 'none', label: t('filter.unassigned'), icon: <Avatar size={20} /> },
          ...members.map((m) => ({ value: String(m.user_id), label: m.name, icon: <Avatar id={m.user_id} name={m.name} size={20} /> })),
        ]}
      >
        <span className="label">{assigneeLabel}</span><span className="caret"><IconChevronDown /></span>
      </Picker>
      <Picker
        className={`pill ${filter.priority !== 'all' ? 'active' : ''}`}
        ariaLabel={t('filter.priority')}
        value={filter.priority}
        onChange={(v) => onChange({ ...filter, priority: v as Filter['priority'] })}
        options={[{ value: 'all', label: t('filter.all') }, ...priorityOptions(t)]}
      >
        {filter.priority !== 'all' && <PriorityIcon p={filter.priority} />}
        <span className="label">{filter.priority === 'all' ? `${t('filter.priority')}: ${t('filter.all')}` : t(`prio.${filter.priority}`)}</span>
        <span className="caret"><IconChevronDown /></span>
      </Picker>
      {versions.length > 0 && (
        <Picker
          className={`pill ${(filter.version ?? 'all') !== 'all' ? 'active' : ''}`}
          ariaLabel={t('filter.version')}
          searchable={versions.length > 6}
          value={filter.version ?? 'all'}
          onChange={(v) => onChange({ ...filter, version: v })}
          options={[
            { value: 'all', label: t('filter.all') },
            { value: 'none', label: t('version.none') },
            ...[...versions].sort((a, b) => Number(a.released) - Number(b.released)).map((v) => ({ value: String(v.id), label: v.name, dim: v.released, hint: v.released ? t('version.released') : undefined, icon: <IconTag /> })),
          ]}
        >
          <IconTag />
          <span className="label">
            {(filter.version ?? 'all') === 'all' ? `${t('filter.version')}: ${t('filter.all')}` : filter.version === 'none' ? t('version.none') : versions.find((v) => String(v.id) === filter.version)?.name ?? t('filter.version')}
          </span>
          <span className="caret"><IconChevronDown /></span>
        </Picker>
      )}
      {isFiltered(filter) && (
        <>
          <span className="filter-count">{t('filter.count', { n: shown, t: total })}</span>
          <button className="btn btn-ghost btn-sm" onClick={() => onChange(emptyFilter)}>{t('filter.reset')}</button>
        </>
      )}
    </div>
  )
}

// ---------- card ----------

export function SubtaskProgress({ done, total }: { done: number; total: number }) {
  const t = useT()
  if (total === 0) return null
  return (
    <span className={`mini-progress ${done === total ? 'complete' : ''}`} title={t('backlog.subtasks', { d: done, n: total })}>
      <IconSub />
      <span className="bar"><span style={{ width: `${(done / total) * 100}%` }} /></span>
      {done}/{total}
    </span>
  )
}

export function IssueCard({ issue, members, versions = [], estimation = 'none', onOpen, dragging, blockedBy }: { issue: Issue; members: Member[]; versions?: Version[]; estimation?: Estimation; onOpen: () => void; dragging?: boolean; blockedBy?: string[] }) {
  return (
    <div
      className={`card prio-${issue.priority} ${dragging ? 'dragging' : ''} ${blockedBy?.length ? 'card-blocked' : ''}`}
      onClick={onOpen}
      onKeyDown={(e) => { if (e.key === 'Enter') onOpen() }}
    >
      <div className="card-top">
        <span className="issue-key">{issue.key}</span>
        {issue.parent_key && <span className="parent-ref" title={issue.parent_key}><IconSub />{issue.parent_key}</span>}
        <BlockedBadge blockedBy={blockedBy} />
        <PriorityIcon p={issue.priority} />
      </div>
      <div className="card-title">{issue.title}</div>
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

// ---------- quick add ----------

export function QuickAdd({ projectKey, defaults, onDone, autoFocus }: { projectKey: string; defaults: Record<string, unknown>; onDone?: () => void; autoFocus?: boolean }) {
  const t = useT()
  const qc = useQueryClient()
  const [title, setTitle] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async () => {
    if (!title.trim() || busy) return
    setBusy(true)
    try {
      await post<Issue>(`/projects/${projectKey}/issues`, { title, ...defaults })
      setTitle('')
      qc.invalidateQueries({ queryKey: ['issues', projectKey] })
    } catch (e) {
      toast(errorText(t, e), 'err')
    } finally {
      setBusy(false)
    }
  }
  return (
    <input
      className="input input-sm quick-add"
      autoFocus={autoFocus}
      placeholder={t('issue.quickAddPlaceholder')}
      value={title}
      disabled={busy}
      onChange={(e) => setTitle(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === 'Enter') submit()
        if (e.key === 'Escape') { setTitle(''); (e.target as HTMLInputElement).blur(); onDone?.() }
      }}
      onBlur={() => { if (!title.trim()) onDone?.() }}
    />
  )
}

// ---------- create modal ----------

export function CreateIssueModal({ data, defaults, onClose, onCreated }: {
  data: ProjectData
  defaults?: { lane_id?: number; sprint_id?: number | null; parent_id?: number }
  onClose: () => void
  onCreated?: (i: Issue) => void
}) {
  const t = useT()
  const me = useMeData()
  const qc = useQueryClient()
  const { project, lanes, members, sprints } = data
  const [f, setF] = useState({
    title: '',
    description: '',
    lane_id: defaults?.lane_id ?? lanes[0]?.id,
    priority: 'medium' as Priority,
    assignee_id: '' as string,
    sprint_id: defaults?.sprint_id === undefined || defaults.sprint_id === null ? '' : String(defaults.sprint_id),
    estimate: null as number | null,
    version_id: null as number | null,
  })
  const [another, setAnother] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  // Images pasted before the issue exists are uploaded right after creation.
  const pendingUploads = useRef(new Map<string, File>())

  const lane = lanes.find((l) => l.id === f.lane_id)
  const assignee = members.find((m) => String(m.user_id) === f.assignee_id)
  const sprint = sprints.find((s) => String(s.id) === f.sprint_id)

  const submit = async (e?: React.FormEvent) => {
    e?.preventDefault()
    if (!f.title.trim() || busy) return
    setBusy(true)
    setError(null)
    try {
      const issue = await post<Issue>(`/projects/${project.key}/issues`, {
        title: f.title,
        description: f.description,
        lane_id: f.lane_id,
        priority: f.priority,
        assignee_id: f.assignee_id ? Number(f.assignee_id) : null,
        sprint_id: f.sprint_id ? Number(f.sprint_id) : null,
        parent_id: defaults?.parent_id ?? null,
        estimate: f.estimate,
        version_id: f.version_id,
      })
      if (pendingUploads.current.size > 0) {
        const r = await flushDeferredUploads(issue.key, f.description, pendingUploads.current)
        pendingUploads.current.clear()
        if (r.text !== f.description) await patch(`/issues/${issue.key}`, { description: r.text }).catch(() => undefined)
        if (r.failed) toast(t('editor.uploadFailed', { m: issue.key }), 'err')
      }
      qc.invalidateQueries({ queryKey: ['issues', project.key] })
      toast(`${issue.key} ✓`)
      onCreated?.(issue)
      if (another) setF({ ...f, title: '', description: '' })
      else onClose()
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={<span className="row-gap" style={{ gap: 8 }}><span className="project-badge project-badge-sm">{project.key.slice(0, 2)}</span>{t('issue.new')}</span>} onClose={onClose} width={640}>
      <form onSubmit={submit} className="stack" onKeyDown={(e) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) submit() }}>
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
          <Picker className="pill" ariaLabel={t('issue.status')} value={String(f.lane_id)} options={statusOptions(lanes)} onChange={(v) => setF({ ...f, lane_id: Number(v) })}>
            {lane && <StatusDot tone={laneTone(lane, lanes)} />}<span className="label">{lane?.name}</span>
          </Picker>
          <Picker className="pill" ariaLabel={t('issue.priority')} value={f.priority} options={priorityOptions(t)} onChange={(v) => setF({ ...f, priority: v as Priority })}>
            <PriorityIcon p={f.priority} /><span className="label">{t(`prio.${f.priority}`)}</span>
          </Picker>
          <Picker className="pill" ariaLabel={t('issue.assignee')} searchable value={f.assignee_id} options={assigneeOptions(members, t, null, me.user.id)} onChange={(v) => setF({ ...f, assignee_id: v })}>
            <Avatar id={assignee?.user_id} name={assignee?.name} size={18} /><span className="label">{assignee?.name ?? t('issue.unassigned')}</span>
          </Picker>
          <EstimatePicker caret={false} mode={project.estimation} value={f.estimate} onChange={(v) => setF({ ...f, estimate: v })} />
          <VersionPicker caret={false} projectKey={project.key} versions={data.versions} value={f.version_id} canCreate onChange={(v) => setF({ ...f, version_id: v })} />
          {project.use_sprints && !defaults?.parent_id && (
            <Picker className="pill" ariaLabel={t('issue.sprint')} value={f.sprint_id} options={sprintOptions(sprints, t)} onChange={(v) => setF({ ...f, sprint_id: v })}>
              <IconTarget /><span className="label">{sprint?.name ?? t('issue.noSprint')}</span>
            </Picker>
          )}
        </div>
        <ErrorNote error={error} />
        <div className="create-foot">
          <label className="check"><input type="checkbox" checked={another} onChange={(e) => setAnother(e.target.checked)} /> {t('issue.createAnother')}</label>
          <button type="button" className="btn btn-ghost" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary" disabled={busy || !f.title.trim()}>{t('issue.create')} <kbd>{isMac ? '⌘' : 'Ctrl'} ↵</kbd></button>
        </div>
      </form>
    </Modal>
  )
}
