import { useEffect, useState } from 'react'
import { useT } from '../../i18n'

/** Inline-editable issue title (auto-growing textarea; Enter saves, Escape reverts). */
export function TitleEditor({ value, canEdit, onSave }: { value: string; canEdit: boolean; onSave: (v: string) => void }) {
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
        if (e.key === 'Enter') { e.preventDefault(); e.currentTarget.blur() }
        if (e.key === 'Escape') { setV(value); e.currentTarget.blur() }
      }}
      ref={(el) => { if (el) { el.style.height = 'auto'; el.style.height = el.scrollHeight + 'px' } }}
    />
  )
}
