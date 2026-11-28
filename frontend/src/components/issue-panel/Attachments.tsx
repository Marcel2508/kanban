import { useRef, useState } from 'react'
import { attachmentUrl, deleteAttachment, isInlineMime, isPreviewImage, uploadAttachments, type IssueDetail } from '../../api'
import { useMeData, useRun } from '../../hooks'
import { relativeTime, useLang, useT } from '../../i18n'
import { formatSize } from '../../lib/format'
import { confirmDialog } from '../Dialog'
import { IconClip, IconFile, IconTrash, toast } from '../ui'
import { isCoarsePointer } from '../../lib/viewport'

/** Attachment grid with thumbnails plus a drop zone / file picker. Hidden for viewers without attachments. */
export function Attachments({ issue, canEdit, onChange }: { issue: IssueDetail; canEdit: boolean; onChange: () => void }) {
  const t = useT()
  const me = useMeData()
  const lang = useLang()
  const run = useRun()
  const [busy, setBusy] = useState(false)
  const [over, setOver] = useState(false)
  const input = useRef<HTMLInputElement>(null)

  const upload = async (files: FileList | File[]) => {
    const list = Array.from(files)
    if (!list.length) return
    const tooBig = list.find((f) => f.size > me.max_upload_mb * 1024 * 1024)
    if (tooBig) { toast(`${tooBig.name}: ${t('err.too_large')} (max ${me.max_upload_mb} MB)`, 'err'); return }
    setBusy(true)
    const res = await run(() => uploadAttachments(issue.key, list.map((file) => ({ file }))))
    setBusy(false)
    if (res.ok) onChange()
  }

  const remove = async (id: number, name: string) => {
    const ok = await confirmDialog({ title: t('attachment.deleteTitle', { name }), confirmLabel: t('app.delete'), danger: true })
    if (ok && (await run(() => deleteAttachment(id))).ok) onChange()
  }

  if (!canEdit && issue.attachments.length === 0) return null
  const canDelete = (userId: number | null) => canEdit && (userId === me.user.id || issue.role === 'owner')

  return (
    <>
      <h3 className="panel-h">{t('issue.attachments')} {issue.attachments.length > 0 && <span className="count">{issue.attachments.length}</span>}</h3>
      <div className="attachments">
        {issue.attachments.length > 0 && (
          <div className="att-grid">
            {issue.attachments.map((a) => (
              <div key={a.id} className="attachment">
                <a href={attachmentUrl(a, isInlineMime(a.mime))} target="_blank" rel="noreferrer" className="att-thumb">
                  {isPreviewImage(a.mime) ? <img src={attachmentUrl(a, true)} alt={a.filename} loading="lazy" /> : <IconFile />}
                </a>
                <div className="att-info">
                  <a href={attachmentUrl(a)} className="att-name" title={a.filename}>{a.filename}</a>
                  <span className="muted small">{formatSize(a.size)} · {relativeTime(a.created_at, lang)}</span>
                </div>
                {canDelete(a.user_id) && (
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
            <IconClip /> {busy ? t('issue.uploading') : isCoarsePointer() ? t('issue.addFilesTouch') : t('issue.dropFiles')}
            <input ref={input} type="file" multiple hidden onChange={(e) => { if (e.target.files) upload(e.target.files); e.target.value = '' }} />
          </div>
        )}
      </div>
    </>
  )
}
