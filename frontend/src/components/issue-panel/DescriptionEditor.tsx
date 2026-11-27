import { useEffect, useState } from 'react'
import type { Member } from '../../api'
import MarkdownEditor from '../../features/editor/MarkdownEditor'
import { setTask } from '../../features/editor/markdown'
import { useT } from '../../i18n'
import { Markdown } from '../markdown/Markdown'

/** Rendered description that turns into the Markdown editor on click; checkboxes toggle in place. */
export function DescriptionEditor({ value, canEdit, issueKey, members, onSave }: {
  value: string
  canEdit: boolean
  issueKey: string
  members: Member[]
  onSave: (v: string) => void
}) {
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
      // Clicks on links/checkboxes or text selections must not open the editor.
      onClick={(e) => { if (canEdit && !(e.target as HTMLElement).closest('a, input') && !window.getSelection()?.toString()) setEditing(true) }}
    >
      <Markdown text={value} onToggleTask={canEdit ? (i, checked) => onSave(setTask(value, i, checked)) : undefined} />
    </div>
  )
}
