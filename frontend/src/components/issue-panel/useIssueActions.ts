import { useQueryClient } from '@tanstack/react-query'
import { cloneIssue, deleteIssue, qk, updateIssue, watchIssue, type Issue, type IssueDetail, type IssuePatch } from '../../api'
import { useInvalidate, useRun } from '../../hooks'
import { useT } from '../../i18n'
import { copyText } from '../../lib/clipboard'
import { confirmDialog } from '../Dialog'
import { confirmDetach, detachSubtask } from '../issue/detachSubtask'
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

  /** saves a change; false when it failed (the error is shown) */
  const update = async (body: IssuePatch): Promise<boolean> => {
    const res = await run(() => updateIssue(issue.key, body))
    if (!res.ok) return false
    refresh(res.value)
    // Epic membership changed (directly, by a type change or by becoming a subtask): the epics'
    // issue lists and progress change too; an epic changing type releases all of its issues.
    if ('epic_id' in body || 'type_id' in body || 'parent_id' in body) {
      for (const k of new Set([issue.epic_key, res.value.epic_key])) if (k) invalidate.issue(k)
      if ('type_id' in body && (issue.children?.length ?? 0) > 0) {
        qc.invalidateQueries({ queryKey: qk.allIssues, predicate: (q) => q.queryKey[1] !== issue.key && String(q.queryKey[1]).startsWith(`${issue.project_key}-`) })
      }
    }
    return true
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

  /** Copies the issue (optionally with its subtasks); resolves to the new key. */
  const duplicate = async (withSubtasks: boolean) => {
    const res = await run(() => cloneIssue(issue.key, withSubtasks))
    if (!res.ok) return null
    toast(t('issue.duplicated', { key: res.value.key }))
    refresh()
    return res.value.key
  }

  /** Turns a subtask into a top-level issue linked to its former parent (it keeps its sprint). */
  const detach = async () => {
    const parentKey = issue.parent_key
    if (!parentKey || !(await confirmDetach(t, issue.key, parentKey))) return
    // the parent's epic, from whichever list has the parent (closed sprints are only in the second)
    const parent = [qk.issues(issue.project_key), qk.issuesWithClosed(issue.project_key)]
      .map((k) => qc.getQueryData<Issue[]>(k)?.find((i) => i.id === issue.parent_id))
      .find(Boolean)
    const res = await run(() => detachSubtask(issue.key, parentKey, undefined, parent?.epic_id))
    if (!res.ok) return
    toast(t('issue.detached', { key: issue.key }))
    qc.setQueryData(qk.issue(issue.key), res.value)
    invalidate.issueChanged(issue.project_key, issue.key, parentKey)
    if (res.value.epic_key) invalidate.issue(res.value.epic_key)
  }

  const copyLink = async () => {
    const url = `${window.location.origin}/i/${issue.key}`
    if (await copyText(url)) toast(t('app.copied'))
    else toast(`${t('app.copyFailed')}: ${url}`, 'err')
  }

  return { refresh, update, toggleWatch, remove, copyLink, duplicate, detach }
}
