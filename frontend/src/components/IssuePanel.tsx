import IssueLinks from '../features/links/IssueLinks'
import IssueRefs from '../features/gitlab/IssueRefs'
import { linkActivityText } from '../features/links/activity'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router'
import { useQueryClient } from '@tanstack/react-query'
import { api, del, patch, post, type Activity, type Comment, type IssueDetail, type Member, type Priority, type ProjectData } from '../api'
import { useIssue, useIssues, useMeData, useProject } from '../hooks'
import { errorText, formatDate, relativeTime, useLang, useT, type T, type TKey } from '../i18n'
import { confirmDialog } from './Dialog'
import MarkdownEditor from '../features/editor/MarkdownEditor'
import { setTask } from '../features/editor/markdown'
import { EstimatePicker, VersionPicker } from './Fields'
import { SubtaskProgress } from './IssueBits'
import { Picker } from './Picker'
import { assigneeOptions, priorityOptions, sprintOptions, statusOptions } from './options'
import { Avatar, escapeLeavesField, formatSize, IconChevronDown, IconClip, IconEye, IconFile, IconLink, IconTarget, IconTrash, IconX, laneTone, Markdown, memberName, PriorityIcon, Skeleton, StatusDot, toast } from './ui'

export default function IssuePanel({ issueKey, onClose }: { issueKey: string; onClose: () => void }) {
  const t = useT()
  const issue = useIssue(issueKey)
  const project = useProject(issue.data?.project_key)

  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      if (document.querySelector('.modal-backdrop, .menu')) return
      // Escape while typing only leaves the field; a second Escape closes the panel.
      if (escapeLeavesField(e)) return
      onClose()
    }
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [onClose])

  return (
    <aside className="panel" aria-label={issueKey}>
      {issue.isError ? (
        <div className="panel-pad">
          <div className="panel-top" style={{ padding: 0, border: 0 }}><span /><button className="icon-btn" onClick={onClose}><IconX /></button></div>
          <p>{errorText(t, issue.error)}</p>
        </div>
      ) : !issue.data || !project.data ? (
        <div className="panel-inner">
          <div className="panel-top"><Skeleton w={120} h={12} /><button className="icon-btn" onClick={onClose}><IconX /></button></div>
          <div className="panel-scroll stack">
            <Skeleton w="70%" h={22} />
            <div className="row-gap"><Skeleton w={110} h={28} r={14} /><Skeleton w={90} h={28} r={14} /><Skeleton w={130} h={28} r={14} /></div>
            <Skeleton w="100%" h={110} r={12} />
            <Skeleton w="90%" h={12} /><Skeleton w="60%" h={12} />
          </div>
        </div>
      ) : (
        <PanelBody issue={issue.data} data={project.data} onClose={onClose} />
      )}
    </aside>
  )
}

function PanelBody({ issue, data, onClose }: { issue: IssueDetail; data: ProjectData; onClose: () => void }) {
  const t = useT()
  const lang = useLang()
  const me = useMeData()
  const qc = useQueryClient()
  const canEdit = issue.role !== 'viewer'
  const [tab, setTab] = useState<'comments' | 'activity'>('comments')
  const projectKey = issue.project_key
  const allIssues = useIssues(projectKey)

  const refresh = (d?: IssueDetail) => {
    if (d) qc.setQueryData(['issue', issue.key], d)
    else qc.invalidateQueries({ queryKey: ['issue', issue.key] })
    qc.invalidateQueries({ queryKey: ['issues', projectKey] })
    if (issue.parent_key) qc.invalidateQueries({ queryKey: ['issue', issue.parent_key] })
  }

  const update = async (body: Record<string, unknown>) => {
    try {
      const d = await patch<IssueDetail>(`/issues/${issue.key}`, body)
      refresh(d)
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  const watching = issue.watcher_ids.includes(me.user.id)
  const toggleWatch = async () => {
    await (watching ? del(`/issues/${issue.key}/watch`) : post(`/issues/${issue.key}/watch`))
    toast(watching ? t('issue.unwatch') : t('issue.watching'))
    refresh()
  }

  const remove = async () => {
    const ok = await confirmDialog({ title: t('issue.deleteTitle'), message: t('issue.deleteConfirm', { key: issue.key }), confirmLabel: t('app.delete'), danger: true })
    if (!ok) return
    try {
      await del(`/issues/${issue.key}`)
      qc.invalidateQueries({ queryKey: ['issues', projectKey] })
      if (issue.parent_key) qc.invalidateQueries({ queryKey: ['issue', issue.parent_key] })
      onClose()
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  const copyLink = async () => {
    await navigator.clipboard?.writeText(`${window.location.origin}/i/${issue.key}`)
    toast(t('app.copied'))
  }

  const parentCandidates = useMemo(
    () => (allIssues.data ?? []).filter((i) => i.parent_id === null && i.id !== issue.id).sort((a, b) => b.number - a.number),
    [allIssues.data, issue.id],
  )
  const lane = data.lanes.find((l) => l.id === issue.lane_id)
  const currentSprint = data.sprints.find((s) => s.id === issue.sprint_id)
  const assigneeName = memberName(data.members, issue.assignee_id)
  const isMember = data.members.some((m) => m.user_id === me.user.id)

  return (
    <div className="panel-inner">
      <div className="panel-top">
        <div className="panel-crumbs">
          <Link to={`/p/${projectKey}/board`}>{projectKey}</Link>
          {issue.parent_key && <><span>/</span><Link to={`?issue=${issue.parent_key}`}>{issue.parent_key}</Link></>}
          <span>/</span>
          <span className="issue-key strong">{issue.key}</span>
        </div>
        <div className="panel-actions">
          <button className={`icon-btn ${watching ? 'on' : ''}`} title={watching ? t('issue.unwatch') : t('issue.watch')} aria-pressed={watching} onClick={toggleWatch}><IconEye /></button>
          <button className="icon-btn" title={t('app.copyLink')} onClick={copyLink}><IconLink /></button>
          {canEdit && <button className="icon-btn danger" title={t('app.delete')} onClick={remove}><IconTrash /></button>}
          <button className="icon-btn" title={`${t('app.close')} (Esc)`} onClick={onClose}><IconX /></button>
        </div>
      </div>

      <div className="panel-scroll">
        <TitleEditor value={issue.title} canEdit={canEdit} onSave={(title) => update({ title })} />

        <div className="panel-quick">
          <Picker className="status-pill" ariaLabel={t('issue.status')} disabled={!canEdit} value={String(issue.lane_id)} options={statusOptions(data.lanes)} onChange={(v) => update({ lane_id: Number(v) })}>
            {lane && <StatusDot tone={laneTone(lane, data.lanes)} />}<span className="label">{lane?.name}</span><span className="caret"><IconChevronDown /></span>
          </Picker>
          <Picker className="pill" ariaLabel={t('issue.priority')} disabled={!canEdit} value={issue.priority} options={priorityOptions(t)} onChange={(v) => update({ priority: v as Priority })}>
            <PriorityIcon p={issue.priority} /><span className="label">{t(`prio.${issue.priority}`)}</span><span className="caret"><IconChevronDown /></span>
          </Picker>
          <Picker className="pill" ariaLabel={t('issue.assignee')} searchable disabled={!canEdit} value={issue.assignee_id ? String(issue.assignee_id) : ''} options={assigneeOptions(data.members, t, issue.assignee_id, me.user.id)} onChange={(v) => update({ assignee_id: v ? Number(v) : null })}>
            <Avatar id={issue.assignee_id} name={assigneeName} size={18} /><span className="label">{assigneeName || t('issue.unassigned')}</span><span className="caret"><IconChevronDown /></span>
          </Picker>
          {canEdit && isMember && issue.assignee_id !== me.user.id && (
            <button className="link-btn" onClick={() => update({ assignee_id: me.user.id })}>{t('issue.assignMe')}</button>
          )}
        </div>

        <div className="props">
          {data.project.estimation !== 'none' && (
            <Prop label={t('est.label')}>
              <EstimatePicker className="full" mode={data.project.estimation} disabled={!canEdit} value={issue.estimate} onChange={(v) => update({ estimate: v })} />
            </Prop>
          )}
          <Prop label={t('version.label')}>
            <VersionPicker className="full" projectKey={projectKey} versions={data.versions} disabled={!canEdit} canCreate={canEdit} value={issue.version_id} onChange={(v) => update({ version_id: v })} />
          </Prop>
          {data.project.use_sprints && (
            <Prop label={t('issue.sprint')}>
              {issue.parent_id ? (
                <span className="static"><IconTarget />{currentSprint?.name ?? t('issue.noSprint')}</span>
              ) : (
                <Picker className="full" ariaLabel={t('issue.sprint')} disabled={!canEdit} value={issue.sprint_id ? String(issue.sprint_id) : ''} options={sprintOptions(data.sprints, t, issue.sprint_id)} onChange={(v) => update({ sprint_id: v ? Number(v) : null })}>
                  <IconTarget /><span className="label">{currentSprint?.name ?? t('issue.noSprint')}</span><span className="caret"><IconChevronDown /></span>
                </Picker>
              )}
            </Prop>
          )}
          {issue.subtask_count === 0 && (
            <Prop label={t('issue.parent')}>
              <Picker
                className="full"
                ariaLabel={t('issue.parent')}
                searchable
                width={340}
                disabled={!canEdit}
                value={issue.parent_id ? String(issue.parent_id) : ''}
                options={[{ value: '', label: t('issue.noParent') }, ...parentCandidates.map((p) => ({ value: String(p.id), label: p.title, hint: p.key, keywords: p.key }))]}
                onChange={(v) => update({ parent_id: v ? Number(v) : null })}
              >
                <span className="label">{issue.parent_key ?? t('issue.noParent')}</span><span className="caret"><IconChevronDown /></span>
              </Picker>
            </Prop>
          )}
          <Prop label={t('issue.reporter')}>
            <span className="static">
              <Avatar id={issue.reporter_id} name={memberName(data.members, issue.reporter_id) || '?'} size={20} />
              {memberName(data.members, issue.reporter_id) || t('app.none')}
            </span>
          </Prop>
          <Prop label={t('issue.created')}><span className="static" title={formatDate(issue.created_at, lang, true)}>{formatDate(issue.created_at, lang)}</span></Prop>
          <Prop label={t('issue.updated')}><span className="static" title={formatDate(issue.updated_at, lang, true)}>{relativeTime(issue.updated_at, lang)}</span></Prop>
        </div>

        <h3 className="panel-h">{t('issue.description')}</h3>
        <DescriptionEditor value={issue.description} canEdit={canEdit} issueKey={issue.key} members={data.members} onSave={(description) => update({ description })} />

        {issue.parent_id === null && (
          <>
            <h3 className="panel-h">
              {t('issue.subtasks')}
              {issue.subtask_count > 0 && <SubtaskProgress done={issue.subtask_done} total={issue.subtask_count} />}
            </h3>
            {(issue.subtasks.length > 0 || canEdit) && (
              <div className="subtasks">
                {issue.subtasks.map((s) => {
                  const sl = data.lanes.find((l) => l.id === s.lane_id)
                  return (
                    <Link key={s.id} to={`?issue=${s.key}`} className="subtask">
                      {sl && <span title={sl.name}><StatusDot tone={laneTone(sl, data.lanes)} /></span>}
                      <span className="issue-key">{s.key}</span>
                      <span className={`subtask-title ${sl?.is_done ? 'done' : ''}`}>{s.title}</span>
                      <PriorityIcon p={s.priority} />
                      <Avatar id={s.assignee_id} name={memberName(data.members, s.assignee_id)} size={20} />
                    </Link>
                  )
                })}
                {canEdit && <SubtaskAdd projectKey={projectKey} parentId={issue.id} onAdded={() => refresh()} />}
              </div>
            )}
          </>
        )}

        <IssueLinks issue={issue} data={data} canEdit={canEdit} />

        <Attachments issue={issue} canEdit={canEdit} onChange={() => refresh()} />

        <IssueRefs issue={issue} />

        <div className="tabs" role="tablist">
          <button role="tab" aria-selected={tab === 'comments'} className={tab === 'comments' ? 'on' : ''} onClick={() => setTab('comments')}>
            {t('issue.comments')} {issue.comments.length > 0 && <span className="count">{issue.comments.length}</span>}
          </button>
          <button role="tab" aria-selected={tab === 'activity'} className={tab === 'activity' ? 'on' : ''} onClick={() => setTab('activity')}>{t('issue.activity')}</button>
        </div>
        {tab === 'comments' ? (
          <Comments issue={issue} members={data.members} canEdit={canEdit} isOwner={issue.role === 'owner'} onChange={() => refresh()} />
        ) : (
          <ActivityList activities={issue.activities} />
        )}
      </div>
    </div>
  )
}

function Prop({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="prop">
      <div className="prop-label">{label}</div>
      <div className="prop-value">{children}</div>
    </div>
  )
}

function TitleEditor({ value, canEdit, onSave }: { value: string; canEdit: boolean; onSave: (v: string) => void }) {
  const t = useT()
  const [v, setV] = useState(value)
  useEffect(() => setV(value), [value])
  if (!canEdit) return <h2 className="panel-title">{value}</h2>
  const commit = () => {
    const trimmed = v.trim()
    if (trimmed && trimmed !== value) onSave(trimmed)
    else setV(value)
  }
  return (
    <textarea
      className="panel-title-input"
      value={v}
      rows={1}
      title={t('issue.clickToEdit')}
      aria-label={t('issue.title')}
      onChange={(e) => setV(e.target.value.replace(/\n/g, ''))}
      onBlur={commit}
      onKeyDown={(e) => {
        if (e.key === 'Enter') { e.preventDefault(); (e.target as HTMLTextAreaElement).blur() }
        if (e.key === 'Escape') { setV(value); (e.target as HTMLTextAreaElement).blur() }
      }}
      ref={(el) => { if (el) { el.style.height = 'auto'; el.style.height = el.scrollHeight + 'px' } }}
    />
  )
}

function DescriptionEditor({ value, canEdit, issueKey, members, onSave }: { value: string; canEdit: boolean; issueKey: string; members: Member[]; onSave: (v: string) => void }) {
  const t = useT()
  const [editing, setEditing] = useState(false)
  const [v, setV] = useState(value)
  const [uploading, setUploading] = useState(0)
  useEffect(() => { if (!editing) setV(value) }, [value, editing])
  const save = () => { if (uploading > 0) return; onSave(v); setEditing(false) }
  const cancel = () => { setV(value); setEditing(false) }
  if (editing) {
    return (
      <MarkdownEditor
        value={v}
        onChange={setV}
        onSubmit={save}
        onCancel={cancel}
        members={members}
        autoFocus
        minRows={6}
        maxRows={24}
        mono
        placeholder={t('issue.descriptionPlaceholder')}
        ariaLabel={t('issue.description')}
        upload={{ issueKey }}
        onUploadingChange={setUploading}
        actions={<>
          <button type="button" className="btn btn-sm btn-ghost" onClick={cancel}>{t('app.cancel')}</button>
          <button type="button" className="btn btn-sm btn-primary" disabled={uploading > 0} onClick={save}>{t('app.save')}</button>
        </>}
      />
    )
  }
  if (!value.trim()) {
    return canEdit ? <button className="desc-empty" onClick={() => setEditing(true)}>{t('issue.noDescription')}</button> : <p className="muted">{t('app.none')}</p>
  }
  return (
    <div
      className={`desc ${canEdit ? 'editable' : ''}`}
      data-hint={t('issue.clickToEdit')}
      tabIndex={canEdit ? 0 : undefined}
      onKeyDown={(e) => { if (canEdit && e.key === 'Enter' && e.target === e.currentTarget) setEditing(true) }}
      onClick={(e) => { if (canEdit && !(e.target as HTMLElement).closest('a, input') && !window.getSelection()?.toString()) setEditing(true) }}
    >
      <Markdown text={value} onToggleTask={canEdit ? (i, checked) => onSave(setTask(value, i, checked)) : undefined} />
    </div>
  )
}

function SubtaskAdd({ projectKey, parentId, onAdded }: { projectKey: string; parentId: number; onAdded: () => void }) {
  const t = useT()
  const [title, setTitle] = useState('')
  const submit = async () => {
    if (!title.trim()) return
    try {
      await post(`/projects/${projectKey}/issues`, { title, parent_id: parentId })
      setTitle('')
      onAdded()
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }
  return (
    <input className="input input-sm subtask-add" placeholder={`+ ${t('issue.addSubtask')}`} value={title}
      onChange={(e) => setTitle(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') submit(); if (e.key === 'Escape') { setTitle(''); (e.target as HTMLInputElement).blur() } }} />
  )
}

// ---------- attachments ----------

function Attachments({ issue, canEdit, onChange }: { issue: IssueDetail; canEdit: boolean; onChange: () => void }) {
  const t = useT()
  const me = useMeData()
  const lang = useLang()
  const [busy, setBusy] = useState(false)
  const [over, setOver] = useState(false)
  const input = useRef<HTMLInputElement>(null)

  const upload = async (files: FileList | File[]) => {
    const list = Array.from(files)
    if (!list.length) return
    const tooBig = list.find((f) => f.size > me.max_upload_mb * 1024 * 1024)
    if (tooBig) { toast(`${tooBig.name}: ${t('err.too_large')} (max ${me.max_upload_mb} MB)`, 'err'); return }
    const form = new FormData()
    list.forEach((f) => form.append('file', f, f.name))
    setBusy(true)
    try {
      await api(`/issues/${issue.key}/attachments`, { method: 'POST', form })
      onChange()
    } catch (e) {
      toast(errorText(t, e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const remove = async (id: number, name: string) => {
    const ok = await confirmDialog({ title: t('attachment.deleteTitle', { name }), confirmLabel: t('app.delete'), danger: true })
    if (!ok) return
    try {
      await del(`/attachments/${id}`)
      onChange()
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  if (!canEdit && issue.attachments.length === 0) return null

  return (
    <>
      <h3 className="panel-h">{t('issue.attachments')} {issue.attachments.length > 0 && <span className="count">{issue.attachments.length}</span>}</h3>
      <div className="attachments">
        {issue.attachments.length > 0 && (
          <div className="att-grid">
            {issue.attachments.map((a) => (
              <div key={a.id} className="attachment">
                <a href={`/api/attachments/${a.id}${a.mime.startsWith('image/') || a.mime === 'application/pdf' ? '?inline=1' : ''}`} target="_blank" rel="noreferrer" className="att-thumb">
                  {a.mime.startsWith('image/') && a.mime !== 'image/svg+xml' ? <img src={`/api/attachments/${a.id}?inline=1`} alt={a.filename} loading="lazy" /> : <IconFile />}
                </a>
                <div className="att-info">
                  <a href={`/api/attachments/${a.id}`} className="att-name" title={a.filename}>{a.filename}</a>
                  <span className="muted small">{formatSize(a.size)} · {relativeTime(a.created_at, lang)}</span>
                </div>
                {canEdit && (a.user_id === me.user.id || issue.role === 'owner') && (
                  <button className="icon-btn danger" title={t('app.delete')} onClick={() => remove(a.id, a.filename)}><IconTrash /></button>
                )}
              </div>
            ))}
          </div>
        )}
        {canEdit && (
          <div
            className={`dropzone ${over ? 'over' : ''}`}
            role="button"
            tabIndex={0}
            onClick={() => input.current?.click()}
            onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); input.current?.click() } }}
            onDragOver={(e) => { e.preventDefault(); setOver(true) }}
            onDragLeave={() => setOver(false)}
            onDrop={(e) => { e.preventDefault(); setOver(false); upload(e.dataTransfer.files) }}
          >
            <IconClip /> {busy ? t('issue.uploading') : t('issue.dropFiles')}
            <input ref={input} type="file" multiple hidden onChange={(e) => { if (e.target.files) upload(e.target.files); e.target.value = '' }} />
          </div>
        )}
      </div>
    </>
  )
}

// ---------- comments ----------

function Comments({ issue, members, canEdit, isOwner, onChange }: { issue: IssueDetail; members: Member[]; canEdit: boolean; isOwner: boolean; onChange: () => void }) {
  const t = useT()
  const lang = useLang()
  const me = useMeData()
  const [body, setBody] = useState('')
  const [busy, setBusy] = useState(false)
  const [editing, setEditing] = useState<number | null>(null)
  const [uploading, setUploading] = useState(0)

  const send = async () => {
    if (!body.trim() || busy || uploading > 0) return
    setBusy(true)
    try {
      await post(`/issues/${issue.key}/comments`, { body })
      setBody('')
      onChange()
    } catch (e) {
      toast(errorText(t, e), 'err')
    } finally {
      setBusy(false)
    }
  }

  const toggleCommentTask = async (c: Comment, index: number, checked: boolean) => {
    try {
      await patch(`/comments/${c.id}`, { body: setTask(c.body, index, checked) })
      onChange()
    } catch {
      toast(t('editor.taskToggleFailed'), 'err')
    }
  }

  const remove = async (c: Comment) => {
    const ok = await confirmDialog({ title: t('comment.deleteTitle'), confirmLabel: t('app.delete'), danger: true })
    if (!ok) return
    await del(`/comments/${c.id}`).catch((e) => toast(errorText(t, e), 'err'))
    onChange()
  }

  return (
    <div className="comments">
      {issue.comments.length === 0 && !canEdit && <p className="muted small">{t('issue.noComments')}</p>}
      {issue.comments.map((c) => (
        <div key={c.id} className="comment">
          <Avatar id={c.user_id} name={c.user_name} size={30} />
          <div className="comment-main">
            <div className="comment-head">
              <strong>{c.user_name || '?'}</strong>
              <span className="muted small" title={formatDate(c.created_at, lang, true)}>{relativeTime(c.created_at, lang)}</span>
              {c.updated_at !== c.created_at && <span className="muted small">· {t('issue.edited')}</span>}
              <span className="comment-actions">
                {canEdit && c.user_id === me.user.id && <button className="link-btn" onClick={() => setEditing(c.id)}>{t('app.edit')}</button>}
                {((canEdit && c.user_id === me.user.id) || isOwner) && <button className="link-btn" onClick={() => remove(c)}>{t('app.delete')}</button>}
              </span>
            </div>
            {editing === c.id ? (
              <CommentEdit comment={c} issueKey={issue.key} members={members} onDone={() => { setEditing(null); onChange() }} />
            ) : (
              <div className="comment-bubble"><Markdown text={c.body} onToggleTask={canEdit && c.user_id === me.user.id ? (i, checked) => toggleCommentTask(c, i, checked) : undefined} /></div>
            )}
          </div>
        </div>
      ))}
      {canEdit && (
        <div className="comment-new">
          <Avatar id={me.user.id} name={me.user.name} size={30} />
          <div className="comment-main">
            <MarkdownEditor
              value={body}
              onChange={setBody}
              onSubmit={send}
              members={members}
              minRows={2}
              maxRows={14}
              placeholder={t('issue.commentPlaceholder')}
              upload={{ issueKey: issue.key }}
              onUploadingChange={setUploading}
              actions={<button type="button" className="btn btn-sm btn-primary" onClick={send} disabled={busy || uploading > 0 || !body.trim()}>{t('issue.send')}</button>}
            />
          </div>
        </div>
      )}
    </div>
  )
}

function CommentEdit({ comment, issueKey, members, onDone }: { comment: Comment; issueKey: string; members: Member[]; onDone: () => void }) {
  const t = useT()
  const [v, setV] = useState(comment.body)
  const [uploading, setUploading] = useState(0)
  const save = async () => {
    if (uploading > 0 || !v.trim()) return
    try {
      await patch(`/comments/${comment.id}`, { body: v })
      onDone()
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }
  return (
    <MarkdownEditor
      value={v}
      onChange={setV}
      onSubmit={save}
      onCancel={onDone}
      members={members}
      autoFocus
      minRows={3}
      upload={{ issueKey }}
      onUploadingChange={setUploading}
      actions={<>
        <button type="button" className="btn btn-sm btn-ghost" onClick={onDone}>{t('app.cancel')}</button>
        <button type="button" className="btn btn-sm btn-primary" disabled={uploading > 0 || !v.trim()} onClick={save}>{t('app.save')}</button>
      </>}
    />
  )
}

// ---------- activity ----------

function activityText(t: T, a: Activity): string {
  const linkText = linkActivityText(t, a)
  if (linkText) return linkText
  const v = a.new_value || a.old_value
  switch (a.action) {
    case 'created':
    case 'commented':
      return t(`act.${a.action}`)
    case 'attached':
    case 'detached':
    case 'subtask_added':
    case 'subtask_deleted':
      return t(`act.${a.action}` as TKey, { v })
    case 'updated': {
      const f = t(`field.${a.field}` as TKey)
      const tr = (x: string) => (a.field === 'priority' && x ? t(`prio.${x}` as TKey) : x)
      const o = tr(a.old_value), n = tr(a.new_value)
      if (a.field === 'description' || (!o && !n)) return t('act.updated', { f })
      if (o && n) return t('act.updatedFromTo', { f, o, n })
      if (n) return t('act.updatedTo', { f, n })
      return t('act.cleared', { f, o })
    }
  }
  return a.action
}

function ActivityList({ activities }: { activities: Activity[] }) {
  const t = useT()
  const lang = useLang()
  return (
    <ul className="activity">
      {activities.map((a) => (
        <li key={a.id}>
          <Avatar id={a.user_id} name={a.user_name} size={22} />
          <span><strong>{a.user_id == null ? t('act.automation') : a.user_name || '?'}</strong> {activityText(t, a)}</span>
          <span className="muted small" title={formatDate(a.created_at, lang, true)}>{relativeTime(a.created_at, lang)}</span>
        </li>
      ))}
    </ul>
  )
}
