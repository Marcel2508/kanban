import { useState } from 'react'
import { addComment, deleteComment, updateComment, type Comment, type IssueDetail, type Member, type Visibility } from '../../api'
import MarkdownEditor from '../../features/editor/MarkdownEditor'
import { setTask } from '../../features/editor/markdown'
import { useMeData, useRun } from '../../hooks'
import { formatDate, relativeTime, useLang, useT } from '../../i18n'
import { confirmDialog } from '../Dialog'
import { Markdown } from '../markdown/Markdown'
import { Avatar, Segmented, toast } from '../ui'
import { isCoarsePointer } from '../../lib/viewport'
import '../../features/support/support.css'

/**
 * Comment thread with composer. Authors edit/delete their own comments; owners may delete any. On a
 * customer ticket (`customer`: its customer's name) a comment is an internal note or a reply to the
 * customer; internal is the default after every send.
 */
export function Comments({ issue, members, canEdit, onChange, customer }: { issue: IssueDetail; members: Member[]; canEdit: boolean; onChange: () => void; customer?: string }) {
  const t = useT()
  const lang = useLang()
  const me = useMeData()
  const run = useRun()
  const [body, setBody] = useState('')
  const [busy, setBusy] = useState(false)
  const [editing, setEditing] = useState<number | null>(null)
  const [uploading, setUploading] = useState(0)
  const [mode, setMode] = useState<Visibility>('internal')
  const external = !!customer && mode === 'external'
  const isOwner = issue.role === 'owner'
  const isAuthor = (c: Comment) => canEdit && c.user_id === me.user.id

  const send = async () => {
    if (!body.trim() || busy || uploading > 0) return
    setBusy(true)
    const res = await run(() => addComment(issue.key, body, external ? 'external' : undefined))
    setBusy(false)
    if (!res.ok) return
    setBody('')
    setMode('internal')
    onChange()
  }

  const toggleTask = async (c: Comment, index: number, checked: boolean) => {
    try {
      await updateComment(c.id, setTask(c.body, index, checked))
      onChange()
    } catch {
      toast(t('editor.taskToggleFailed'), 'err')
    }
  }

  const remove = async (c: Comment) => {
    if (!(await confirmDialog({ title: t('comment.deleteTitle'), confirmLabel: t('app.delete'), danger: true }))) return
    await run(() => deleteComment(c.id))
    onChange()
  }

  return (
    <div className="comments">
      {issue.comments.length === 0 && !canEdit && <p className="muted small">{t('issue.noComments')}</p>}
      {issue.comments.map((c) => (
        <div key={c.id} className={`comment ${c.visibility === 'external' ? 'is-external' : ''}`}>
          <Avatar id={c.user_id} name={c.user_name} size={30} />
          <div className="comment-main">
            <div className="comment-head">
              <strong>{c.user_name || '?'}</strong>
              <span className="muted small" title={formatDate(c.created_at, lang, true)}>{relativeTime(c.created_at, lang)}</span>
              {c.updated_at !== c.created_at && <span className="muted small">· {t('issue.edited')}</span>}
              {c.visibility === 'external' && <span className="ext-tag">{c.by_customer ? t('support.badge.customer') : t('support.badge.external')}</span>}
              <span className="comment-actions">
                {isAuthor(c) && <button className="link-btn" onClick={() => setEditing(c.id)}>{t('app.edit')}</button>}
                {(isAuthor(c) || isOwner) && <button className="link-btn" onClick={() => remove(c)}>{t('app.delete')}</button>}
              </span>
            </div>
            {editing === c.id ? (
              <CommentEdit comment={c} issueKey={issue.key} members={members} onDone={() => { setEditing(null); onChange() }} />
            ) : (
              <div className="comment-bubble">
                <Markdown text={c.body} onToggleTask={isAuthor(c) ? (i, checked) => toggleTask(c, i, checked) : undefined} />
              </div>
            )}
          </div>
        </div>
      ))}
      {canEdit && (
        <div className={`comment-new ${external ? 'composer-external' : ''}`}>
          <Avatar id={me.user.id} name={me.user.name} size={30} />
          <div className="comment-main">
            {customer && (
              <>
                <Segmented className="cmt-mode" ariaLabel={t('support.mode')} value={mode} onChange={setMode}
                  options={(['internal', 'external'] as const).map((m) => ({ value: m, label: t(`support.mode.${m}`), className: m === 'external' ? 'cmt-external' : undefined }))} />
                {external && (
                  <p className="cmt-external-hint">
                    {issue.contacts?.length ? t('support.mailTo', { names: issue.contacts.map((c) => c.name).join(', ') }) : t('support.noMailTo')}
                  </p>
                )}
              </>
            )}
            <MarkdownEditor
              value={body}
              onChange={setBody}
              onSubmit={send}
              members={members}
              minRows={2}
              maxRows={14}
              placeholder={external ? t('support.replyPlaceholder', { customer }) : isCoarsePointer() ? t('issue.commentPlaceholderTouch') : t('issue.commentPlaceholder')}
              upload={{ issueKey: issue.key }}
              onUploadingChange={setUploading}
              actions={<button type="button" className="btn btn-sm btn-primary" onClick={send} disabled={busy || uploading > 0 || !body.trim()}>{external ? t('support.send', { customer }) : t('issue.send')}</button>}
            />
          </div>
        </div>
      )}
    </div>
  )
}

function CommentEdit({ comment, issueKey, members, onDone }: { comment: Comment; issueKey: string; members: Member[]; onDone: () => void }) {
  const t = useT()
  const run = useRun()
  const [v, setV] = useState(comment.body)
  const [uploading, setUploading] = useState(0)
  const save = async () => {
    if (uploading > 0 || !v.trim()) return
    if ((await run(() => updateComment(comment.id, v))).ok) onDone()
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
