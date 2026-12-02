import { useEffect, useMemo, useRef, useState } from 'react'
import { useProjectKeys } from '../../hooks/queries'
import { useT } from '../../i18n'
import { splitIssueKeys } from '../../lib/issueKeys'
import { IssueRef } from '../issue/IssueRef'

/**
 * Inline-editable issue title (auto-growing textarea; Enter saves, Escape reverts). Issue keys in it
 * (WEB-42) are links: such a title shows as text until clicked beside a key (or Enter/Space on it).
 */
export function TitleEditor({ value, canEdit, onSave }: { value: string; canEdit: boolean; onSave: (v: string) => void }) {
  const t = useT()
  const projects = useProjectKeys()
  const [v, setV] = useState(value)
  const [editing, setEditing] = useState(false)
  // Escape blurs the field; the blur must then not save what was typed.
  const reverting = useRef(false)
  useEffect(() => setV(value), [value])
  const parts = useMemo(() => splitIssueKeys(value, projects), [value, projects])
  const hasKeys = parts.some((p) => typeof p !== 'string')
  const linked = hasKeys ? parts.map((p, i) => (typeof p === 'string' ? p : <IssueRef key={i} issueKey={p.key} />)) : value

  if (!canEdit) return <h2 className="panel-title">{linked}</h2>
  if (hasKeys && !editing) {
    // Not on focus: Safari focuses this heading (not the link) on a mouse click on a key.
    return (
      <h2
        className="panel-title panel-title-view"
        tabIndex={0}
        title={t('issue.clickToEdit')}
        onClick={() => setEditing(true)}
        onKeyDown={(e) => {
          if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) {
            e.preventDefault()
            setEditing(true)
          }
        }}
      >
        {linked}
      </h2>
    )
  }
  const commit = () => {
    setEditing(false)
    const trimmed = v.trim()
    if (reverting.current || !trimmed || trimmed === value) {
      reverting.current = false
      setV(value)
      return
    }
    onSave(trimmed)
  }
  return (
    <textarea
      className="panel-title-input"
      value={v}
      rows={1}
      autoFocus={editing}
      title={t('issue.clickToEdit')}
      aria-label={t('issue.title')}
      onChange={(e) => setV(e.target.value.replace(/\n/g, ''))}
      onFocus={(e) => { if (editing) e.currentTarget.setSelectionRange(e.currentTarget.value.length, e.currentTarget.value.length) }}
      onBlur={commit}
      onKeyDown={(e) => {
        if (e.key === 'Enter') { e.preventDefault(); e.currentTarget.blur() }
        if (e.key === 'Escape') { reverting.current = true; e.currentTarget.blur() }
      }}
      ref={(el) => { if (el) { el.style.height = 'auto'; el.style.height = el.scrollHeight + 'px' } }}
    />
  )
}
