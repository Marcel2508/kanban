import { useState } from 'react'
import { createIssue, type IssueCreate } from '../../api'
import { useInvalidate, useRun } from '../../hooks'
import { useT } from '../../i18n'

/** One-line "type a title, Enter to create" input (board columns, backlog sections). */
export function QuickAdd({ projectKey, defaults, onDone, autoFocus }: {
  projectKey: string
  defaults: Omit<IssueCreate, 'title'>
  onDone?: () => void
  autoFocus?: boolean
}) {
  const t = useT()
  const run = useRun()
  const invalidate = useInvalidate()
  const [title, setTitle] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async () => {
    if (!title.trim() || busy) return
    setBusy(true)
    const res = await run(() => createIssue(projectKey, { title, ...defaults }))
    setBusy(false)
    if (!res.ok) return
    setTitle('')
    invalidate.issues(projectKey)
  }
  return (
    <input
      className="input input-sm quick-add"
      autoFocus={autoFocus}
      placeholder={t('issue.quickAddPlaceholder')}
      aria-label={t('issue.quickAddPlaceholder')}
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
