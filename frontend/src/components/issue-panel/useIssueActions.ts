import { useQueryClient } from '@tanstack/react-query'
import { deleteIssue, qk, updateIssue, watchIssue, type IssueDetail, type IssuePatch } from '../../api'
import { useInvalidate, useRun } from '../../hooks'
import { useT } from '../../i18n'
import { copyText } from '../../lib/clipboard'
import { confirmDialog } from '../Dialog'
import { toast } from '../ui'

/** Mutations of the issue panel; each one refreshes the issue, its project lists and its parent. */
export function useIssueActions(issue: IssueDetail, onClosed: () => void) {
  const t = useT()
  const qc = useQueryClient()
  const run = useRun()
  const invalidate = useInvalidate()

  /** Refetch everything the issue appears in (or store a fresh detail directly). */
  const refresh = (fresh?: IssueDetail) => {
    if (fresh) qc.setQueryData(qk.issue(issue.key), fresh)
    invalidate.issueChanged(issue.project_key, fresh ? undefined : issue.key, issue.parent_key)
  }

  const update = async (body: IssuePatch) => {
    const res = await run(() => updateIssue(issue.key, body))
    if (res.ok) refresh(res.value)
  }

  const toggleWatch = async (watching: boolean) => {
    if (!(await run(() => watchIssue(issue.key, !watching))).ok) return
    toast(watching ? t('issue.unwatch') : t('issue.watching'))
    refresh()
  }

  const remove = async () => {
    const ok = await confirmDialog({ title: t('issue.deleteTitle'), message: t('issue.deleteConfirm', { key: issue.key }), confirmLabel: t('app.delete'), danger: true })
    if (!ok) return
    if (!(await run(() => deleteIssue(issue.key))).ok) return
    invalidate.issueChanged(issue.project_key, undefined, issue.parent_key)
    onClosed()
  }

  const copyLink = async () => {
    if (await copyText(`${window.location.origin}/i/${issue.key}`)) toast(t('app.copied'))
  }

  return { refresh, update, toggleWatch, remove, copyLink }
}
