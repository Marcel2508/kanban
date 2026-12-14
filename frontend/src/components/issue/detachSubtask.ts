import { useQueryClient } from '@tanstack/react-query'
import { qk, updateIssue, type IssueDetail, type IssuePatch, type Sprint } from '../../api'
import { useInvalidate, useRun } from '../../hooks'
import { useT, type T } from '../../i18n'
import { createLink } from '../../features/links/api'
import { confirmDialog } from '../Dialog'
import { toast } from '../ui'

/** Asks before a subtask leaves its parent; mentions a running sprint it would join. */
export function confirmDetach(t: T, key: string, parentKey: string, joining?: Sprint | null): Promise<boolean> {
  const message = t('issue.detachMessage', { key, parent: parentKey }) + (joining ? ' ' + t('issue.detachSprint', { s: joining.name }) : '')
  return confirmDialog({ title: t('issue.detachTitle'), message, confirmLabel: t('issue.detachConfirm') })
}

/**
 * Turns a subtask into a top-level issue, optionally into another sprint (undefined keeps it),
 * and links it to its former parent ("relates") so the connection stays visible. Like the sprint,
 * it keeps the epic it belonged to through its parent (`epicId`, the parent's epic).
 */
export async function detachSubtask(key: string, parentKey: string, sprintId?: number | null, epicId?: number | null): Promise<IssueDetail> {
  const body: IssuePatch = { parent_id: null }
  if (sprintId !== undefined) body.sprint_id = sprintId
  if (epicId != null) body.epic_id = epicId
  const fresh = await updateIssue(key, body)
  try {
    await createLink(key, parentKey, 'relates')
  } catch {
    // The issue is detached either way; a missing link only loses the hint.
  }
  return fresh
}

/**
 * Detaching a subtask from the panel (its "⋯" menu, or pulled out of its parent's list): asks, detaches
 * it keeping the parent's epic (`parentEpicId`), says so and refreshes the issue, its parent, the lists
 * and the epic. Resolves to the fresh issue, or null when cancelled or refused.
 */
export function useDetachSubtask() {
  const t = useT()
  const qc = useQueryClient()
  const run = useRun()
  const invalidate = useInvalidate()
  return async (sub: { key: string; project_key: string }, parentKey: string, parentEpicId: number | null | undefined): Promise<IssueDetail | null> => {
    if (!(await confirmDetach(t, sub.key, parentKey))) return null
    const res = await run(() => detachSubtask(sub.key, parentKey, undefined, parentEpicId))
    if (!res.ok) return null
    toast(t('issue.detached', { key: sub.key }))
    qc.setQueryData(qk.issue(sub.key), res.value)
    invalidate.issueChanged(sub.project_key, sub.key, parentKey)
    if (res.value.epic_key) invalidate.issue(res.value.epic_key)
    return res.value
  }
}
