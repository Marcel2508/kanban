import { useRef, useState } from 'react'
import { attachmentUrl, deleteAttachment, isPreviewImage, uploadAttachments, type IssueDetail } from '../../api'
import { attachmentItem, openViewer } from '../../features/attachments/viewer'
import { useMeData, useRun } from '../../hooks'
import { relativeTime, useLang, useT } from '../../i18n'
import { formatSize } from '../../lib/format'
import { confirmDialog } from '../Dialog'
import { IconClip, IconFile, IconTrash, toast } from '../ui'
import { isCoarsePointer } from '../../lib/viewport'
import { setAttachmentExternal } from '../../features/support/api'

/** Attachment grid with thumbnails plus a drop zone / file picker. Hidden for viewers without attachments. */
export function Attachments({ issue, canEdit, onChange, customerTicket }: { issue: IssueDetail; canEdit: boolean; onChange: () => void; customerTicket?: boolean }) {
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

  // Opens the viewer; plain clicks only (Ctrl/⌘-click keeps "open in new tab").
  const view = (e: React.MouseEvent, index: number) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
    if (openViewer(issue.attachments.map(attachmentItem), index)) e.preventDefault()
  }

  if (!canEdit && issue.attachments.length === 0) return null
  const canDelete = (userId: number | null) => canEdit && (userId === me.user.id || issue.role === 'owner')

  return (
    <>
      <h3 className="panel-h">{t('issue.attachments')} {issue.attachments.length > 0 && <span className="count">{issue.attachments.length}</span>}</h3>
      <div className="attachments">
        {issue.attachments.length > 0 && (
          <div className="att-grid">
            {issue.attachments.map((a, i) => (
              <div key={a.id} className="attachment">
                <a href={attachmentItem(a).url} className="att-thumb" onClick={(e) => view(e, i)} aria-label={a.filename}>
                  {isPreviewImage(a.mime) ? <img src={attachmentUrl(a, true)} alt="" loading="lazy" /> : <IconFile />}
                </a>
                <div className="att-info">
                  <a href={attachmentItem(a).url} className="att-name" title={a.filename} onClick={(e) => view(e, i)}>{a.filename}</a>
                  <span className="muted small">{formatSize(a.size)} · {relativeTime(a.created_at, lang)}</span>
                  {customerTicket && (a.external || canEdit) && (
                    canEdit ? (
                      <button type="button" className={`link-btn att-share ${a.external ? 'on' : ''}`} aria-pressed={!!a.external}
                        title={a.external ? t('support.unshare') : t('support.share')}
                        onClick={async () => { if ((await run(() => setAttachmentExternal(a.id, !a.external))).ok) onChange() }}>
                        {a.external ? t('support.fileShared') : t('support.share')}
                      </button>
                    ) : <span className="ext-tag">{t('support.fileShared')}</span>
                  )}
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
